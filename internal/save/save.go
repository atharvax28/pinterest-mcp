// Package save is the only code that writes files. The folder is the record of
// what is already downloaded: every filename ends in Pinterest's own file ID.
package save

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"

	"pinterest-mcp/internal/pinterest"
)

const workers = 16 // 8 was slower in tests, 32 no faster

type Failure struct {
	Link  string `json:"link"`
	Error string `json:"error"`
}

type Report struct {
	Dir     string    `json:"dir"`
	Folders []string  `json:"folders"`  // every top folder in Dir, to reuse as categories
	Saved   []string  `json:"saved"`    // paths inside Dir
	Skipped int       `json:"skipped"`  // already in Dir, or repeated in this run
	NoMedia int       `json:"no_media"` // pins without a usable image or video
	Failed  []Failure `json:"failed,omitempty"`
	Notes   []string  `json:"notes,omitempty"`
}

var (
	// Pinterest names files by a 32-character ID. Versions of one video share it.
	fileID  = regexp.MustCompile(`^[0-9a-f]{32}`)
	savedID = regexp.MustCompile(`__([0-9a-f]{32})\.[a-z0-9]+$`)
)

// Save downloads everything refs point at into a folder inside dir: category if
// given, else one named after the search or board, else "unsorted". A board's
// sections go into subfolders, and a carousel saves every slide. limit counts pins, not files,
// and applies to each board, section or search; 0 means all. skip drops that
// many pins from the start of each ref, but not of its sections. progress may
// be nil.
func Save(ctx context.Context, c *pinterest.Client, refs []pinterest.Ref, dir, category string, limit, skip int, progress func(string)) (Report, error) {
	rep := Report{Dir: dir, Saved: []string{}}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return rep, err
	}
	have, err := idsIn(dir)
	if err != nil {
		return rep, err
	}
	if progress == nil {
		progress = func(string) {}
	}

	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		sem = make(chan struct{}, workers)
	)
	fail := func(link string, err error) {
		mu.Lock()
		defer mu.Unlock()
		rep.Failed = append(rep.Failed, Failure{link, err.Error()})
		progress(fmt.Sprintf("failed %s: %v", link, err))
	}
	queueFile := func(link, name string) {
		id, err := idOf(link)
		if err != nil {
			fail(link, err)
			return
		}
		if have[id] {
			rep.Skipped++
			return
		}
		have[id] = true
		rel := name + "__" + id
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return
		}
		wg.Go(func() {
			defer func() { <-sem }()
			ext, err := download(ctx, c, link, filepath.Join(dir, rel))
			if err != nil {
				fail(link, err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			rep.Saved = append(rep.Saved, rel+ext)
			progress(fmt.Sprintf("%d saved: %s", len(rep.Saved), rel+ext))
		})
	}
	queue := func(sub string, p pinterest.Pin) {
		name := filepath.Join(sub, slug(p.Title, p.Alt))
		if len(p.Slides) == 0 {
			queueFile(p.Files()[0], name)
			return
		}
		for i, link := range p.Files() {
			queueFile(link, fmt.Sprintf("%s-%02d", name, i+1)) // keeps the carousel in order
		}
	}
	walk := func(r pinterest.Ref, label string, skip int, emit func(pinterest.Listing, pinterest.Pin)) pinterest.Listing {
		l, err := c.Walk(ctx, r, limit, skip, emit)
		rep.NoMedia += l.NoMedia
		if err != nil {
			fail(label, err)
		}
		if l.HasMore {
			rep.Notes = append(rep.Notes, fmt.Sprintf("%s: stopped at the limit of %d; there are more", label, limit))
		}
		return l
	}

	for _, r := range refs {
		folder := func(l pinterest.Listing) string {
			if category != "" {
				return categoryPath(category)
			}
			return folderFor(l.Ref)
		}
		// Sections go first: the board's own feed repeats their pins.
		sectionsDone := false
		sections := func(l pinterest.Listing) {
			if sectionsDone {
				return
			}
			sectionsDone = true
			for _, s := range l.Sections {
				sr, err := pinterest.ParseRef(s.Ref)
				if err != nil {
					fail(s.Ref, err)
					continue
				}
				walk(sr, s.Ref, 0, func(_ pinterest.Listing, p pinterest.Pin) {
					queue(filepath.Join(folder(l), slug(s.Name, "section")), p)
				})
			}
		}
		l := walk(r, r.String(), skip, func(l pinterest.Listing, p pinterest.Pin) {
			sections(l)
			queue(folder(l), p)
		})
		sections(l) // a board may have pins only in its sections
		if l.Kind == pinterest.Profile && len(l.Boards) > 0 {
			fail(r.String(), errors.New("saving a whole profile is not supported; browse it and save the boards you want"))
		}
	}
	wg.Wait()
	sort.Strings(rep.Saved)
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				rep.Folders = append(rep.Folders, e.Name())
			}
		}
	}
	return rep, ctx.Err()
}

