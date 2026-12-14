package main

import (
	"fmt"
	"strings"

	"pinterest-mcp/internal/pinterest"
	"pinterest-mcp/internal/save"
)

// listingText is what both people and Claude read.
func listingText(l pinterest.Listing, skip int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s", l.Kind, l.Title)
	if l.Total > 0 {
		fmt.Fprintf(&b, " (Pinterest says %d pins)", l.Total)
	}
	b.WriteByte('\n')
	for _, group := range []struct {
		name  string
		items []pinterest.Item
	}{{"Boards", l.Boards}, {"Sections", l.Sections}} {
		if len(group.items) > 0 {
			fmt.Fprintf(&b, "\n%s:\n", group.name)
			for _, i := range group.items {
				fmt.Fprintf(&b, "- %s (%d pins): %s\n", i.Name, i.Pins, i.Ref)
			}
		}
	}
	for i, p := range l.Pins {
		fmt.Fprintf(&b, "\n%d. %s\n", skip+i+1, clip(p.Title, "(no title)"))
		if p.Alt != "" && p.Alt != p.Title {
			fmt.Fprintf(&b, "   shows: %s\n", clip(p.Alt, ""))
		}
		if p.Width > 0 {
			fmt.Fprintf(&b, "   size: %dx%d, main color %s\n", p.Width, p.Height, clip(p.Color, "unknown"))
		}
		if p.Image != "" {
			label := "image"
			if p.Video != "" {
				label = "video cover"
			}
			fmt.Fprintf(&b, "   %s: %s\n", label, p.Image)
		}
		if p.Video != "" {
			fmt.Fprintf(&b, "   video: %s\n", p.Video)
		}
		if len(p.Slides) > 0 {
			fmt.Fprintf(&b, "   carousel, %d slides:\n", len(p.Slides))
			for _, link := range p.Files() {
				fmt.Fprintf(&b, "     %s\n", link)
			}
		}
		if p.Link != "" {
			fmt.Fprintf(&b, "   source: %s\n", p.Link)
		}
	}
	if len(l.Pins)+len(l.Boards)+len(l.Sections) == 0 {
		b.WriteString("\nNothing here.\n")
	}
	if l.NoMedia > 0 {
		fmt.Fprintf(&b, "\n%d pins had no usable image or video.\n", l.NoMedia)
	}
	if l.HasMore {
		fmt.Fprintf(&b, "\nMore available: skip %d to continue.\n", skip+max(len(l.Pins), len(l.Boards)))
	}
	return b.String()
}

func reportText(r save.Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Saved %d, skipped %d (already there or repeated), failed %d.\nFolder: %s\n", len(r.Saved), r.Skipped, len(r.Failed), r.Dir)
	if len(r.Folders) > 0 {
		fmt.Fprintf(&b, "Categories there now: %s\n", strings.Join(r.Folders, ", "))
	}
	if r.NoMedia > 0 {
		fmt.Fprintf(&b, "%d pins had no usable image or video.\n", r.NoMedia)
	}
	for _, n := range r.Notes {
		fmt.Fprintf(&b, "Note: %s\n", n)
	}
	for _, f := range r.Failed {
		fmt.Fprintf(&b, "Failed: %s: %s\n", f.Link, f.Error)
	}
	if len(r.Saved) > 0 {
		b.WriteString("Files (the code after __ is the one in the pin's link):\n")
	}
	for _, s := range r.Saved {
		fmt.Fprintf(&b, "- %s\n", s)
	}
	return b.String()
}

func clip(s, empty string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return empty
	}
	if r := []rune(s); len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return s
}
