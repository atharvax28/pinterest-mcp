package pinterest

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fake func(*http.Request) (int, string, http.Header)

func (f fake) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body, h := f(r)
	if h == nil {
		h = http.Header{}
	}
	return &http.Response{StatusCode: code, Status: fmt.Sprint(code), Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func reply(data, next string) string {
	return fmt.Sprintf(`{"resource_response":{"data":%s},"resource":{"options":{"bookmarks":[%q]}}}`, data, next)
}

func pin(n int) string {
	return fmt.Sprintf(`{"type":"pin","id":"%d","images":{"orig":{"url":"https://i.pinimg.com/originals/%d.jpg","width":9,"height":9}}}`, n, n)
}

var search = Ref{Kind: Search, Query: "x"}

func TestPinterestUsesHTTP11(t *testing.T) {
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Proto != "HTTP/1.1" {
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()

	c := NewClient()
	tr := c.http.Transport.(*http.Transport)
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{}
	}
	tr.TLSClientConfig.RootCAs = x509.NewCertPool()
	tr.TLSClientConfig.RootCAs.AddCert(s.Certificate())
	resp, err := c.get(t.Context(), s.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

func TestPaging(t *testing.T) {
	c := NewTestClient(fake(func(r *http.Request) (int, string, http.Header) {
		if strings.Contains(r.URL.Query().Get("data"), "NEXT") {
			return 200, reply("["+pin(3)+"]", endOfList), nil
		}
		return 200, reply(`{"results":[`+pin(1)+`,{"type":"story","id":"s"},`+pin(2)+`]}`, "NEXT"), nil
	}))
	for _, tc := range []struct {
		limit, skip int
		ids         string
		more        bool
	}{{0, 0, "1 2 3", false}, {2, 0, "1 2", true}, {1, 1, "2", true}, {5, 2, "3", false}, {5, 9, "", false}} {
		l, err := c.List(context.Background(), search, tc.limit, tc.skip)
		var ids []string
		for _, p := range l.Pins {
			ids = append(ids, p.ID)
		}
		if got := strings.Join(ids, " "); err != nil || got != tc.ids || l.HasMore != tc.more {
			t.Errorf("limit %d skip %d: got %q more=%v err=%v; want %q more=%v", tc.limit, tc.skip, got, l.HasMore, err, tc.ids, tc.more)
		}
	}
}

// The old downloader said "no items found" when Pinterest changed. Never do that.
func TestFormatChangesAreErrors(t *testing.T) {
	for name, body := range map[string]string{
		"a web page":          "<html>",
		"no envelope":         `{}`,
		"null data":           reply("null", ""),
		"no list":             reply(`{"items":[]}`, ""),
		"pins without images": reply(`[{"type":"pin","id":"1"}]`, ""),
		"field changed type":  reply(`[{"type":"pin","id":"1","images":"x"}]`, ""),
	} {
		c := NewTestClient(fake(func(*http.Request) (int, string, http.Header) { return 200, body, nil }))
		if _, err := c.List(context.Background(), search, 5, 0); !errors.Is(err, ErrChanged) {
			t.Errorf("%s: got %v, want ErrChanged", name, err)
		}
	}
}

// Seen live: suggestion cards carry an object where pins have a text title.
func TestOddCardsDoNotLoseTheList(t *testing.T) {
	odd := `{"type":"story","id":"s","title":{"format":"More ideas"},"images":[]}`
	oddPin := `{"type":"pin","id":"9","title":{"x":1},"images":{"orig":{"url":"https://i.pinimg.com/originals/9.jpg"}}}`
	noMedia := `{"type":"pin","id":"8","images":"gone"}`
	c := NewTestClient(fake(func(*http.Request) (int, string, http.Header) {
		return 200, reply("["+strings.Join([]string{pin(1), odd, oddPin, noMedia}, ",")+"]", ""), nil
	}))
	l, err := c.List(context.Background(), search, 0, 0)
	if err != nil || len(l.Pins) != 2 || l.NoMedia != 1 {
		t.Errorf("got %+v, %v", l, err)
	}
}

func TestEmptySearchIsNotAnError(t *testing.T) {
	c := NewTestClient(fake(func(*http.Request) (int, string, http.Header) { return 200, reply(`{"results":[]}`, ""), nil }))
	if l, err := c.List(context.Background(), search, 5, 0); err != nil || len(l.Pins) != 0 {
		t.Errorf("got %+v, %v", l, err)
	}
}

func TestRetries(t *testing.T) {
	for _, tc := range []struct {
		code, calls int
		want        error
	}{{429, 3, ErrBlocked}, {500, 3, nil}, {403, 1, ErrBlocked}, {404, 1, ErrNotFound}} {
		calls := 0
		c := NewTestClient(fake(func(*http.Request) (int, string, http.Header) { calls++; return tc.code, "", nil }))
		_, err := c.List(context.Background(), search, 5, 0)
		if err == nil || calls != tc.calls || (tc.want != nil && !errors.Is(err, tc.want)) {
			t.Errorf("status %d: %d calls, %v", tc.code, calls, err)
		}
	}
	calls := 0
	c := NewTestClient(fake(func(*http.Request) (int, string, http.Header) {
		if calls++; calls < 3 {
			return 503, "", nil
		}
		return 200, reply("["+pin(1)+"]", ""), nil
	}))
	if l, err := c.List(context.Background(), search, 5, 0); err != nil || len(l.Pins) != 1 {
		t.Errorf("did not recover: %v", err)
	}
}

func TestFetchStaysOnPinterest(t *testing.T) {
	calls := 0
	c := NewTestClient(fake(func(r *http.Request) (int, string, http.Header) {
		calls++
		return 302, "", http.Header{"Location": {"https://evil.example/x.jpg"}}
	}))
	for _, link := range []string{"https://evil.example/a.jpg", "http://i.pinimg.com/a.jpg", "file:///c:/x", "https://localhost/a.jpg"} {
		if _, _, err := c.Fetch(context.Background(), link); err == nil || calls != 0 {
			t.Errorf("%s: err=%v calls=%d", link, err, calls)
		}
	}
	if _, _, err := c.Fetch(context.Background(), "https://i.pinimg.com/a.jpg"); err == nil || calls != 1 {
		t.Errorf("off-site redirect: err=%v calls=%d", err, calls)
	}
}

func TestShortLink(t *testing.T) {
	to := ""
	c := NewTestClient(fake(func(r *http.Request) (int, string, http.Header) {
		if r.URL.Host == "api.pinterest.com" {
			return 302, "", http.Header{"Location": {to}}
		}
		return 200, reply(pin(7), ""), nil
	}))
	to = "https://www.pinterest.com/pin/7/sent/?x=1"
	if l, err := c.List(context.Background(), Ref{Kind: Short, ID: "a"}, 1, 0); err != nil || l.Pins[0].ID != "7" {
		t.Errorf("got %+v, %v", l, err)
	}
	to = "https://evil.example/pin/7"
	if _, err := c.List(context.Background(), Ref{Kind: Short, ID: "a"}, 1, 0); err == nil {
		t.Error("followed a short link off Pinterest")
	}
}

func TestBestVideo(t *testing.T) {
	v := &rawVideo{VideoList: map[string]rawMedia{
		"V_HLS_AV1": {URL: "https://v1.pinimg.com/av1.m3u8"}, "V_HLSV4": {URL: "https://v1.pinimg.com/h264.m3u8"},
	}}
	if got := v.best(); !strings.HasSuffix(got, "h264.m3u8") {
		t.Error(got)
	}
	v.VideoList["a"] = rawMedia{URL: "https://v1.pinimg.com/s.mp4", Width: 1}
	v.VideoList["b"] = rawMedia{URL: "https://v1.pinimg.com/l.mp4", Width: 2}
	if got := v.best(); !strings.HasSuffix(got, "l.mp4") {
		t.Error(got)
	}
	v.VideoList["c"] = rawMedia{URL: "https://v1.pinimg.com/expMp4/x_t4.mp4", Width: 3}
	v.VideoList["d"] = rawMedia{URL: "https://v1.pinimg.com/720p/x.mp4", Width: 3}
	for range 50 { // map order is random
		if got := v.best(); !strings.HasSuffix(got, "720p/x.mp4") {
			t.Fatal(got)
		}
	}
}