// folderFor names the folder after where the pins came from.
func folderFor(r pinterest.Ref) string {
	switch r.Kind {
	case pinterest.Search:
		return slug(r.Query)
	case pinterest.Board:
		return slug(r.User + " " + r.Board)
	case pinterest.Section:
		return filepath.Join(slug(r.User+" "+r.Board), slug(r.Section))
	}
	return "unsorted"
}

// categoryPath allows nested categories such as posters/batman and nothing
// that could leave the folder.
func categoryPath(category string) string {
	var parts []string
	for _, p := range strings.FieldsFunc(category, func(r rune) bool { return r == '/' || r == '\\' }) {
		parts = append(parts, slug(p))
	}
	return filepath.Join(parts...)
}

func idsIn(dir string) (map[string]bool, error) {
	have := map[string]bool{}
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if m := savedID.FindStringSubmatch(d.Name()); m != nil && !d.IsDir() {
			have[m[1]] = true
		}
		return nil
	})
	return have, err
}

func idOf(link string) (string, error) {
	u, err := url.Parse(link)
	if err != nil {
		return "", err
	}
	id := fileID.FindString(path.Base(u.Path))
	if id == "" {
		return "", errors.New("not a link to a Pinterest image or video file")
	}
	return id, nil
}

// slug turns the first usable text into a short, safe file name.
func slug(texts ...string) string {
	for _, t := range texts {
		words := strings.FieldsFunc(strings.ToLower(t), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		out := []rune(strings.Join(words, "-"))
		if len(out) > 60 {
			out = out[:60]
		}
		if s := strings.Trim(string(out), "-"); s != "" {
			return s
		}
	}
	return "pin"
}

// extensions are the file types we save. The file's own bytes decide, because
// Pinterest's links and Content-Type headers are sometimes wrong.
var extensions = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp", "video/mp4": ".mp4",
}

// download saves link as to plus the right extension, which it returns. It
// writes a .part file first, so a broken download never looks done.
func download(ctx context.Context, c *pinterest.Client, link, to string) (ext string, err error) {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return "", err
	}
	part := to + ".part"
	defer func() {
		if err != nil {
			os.Remove(part)
		}
	}()
	if u, _ := url.Parse(link); strings.HasSuffix(u.Path, ".m3u8") {
		ext, err = ".mp4", stream(ctx, link, part)
	} else {
		ext, err = plain(ctx, c, link, part)
	}
	if err != nil {
		return "", err
	}
	return ext, os.Rename(part, to+ext)
}

func plain(ctx context.Context, c *pinterest.Client, link, part string) (string, error) {
	body, _, err := c.Fetch(ctx, link)
	if err != nil {
		return "", err
	}
	defer body.Close()
	in := bufio.NewReader(body)
	head, _ := in.Peek(512) // a short file or broken connection shows up in Copy
	kind := http.DetectContentType(head)
	ext := extensions[kind]
	if ext == "" {
		return "", fmt.Errorf("not an image or video we know (%s)", kind)
	}
	f, err := os.Create(part)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, in); err != nil {
		f.Close()
		return "", err
	}
	return ext, f.Close()
}

// stream joins a streaming-only video into one mp4 without re-encoding.
func stream(ctx context.Context, link, part string) error {
	if err := pinterest.CheckMedia(link); err != nil {
		return err
	}
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return errors.New("this video is streaming-only and needs ffmpeg on your PATH")
	}
	run := func(extra ...string) (string, error) {
		// https only, so a playlist can never point at a local file.
		args := append([]string{"-nostdin", "-loglevel", "error", "-y", "-protocol_whitelist", "https,tls,tcp,crypto"}, extra...)
		out, err := exec.CommandContext(ctx, bin, append(args, "-i", link, "-c", "copy", "-f", "mp4", part)...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	// Newer ffmpeg rejects Pinterest's .cmfa files without this option; older
	// ffmpeg does not know the option.
	out, err := run("-extension_picky", "0")
	if err != nil && strings.Contains(out, "extension_picky") {
		out, err = run()
	}
	if err != nil {
		return fmt.Errorf("ffmpeg: %v: %.300s", err, out)
	}
	return nil
}
