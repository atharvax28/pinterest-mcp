package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"pinterest-mcp/internal/pinterest"
)

// Public pages used as test subjects. If one is deleted, pick another.
const (
	testUser    = "Foodrecipessmith"
	testBoard   = "food-recipes"
	testSection = "condiments"
	testPin     = "819444094683773705"
)

func doctor(ctx context.Context, c *pinterest.Client, out io.Writer) error {
	var image string
	pins := func(r pinterest.Ref) func() error {
		return func() error {
			l, err := c.List(ctx, r, 100, 0) // full pages, as save uses
			if err == nil && len(l.Pins) == 0 {
				err = errors.New("no pins came back")
			}
			if err == nil {
				image = l.Pins[0].Image
			}
			return err
		}
	}
	broken := 0
	for _, t := range []struct {
		name string
		run  func() error
	}{
		{"search", pins(pinterest.Ref{Kind: pinterest.Search, Query: "architecture"})},
		{"profile", func() error {
			l, err := c.List(ctx, pinterest.Ref{Kind: pinterest.Profile, User: testUser}, 100, 0)
			if err == nil && len(l.Boards) == 0 {
				err = errors.New("no boards came back")
			}
			return err
		}},
		{"board and its sections", pins(pinterest.Ref{Kind: pinterest.Board, User: testUser, Board: testBoard})},
		{"section", pins(pinterest.Ref{Kind: pinterest.Section, User: testUser, Board: testBoard, Section: testSection})},
		{"single pin", pins(pinterest.Ref{Kind: pinterest.PinKind, ID: testPin})},
		{"image download", func() error {
			body, _, err := c.Fetch(ctx, image)
			if err == nil {
				body.Close()
			}
			return err
		}},
	} {
		if err := t.run(); err != nil {
			broken++
			fmt.Fprintf(out, "BROKEN  %s: %v\n", t.name, err)
			if errors.Is(err, pinterest.ErrNotFound) {
				fmt.Fprintln(out, "        The test page may be gone. Try another one in doctor.go before changing anything else.")
			}
			continue
		}
		fmt.Fprintf(out, "ok      %s\n", t.name)
	}
	if broken > 0 {
		return fmt.Errorf("%d of 6 checks failed", broken)
	}
	return nil
}
