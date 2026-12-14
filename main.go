// Command pin searches, browses and saves public Pinterest pins, as a command
// line tool and as an MCP server.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"pinterest-mcp/internal/pinterest"
	"pinterest-mcp/internal/save"
)

const version = "1.0.0"

const usage = `pin - search, browse and save public Pinterest pins (no login)

  pin search <words>      find pins by topic
  pin browse <link>       list a profile, board, section or pin
  pin save <link>...      download images and videos
  pin doctor              check that Pinterest still works with this tool
  pin mcp                 run as an MCP server (for Claude Code)
  pin version

Links can be pasted from the browser or short: user, user/board,
user/board/section, pin/123, pin.it/abc

Options
  -n <number>    how many to list (default 25) or save (default all)
  -skip <number> skip this many when listing
  -json          print a list as JSON
  -save          with search: save the results instead of listing them
  -d <folder>    where to save (default: current folder)
  -in <name>     category folder inside it, such as wallpapers or posters/batman
                 (default: named after the search or board; links go to unsorted)
`

type usageError struct{ error }

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := run(ctx, pinterest.NewClient(), os.Args[1:], os.Stdout, os.Stderr)
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, "pin:", err)
	if errors.As(err, new(usageError)) {
		os.Exit(2)
	}
	os.Exit(1)
}

func run(ctx context.Context, c *pinterest.Client, args []string, out, log io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(out, usage)
		return nil
	}
	fs := flag.NewFlagSet("pin", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	n := fs.Int("n", -1, "")
	skip := fs.Int("skip", 0, "")
	asJSON := fs.Bool("json", false, "")
	saveAll := fs.Bool("save", false, "")
	dir := fs.String("d", "", "")
	category := fs.String("in", "", "")

	// Options may come before or after the links.
	var rest []string
	for a := args[1:]; len(a) > 0; {
		if err := fs.Parse(a); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprint(out, usage)
				return nil
			}
			return usageError{err}
		}
		if a = fs.Args(); len(a) > 0 {
			rest, a = append(rest, a[0]), a[1:]
		}
	}

	saveTo := func(refs []pinterest.Ref, limit, skip int) error {
		rep, err := save.Save(ctx, c, refs, cmp.Or(*dir, "."), *category, limit, skip, func(s string) { fmt.Fprintln(log, s) })
		fmt.Fprint(out, reportText(rep))
		if err == nil && len(rep.Failed) > 0 {
			err = fmt.Errorf("%d could not be saved", len(rep.Failed))
		}
		return err
	}

	switch args[0] {
	case "search", "browse":
		words := strings.TrimSpace(strings.Join(rest, " "))
		if words == "" {
			return usageError{fmt.Errorf("%s needs something to look for", args[0])}
		}
		r := pinterest.Ref{Kind: pinterest.Search, Query: words}
		if args[0] == "browse" {
			var err error
			if r, err = pinterest.ParseRef(words); err != nil {
				return usageError{err}
			}
		}
		switch {
		case *saveAll && args[0] == "browse":
			return usageError{errors.New("-save works with search; for a link, use pin save <link>")}
		case *saveAll && *asJSON:
			return usageError{errors.New("use -save or -json, not both")}
		case *saveAll:
			limit := bound(*n, 25, 5000)
			fmt.Fprintf(log, "saving up to %d results for %q\n", limit, words)
			return saveTo([]pinterest.Ref{r}, limit, max(*skip, 0))
		case *dir != "" || *category != "":
			return usageError{errors.New("-d and -in need -save; without it nothing is saved")}
		}
		l, err := c.List(ctx, r, bound(*n, 25, 5000), max(*skip, 0))
		if err != nil {
			return err
		}
		if *asJSON {
			e := json.NewEncoder(out)
			e.SetIndent("", "  ")
			e.SetEscapeHTML(false)
			return e.Encode(l)
		}
		fmt.Fprint(out, listingText(l, max(*skip, 0)))
		return nil

	case "save":
		if len(rest) == 0 {
			return usageError{errors.New("save needs at least one link")}
		}
		refs, err := parseAll(rest)
		if err != nil {
			return usageError{err}
		}
		return saveTo(refs, max(*n, 0), 0)

	case "doctor":
		return doctor(ctx, c, out)
	case "mcp":
		return newServer(c).Run(ctx, &mcp.StdioTransport{})
	case "version", "-version", "--version":
		fmt.Fprintln(out, version)
		return nil
	case "help", "-h", "-help", "--help":
		fmt.Fprint(out, usage)
		return nil
	}
	return usageError{fmt.Errorf("unknown command %q; run pin help", args[0])}
}
