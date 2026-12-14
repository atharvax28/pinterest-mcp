package save

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pinterest-mcp/internal/pinterest"
)

type fake struct {
	broken     string // media whose download breaks halfway
	pngRefused bool
	content    string
}

// id makes a 32-character file ID out of one hex digit.
func id(c string) string { return strings.Repeat(c, 32) }

type cut struct{}

func (cut) Read([]byte) (int, error) { return 0, errors.New("connection lost") }

func (f fake) RoundTrip(r *http.Request) (*http.Response, error) {
	var body io.Reader = strings.NewReader("\xff\xd8\xff jpeg")
	h := http.Header{"Content-Type": {"image/jpeg"}}
	if f.content != "" {
		body = strings.NewReader(f.content)
	}
	if f.pngRefused && strings.HasSuffix(r.URL.Path, ".png") {
		return &http.Response{StatusCode: 403, Header: h, Body: io.NopCloser(body), Request: r}, nil
	}
	pin := func(n string) string {
		n = id(n)
		return fmt.Sprintf(`{"type":"pin","id":"1","title":"CON: ../a\\b?","images":{"orig":{"url":"https://i.pinimg.com/originals/%s.jpg"}}}`, n)
	}
	data := ""
	switch p := r.URL.Path; {
	case strings.Contains(p, "/BoardResource/"):
		data = `{"id":"9","name":"B","pin_count":3,"section_count":1}`
	case strings.Contains(p, "/BoardSectionsResource/"):
		data = `[{"id":"8","title":"../Part / One","slug":"part-one","pin_count":1}]`
	case strings.Contains(p, "/BoardSectionResource/"):
		data = `{"id":"8","title":"Part One","pin_count":1}`
	case strings.Contains(p, "/BoardSectionPinsResource/"):
		data = "[" + pin("a") + "]"
	case strings.Contains(p, "/BoardFeedResource/"):
		data = "[" + pin("a") + "," + pin("b") + "," + pin("c") + "]"
	case f.broken != "" && strings.Contains(p, f.broken):
		body = io.MultiReader(strings.NewReader("\xff\xd8\xff half"), cut{})
	}
	if data != "" {
		body = strings.NewReader(`{"resource_response":{"data":` + data + `},"resource":{"options":{"bookmarks":["-end-"]}}}`)
	}
	return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(body), Request: r}, nil
}

func files(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return strings.Join(out, "\n")
}

var board = []pinterest.Ref{{Kind: pinterest.Board, User: "u", Board: "b"}}

func TestBoardResumesAfterABrokenDownload(t *testing.T) {
	dir := t.TempDir()
	rep, err := Save(context.Background(), pinterest.NewTestClient(fake{broken: id("c")}), board, dir, 0, nil)
	if err != nil || len(rep.Saved) != 2 || rep.Skipped != 1 || len(rep.Failed) != 1 {
		t.Fatalf("first run: %+v, %v", rep, err)
	}
	if got, want := files(t, dir), "con-a-b__"+id("b")+".jpg\npart-one/con-a-b__"+id("a")+".jpg"; got != want {
		t.Fatalf("files:\n%s\nwant:\n%s", got, want)
	}
	rep, err = Save(context.Background(), pinterest.NewTestClient(fake{}), board, dir, 0, nil)
	if err != nil || len(rep.Saved) != 1 || rep.Skipped != 3 || len(rep.Failed) != 0 {
		t.Fatalf("second run: %+v, %v", rep, err)
	}
}

func TestLimitIsReported(t *testing.T) {
	rep, err := Save(context.Background(), pinterest.NewTestClient(fake{}), board, t.TempDir(), 1, nil)
	if err != nil || len(rep.Notes) != 1 {
		t.Fatalf("%+v, %v", rep, err)
	}
}

func TestUnsafeLinksAreRefused(t *testing.T) {
	for _, link := range []string{"https://evil.example/a.m3u8", "https://evil.example/" + id("a") + ".m3u8", "https://i.pinimg.com/a.exe", "https://i.pinimg.com/..%5Cx.jpg", "https://i.pinimg.com/"} {
		dir := t.TempDir()
		rep, _ := Save(context.Background(), pinterest.NewTestClient(fake{}), []pinterest.Ref{{Kind: pinterest.Media, URL: link}}, dir, 0, nil)
		if len(rep.Failed) != 1 || files(t, dir) != "" {
			t.Errorf("%s: %+v, files %q", link, rep, files(t, dir))
		}
	}
}

// Seen live: the link says .png, the server only has the .jpg.
func TestWrongExtension(t *testing.T) {
	dir := t.TempDir()
	refs := []pinterest.Ref{{Kind: pinterest.Media, URL: "https://i.pinimg.com/originals/" + id("d") + ".png"}}
	rep, err := Save(context.Background(), pinterest.NewTestClient(fake{pngRefused: true}), refs, dir, 0, nil)
	if err != nil || len(rep.Failed) != 0 || files(t, dir) != "pin__"+id("d")+".jpg" {
		t.Fatalf("%+v, %v, files %q", rep, err, files(t, dir))
	}
}

// Seen live: one video is offered as x.mp4, x_t2.mp4 and x_t4.mp4.
func TestVersionsOfOneVideoAreTheSameFile(t *testing.T) {
	var refs []pinterest.Ref
	for _, v := range []string{"", "_t2", "_t4"} {
		refs = append(refs, pinterest.Ref{Kind: pinterest.Media, URL: "https://v1.pinimg.com/videos/mc/" + id("e") + v + ".mp4"})
	}
	rep, err := Save(context.Background(), pinterest.NewTestClient(fake{}), refs, t.TempDir(), 0, nil)
	if err != nil || len(rep.Saved) != 1 || rep.Skipped != 2 {
		t.Fatalf("%+v, %v", rep, err)
	}
}

// Seen live: the link and the header say JPEG, the file is a PNG.
func TestFileTypeComesFromTheFile(t *testing.T) {
	refs := []pinterest.Ref{{Kind: pinterest.Media, URL: "https://i.pinimg.com/originals/" + id("f") + ".jpg"}}
	for content, want := range map[string]string{"\x89PNG\r\n\x1a\n": "pin__" + id("f") + ".png", "<html>sorry</html>": ""} {
		dir := t.TempDir()
		rep, err := Save(context.Background(), pinterest.NewTestClient(fake{content: content}), refs, dir, 0, nil)
		if err != nil || files(t, dir) != want || (want == "") != (len(rep.Failed) == 1) {
			t.Errorf("%q: %+v, %v, files %q", content, rep, err, files(t, dir))
		}
	}
}
