package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"pinterest-mcp/internal/pinterest"
)

type fake struct{}

func (fake) RoundTrip(r *http.Request) (*http.Response, error) {
	h, body := http.Header{"Content-Type": {"image/jpeg"}}, "jpeg"
	if r.URL.Host == "www.pinterest.com" {
		body = `{"resource_response":{"data":{"results":[{"type":"pin","id":"1","title":"Hello","images":{"orig":{"url":"https://i.pinimg.com/originals/a.jpg"}}}]}}}`
	}
	if strings.Contains(r.URL.Path, "/PinResource/") {
		slide := `{"images":{"236x":{"url":"https://i.pinimg.com/236x/s%d.jpg","width":236}}}`
		body = fmt.Sprintf(`{"resource_response":{"data":{"id":"5","images":{"orig":{"url":"https://i.pinimg.com/originals/s1.jpg"}},"carousel_data":{"carousel_slots":[`+slide+","+slide+`]}}}}`, 1, 2)
	}
	return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func TestServer(t *testing.T) {
	ctx := context.Background()
	a, b := mcp.NewInMemoryTransports()
	if _, err := newServer(pinterest.NewTestClient(fake{})).Connect(ctx, a, nil); err != nil {
		t.Fatal(err)
	}
	s, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	call := func(tool string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		r, err := s.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatal(tool, err)
		}
		return r
	}

	r := call("pinterest_search", map[string]any{"query": "x", "limit": 3})
	if r.IsError || len(r.Content) != 3 {
		t.Fatalf("want text, label and preview; got %d items, error %v", len(r.Content), r.IsError)
	}
	if text := r.Content[0].(*mcp.TextContent).Text; !strings.Contains(text, "Hello") || !strings.Contains(text, "originals/a.jpg") {
		t.Error(text)
	}
	if img, ok := r.Content[2].(*mcp.ImageContent); !ok || string(img.Data) != "jpeg" {
		t.Errorf("no preview: %+v", r.Content[2])
	}
	if r := call("pinterest_search", map[string]any{"query": "x", "previews": 0}); len(r.Content) != 1 {
		t.Error("previews: 0 still sent images")
	}
	r = call("pinterest_browse", map[string]any{"ref": "pin/5"})
	if len(r.Content) != 5 { // text, then a label and a preview for each slide
		t.Fatalf("carousel: got %d items", len(r.Content))
	}
	if label := r.Content[3].(*mcp.TextContent).Text; label != "Preview of slide 2:" {
		t.Error(label)
	}
	if text := r.Content[0].(*mcp.TextContent).Text; !strings.Contains(text, "carousel, 2 slides") || !strings.Contains(text, "originals/s2.jpg") {
		t.Error(text)
	}
	if r := call("pinterest_save", map[string]any{"refs": []string{"pin/1"}, "dir": "relative"}); !r.IsError {
		t.Error("accepted a relative folder")
	}
	if r := call("pinterest_browse", map[string]any{"ref": "https://evil.example/a"}); !r.IsError {
		t.Error("accepted a link that is not Pinterest")
	}
}
