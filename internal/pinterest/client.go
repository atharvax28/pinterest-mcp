package pinterest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	ErrNotFound = errors.New("not found on Pinterest (it may be private, deleted or misspelled)")
	ErrBlocked  = errors.New("Pinterest refused the request; wait a while and try again")
	ErrChanged  = errors.New("Pinterest changed its format; run `pin doctor` and fix internal/pinterest/endpoints.go")

	errRedirect = errors.New("refused redirect")
)

type Pin struct {
	ID     string `json:"id,omitempty"`
	Title  string `json:"title,omitempty"`
	Alt    string `json:"alt,omitempty"`
	Link   string `json:"link,omitempty"` // the site the pin points at
	Color  string `json:"color,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Image  string `json:"image,omitempty"` // original size
	Thumb  string `json:"thumb,omitempty"`
	Video  string `json:"video,omitempty"`

	// Slides is the whole carousel, in order, cover included.
	Slides []Slide `json:"slides,omitempty"`
}

type Slide struct {
	Image string `json:"image,omitempty"` // original size
	Thumb string `json:"thumb,omitempty"`
	Video string `json:"video,omitempty"`
}

// Media is the link worth saving: the video if there is one, else the image.
func (s Slide) Media() string { return first(s.Video, s.Image) }

// Files are the links worth saving: every slide, or the one image or video.
func (p Pin) Files() []string {
	if len(p.Slides) == 0 {
		return []string{first(p.Video, p.Image)}
	}
	links := make([]string, len(p.Slides))
	for i, s := range p.Slides {
		links[i] = s.Media()
	}
	return links
}

// Item is a board on a profile, or a section on a board.
type Item struct {
	Name string `json:"name"`
	Ref  string `json:"ref"` // pass this back to browse or save
	Pins int    `json:"pins"`
}

type Listing struct {
	Kind     Kind   `json:"kind"`
	Ref      Ref    `json:"-"` // what was listed, after following a pin.it link
	Title    string `json:"title,omitempty"`
	Total    int    `json:"total,omitempty"` // Pinterest's own pin count, when it gives one
	Boards   []Item `json:"boards,omitempty"`
	Sections []Item `json:"sections,omitempty"`
	Pins     []Pin  `json:"pins,omitempty"`
	NoMedia  int    `json:"no_media,omitempty"` // pins without a usable image or video
	HasMore  bool   `json:"has_more,omitempty"`
}

type Client struct {
	http  *http.Client
	pause time.Duration // first retry delay
}

func NewClient() *Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	// Since 2026-12-15 Pinterest answers Go's HTTP/2 with 403. HTTP/1.1 works, and
	// so does HTTP/2 from curl and Node.
	t.Protocols = new(http.Protocols)
	t.Protocols.SetHTTP1(true)
	if t.TLSClientConfig != nil {
		t.TLSClientConfig.NextProtos = nil // Clone can leave h2 in the TLS handshake.
	}
	t.MaxIdleConnsPerHost = 16
	t.ResponseHeaderTimeout = 30 * time.Second
	return newClient(t, time.Second)
}

func newClient(rt http.RoundTripper, pause time.Duration) *Client {
	return &Client{pause: pause, http: &http.Client{
		Transport: rt, // no cookie jar: nothing identifies you
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			// A redirect may not leave the kind of host it started on.
			from, to := via[0].URL.Hostname(), r.URL.Hostname()
			if r.URL.Scheme != "https" || isMediaHost(from) != isMediaHost(to) || !looksLikeHost(to) {
				return fmt.Errorf("%w to %s", errRedirect, r.URL.Host)
			}
			if len(via) > 5 {
				return fmt.Errorf("%w: too many", errRedirect)
			}
			return nil
		},
	}}
}

// List returns what r points at: boards for a profile, sections and pins for a
// board, pins for everything else. skip drops that many pins or boards from the
// start; limit 0 means no limit.
func (c *Client) List(ctx context.Context, r Ref, limit, skip int) (Listing, error) {
	var pins []Pin
	l, err := c.walk(ctx, r, limit, skip, func(_ Listing, p Pin) { pins = append(pins, p) })
	l.Pins = pins
	return l, err
}

// Walk is List for saving: it hands over each pin as soon as it is known, with
// the listing so far. A board's sections are already in it.
func (c *Client) Walk(ctx context.Context, r Ref, limit, skip int, emit func(Listing, Pin)) (Listing, error) {
	return c.walk(ctx, r, limit, skip, emit)
}

func (c *Client) walk(ctx context.Context, r Ref, limit, skip int, emit func(Listing, Pin)) (Listing, error) {
	if r.Kind == Short {
		var err error
		if r, err = c.expand(ctx, r); err != nil {
			return Listing{}, err
		}
	}
	l := Listing{Kind: r.Kind, Ref: r}
	switch r.Kind {
	case Media:
		p := Pin{Image: r.URL}
		if strings.HasPrefix(path(r.URL), "/videos/") {
			p = Pin{Video: r.URL}
		}
		emit(l, p)
		return l, nil

	case PinKind:
		if strings.HasPrefix(r.ID, "e1_") {
			return l, errors.New("Pinterest cannot look up e1_… IDs without a login; use the pin's image or video link instead")
		}
		var raw rawPin
		if err := c.one(ctx, &raw)(pinInfo(r.ID)); err != nil {
			return l, err
		}
		p, ok := raw.pin()
		if !ok {
			return l, fmt.Errorf("pin %s has no image or video: %w", r.ID, ErrChanged)
		}
		l.Title = p.Title
		emit(l, p)
		return l, nil

	case Profile:
		l.Title = r.User
		name, opts := userBoards(r.User)
		more, err := pages(ctx, c, name, opts, limit, skip, func(b rawBoard) (bool, error) {
			if b.Name == "" || b.URL == "" {
				return false, fmt.Errorf("%s: board without a name or link: %w", name, ErrChanged)
			}
			l.Boards = append(l.Boards, Item{Name: b.Name, Ref: strings.Trim(b.URL, "/"), Pins: b.PinCount})
			return true, nil
		})
		l.HasMore = more
		l.Boards = l.Boards[min(skip, len(l.Boards)):]
		return l, err

	case Search:
		l.Title = r.Query
		return l, c.pins(ctx, &l, limit, skip, emit)(searchPins(r.Query))

	case Board:
		var b rawBoard
		if err := c.one(ctx, &b)(boardInfo(r.User, r.Board)); err != nil {
			return l, err
		}
		if b.ID == "" {
			return l, fmt.Errorf("board without an ID: %w", ErrChanged)
		}
		l.Title, l.Total = b.Name, b.PinCount
		if b.SectionCount > 0 {
			name, opts := boardSections(b.ID)
			_, err := pages(ctx, c, name, opts, 0, 0, func(s rawSection) (bool, error) {
				l.Sections = append(l.Sections, Item{Name: s.Title, Ref: url.PathEscape(r.User) + "/" + url.PathEscape(r.Board) + "/" + url.PathEscape(unescape(s.Slug)), Pins: s.PinCount})
				return true, nil
			})
			if err != nil {
				return l, err
			}
		}
		return l, c.pins(ctx, &l, limit, skip, emit)(boardPins(b.ID))

	case Section:
		var s rawSection
		if err := c.one(ctx, &s)(sectionInfo(r.User, r.Board, r.Section)); err != nil {
			return l, err
		}
		if s.ID == "" {
			return l, fmt.Errorf("section without an ID: %w", ErrChanged)
		}
		l.Title, l.Total = s.Title, s.PinCount
		return l, c.pins(ctx, &l, limit, skip, emit)(sectionPins(s.ID))
	}
	return l, fmt.Errorf("cannot list %q", r.Kind)
}

// Fetch opens an image or video. It only talks to pinimg.com. The caller closes
// the body.
func (c *Client) Fetch(ctx context.Context, mediaURL string) (io.ReadCloser, string, error) {
	if err := CheckMedia(mediaURL); err != nil {
		return nil, "", err
	}
	resp, err := c.get(ctx, mediaURL, nil)
	if errors.Is(err, ErrBlocked) {
		// Some originals are listed as .png but stored as .jpg, or the reverse.
		for ext, other := range map[string]string{".png": ".jpg", ".jpg": ".png"} {
			if base, ok := strings.CutSuffix(mediaURL, ext); ok {
				if r, e := c.get(ctx, base+other, nil); e == nil {
					resp, err = r, nil
				}
			}
		}
	}
	if errors.Is(err, ErrBlocked) {
		err = errors.New("Pinterest will not serve this file")
	}
	if err != nil {
		return nil, "", err
	}
	kind := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(kind, "image/") && !strings.HasPrefix(kind, "video/") {
		resp.Body.Close()
		return nil, "", fmt.Errorf("expected an image or video, got %q", kind)
	}
	return resp.Body, kind, nil
}

// CheckMedia accepts only https links to pinimg.com.
func CheckMedia(link string) error {
	if u, err := url.Parse(link); err != nil || u.Scheme != "https" || !isMediaHost(u.Hostname()) {
		return fmt.Errorf("%q is not a Pinterest image or video link", link)
	}
	return nil
}

// expand follows a pin.it link by hand, so the target is checked before use.
func (c *Client) expand(ctx context.Context, r Ref) (Ref, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(shortenerURL, r.ID), nil)
	if err != nil {
		return r, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Transport.RoundTrip(req)
	if err != nil {
		return r, err
	}
	resp.Body.Close()
	to := resp.Header.Get("Location")
	if to == "" {
		return r, fmt.Errorf("pin.it/%s: %w", r.ID, ErrNotFound)
	}
	full, err := ParseRef(to)
	if err != nil || full.Kind == Short {
		return r, fmt.Errorf("pin.it/%s does not lead to a pin, board or profile", r.ID)
	}
	return full, nil
}

// one reads a single object into dst.
func (c *Client) one(ctx context.Context, dst any) func(string, options) error {
	return func(name string, opts options) error {
		data, _, err := c.call(ctx, name, opts)
		if err != nil {
			return err
		}
		if json.Unmarshal(data, dst) != nil {
			return fmt.Errorf("%s: %w", name, ErrChanged)
		}
		return nil
	}
}

func (c *Client) pins(ctx context.Context, l *Listing, limit, skip int, emit func(Listing, Pin)) func(string, options) error {
	return func(name string, opts options) error {
		seen, usable := 0, 0
		more, err := pages(ctx, c, name, opts, limit, skip, func(raw rawPin) (bool, error) {
			if raw.Type.v != "" && raw.Type.v != "pin" {
				return false, nil // suggestions and other cards in the feed
			}
			seen++
			p, ok := raw.pin()
			if !ok {
				l.NoMedia++
				return false, nil
			}
			if usable++; usable > skip {
				emit(*l, p)
			}
			return true, nil
		})
		l.HasMore = more
		if err == nil && seen > 0 && l.NoMedia == seen {
			return fmt.Errorf("%s: no pin has an image or video: %w", name, ErrChanged)
		}
		return err
	}
}

// pages walks a paged endpoint. add reports whether it kept the item. It stops
// once skip+limit items are kept, and reports whether more were left.
func pages[T any](ctx context.Context, c *Client, name string, opts options, limit, skip int, add func(T) (bool, error)) (bool, error) {
	if most, ok := opts["page_size"].(int); ok && limit > 0 {
		opts["page_size"] = min(max(limit+skip, minPage), most)
	}
	kept, last := 0, ""
	for {
		data, next, err := c.call(ctx, name, opts)
		if err != nil {
			return false, err
		}
		var items []json.RawMessage
		if json.Unmarshal(data, &items) != nil {
			var wrapped struct{ Results *[]json.RawMessage }
			if json.Unmarshal(data, &wrapped) != nil || wrapped.Results == nil {
				return false, fmt.Errorf("%s: no list in the reply: %w", name, ErrChanged)
			}
			items = *wrapped.Results
		}
		for _, raw := range items {
			if limit > 0 && kept == skip+limit {
				return true, nil
			}
			var item T
			if err := json.Unmarshal(raw, &item); err != nil {
				return false, fmt.Errorf("%s: %v: %w", name, err, ErrChanged)
			}
			ok, err := add(item)
			if err != nil {
				return false, err
			}
			if ok {
				kept++
			}
		}
		if next == "" || next == endOfList || next == last || len(items) == 0 {
			return false, nil
		}
		if limit > 0 && kept == skip+limit {
			return true, nil
		}
		last = next
		opts["bookmarks"] = []string{next}
	}
}

func (c *Client) call(ctx context.Context, name string, opts options) (json.RawMessage, string, error) {
	q, err := json.Marshal(map[string]any{"options": opts})
	if err != nil {
		return nil, "", err
	}
	link := siteURL + "/resource/" + name + "Resource/get/?" + url.Values{"source_url": {""}, "data": {string(q)}}.Encode()
	resp, err := c.get(ctx, link, http.Header{"Accept": {"application/json"}, handlerHeader: {handlerValue}})
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", name, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", name, err)
	}
	var e envelope
	if json.Unmarshal(body, &e) != nil || e.ResourceResponse == nil {
		return nil, "", fmt.Errorf("%s: unexpected reply: %w", name, ErrChanged)
	}
	if e.ResourceResponse.Error != nil {
		return nil, "", fmt.Errorf("%s: %s", name, e.ResourceResponse.Error.Message)
	}
	if d := e.ResourceResponse.Data; len(d) == 0 || string(d) == "null" {
		return nil, "", fmt.Errorf("%s: empty reply: %w", name, ErrChanged)
	}
	next := ""
	if b := e.Resource.Options.Bookmarks; len(b) > 0 {
		next = b[0]
	}
	return e.ResourceResponse.Data, next, nil
}

// get retries network failures, 429 and 5xx up to three times. The caller closes the body.
func (c *Client) get(ctx context.Context, link string, h http.Header) (*http.Response, error) {
	wait := c.pause
	for try := 1; ; try++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
		if err != nil {
			return nil, err
		}
		for k, v := range h {
			req.Header[http.CanonicalHeaderKey(k)] = v
		}
		req.Header.Set("User-Agent", userAgent)
		resp, err := c.http.Do(req)
		if err == nil {
			if resp.StatusCode == http.StatusOK {
				return resp, nil
			}
			resp.Body.Close()
			switch {
			case resp.StatusCode == http.StatusNotFound:
				return nil, ErrNotFound
			case resp.StatusCode == http.StatusTooManyRequests:
				err = ErrBlocked
				if s, e := strconv.Atoi(resp.Header.Get("Retry-After")); e == nil && s > 0 {
					wait = min(time.Duration(s)*time.Second, 30*time.Second)
				}
			case resp.StatusCode >= 500:
				err = fmt.Errorf("Pinterest had a server error (%s)", resp.Status)
			case resp.StatusCode == http.StatusForbidden:
				return nil, ErrBlocked
			default:
				return nil, fmt.Errorf("unexpected status %s", resp.Status)
			}
		} else if ctx.Err() != nil {
			return nil, ctx.Err()
		} else if errors.Is(err, errRedirect) {
			return nil, err
		}
		if try == 3 {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
		wait *= 3
	}
}

func (r rawPin) pin() (Pin, bool) {
	orig := largest(r.Images.v)
	p := Pin{
		ID: r.ID.v, Link: r.Link.v, Color: r.DominantColor.v,
		Title: first(r.Title.v, r.GridTitle.v, r.Description.v),
		Alt:   first(r.AltText.v, r.AutoAltText.v, r.SEOAltText.v),
		Image: orig.URL, Width: orig.Width, Height: orig.Height,
		Thumb: first(r.Images.v["236x"].URL, orig.URL),
		Video: r.Videos.v.best(),
	}
	if p.Video == "" {
		for _, page := range r.StoryPinData.v.Pages {
			for _, b := range page.Blocks {
				p.Video = first(p.Video, b.Video.best())
			}
		}
	}
	for _, s := range r.Carousel.v.Slots {
		img := largest(s.Images.v).URL
		slide := Slide{Image: fullSize(img), Thumb: first(s.Images.v["236x"].URL, img), Video: s.Videos.v.best()}
		if slide.Media() != "" {
			p.Slides = append(p.Slides, slide)
		}
	}
	return p, p.Files()[0] != ""
}

// largest is the original, or the widest size there is.
func largest(sizes map[string]rawMedia) rawMedia {
	best := sizes["orig"]
	if best.URL == "" {
		for _, m := range sizes {
			if m.Width > best.Width {
				best = m
			}
		}
	}
	return best
}

// best prefers the widest mp4, then the H.264 stream, then any stream. Equal
// widths go to the first link in order, which is the higher-bitrate "720p" file.
func (v *rawVideo) best() string {
	if v == nil {
		return ""
	}
	mp4, any := rawMedia{}, ""
	for _, m := range v.VideoList {
		if strings.HasSuffix(path(m.URL), ".mp4") {
			if mp4.URL == "" || m.Width > mp4.Width || (m.Width == mp4.Width && m.URL < mp4.URL) {
				mp4 = m
			}
		} else if m.URL > any {
			any = m.URL // stable choice: map order is random
		}
	}
	return first(mp4.URL, v.VideoList["V_HLSV4"].URL, any)
}

func first(s ...string) string {
	for _, v := range s {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func path(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return u.Path
}

func unescape(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}
