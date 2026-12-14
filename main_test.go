package main

import (
	"bytes"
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

// threeResults answers any search with three pins.
type threeResults struct{}

func (threeResults) RoundTrip(r *http.Request) (*http.Response, error) {
	body := "\xff\xd8\xff jpeg"
	if r.URL.Host == "www.pinterest.com" {
		var pins []string
		for _, c := range []string{"a", "b", "c"} {
			pins = append(pins, fmt.Sprintf(`{"type":"pin","title":"Pin %s","images":{"orig":{"url":"https://i.pinimg.com/originals/%s.jpg"}}}`, c, strings.Repeat(c, 32)))
		}
		body = `{"resource_response":{"data":{"results":[` + strings.Join(pins, ",") + `]}}}`
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/jpeg"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func TestSearchSave(t *testing.T) {
	for _, tc := range []struct{ options, want string }{
		{"-save", "pin-a pin-b pin-c"},
		{"-n 2 -save", "pin-a pin-b"},
		{"-n 1 -skip 1 --save", "pin-b"}, // the same pin the list would show
	} {
		dir := t.TempDir()
		args := append([]string{"search", "red", "car", "-d", dir}, strings.Fields(tc.options)...)
		var log bytes.Buffer
		if err := run(context.Background(), pinterest.NewTestClient(threeResults{}), args, io.Discard, &log); err != nil {
			t.Fatal(tc.options, err)
		}
		files, _ := os.ReadDir(filepath.Join(dir, "red-car"))
		var got []string
		for _, f := range files {
			name, _, _ := strings.Cut(f.Name(), "__")
			got = append(got, name)
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s saved %q, want %q", tc.options, got, tc.want)
		}
		if !strings.Contains(log.String(), `"red car"`) {
			t.Errorf("%s does not say what it searched for: %s", tc.options, log.String())
		}
	}
}

func TestSaveOptionMisuse(t *testing.T) {
	for _, line := range []string{"search x -save -json", "search x -d somewhere", "search x -in cars", "browse user/board -save"} {
		err := run(context.Background(), pinterest.NewTestClient(threeResults{}), strings.Fields(line), io.Discard, io.Discard)
		if !errors.As(err, new(usageError)) {
			t.Errorf("pin %s: got %v, want a usage error", line, err)
		}
	}
}
