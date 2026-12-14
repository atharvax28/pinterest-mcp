// Package pinterest is the only code that knows how Pinterest works.
package pinterest

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

type Kind string

const (
	Search  Kind = "search"
	Profile Kind = "profile"
	Board   Kind = "board"
	Section Kind = "section"
	PinKind Kind = "pin"
	Short   Kind = "short link"
	Media   Kind = "media"
)

// Ref is anything you can point at on Pinterest: a pasted link or a shorthand.
type Ref struct {
	Kind                        Kind
	User, Board, Section, Query string
	ID                          string // pin or pin.it code
	URL                         string // direct image or video link
}

var (
	pinterestHost = regexp.MustCompile(`^([a-z0-9-]+\.)?pinterest\.(com|[a-z]{2}|com?\.[a-z]{2})$`)
	pinID         = regexp.MustCompile(`^(\d+|e1_[A-Za-z0-9_-]+)$`)
	shortCode     = regexp.MustCompile(`^[A-Za-z0-9]+$`)
	notProfiles   = map[string]bool{"ideas": true, "categories": true, "topics": true, "explore": true, "today": true, "settings": true, "business": true}
	profileTabs   = map[string]bool{"_created": true, "_saved": true, "boards": true, "pins": true}
)

// ParseRef reads a Pinterest link, a pin.it or pinimg.com link, or a shorthand
// such as "user", "user/board", "user/board/section" or "pin/123".
func ParseRef(s string) (Ref, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Ref{}, errors.New("empty link")
	}
	raw, isLink := s, strings.Contains(s, "://")
	if first, _, _ := strings.Cut(s, "/"); !isLink && looksLikeHost(strings.ToLower(first)) {
		raw, isLink = "https://"+s, true
	}
	u, err := url.Parse(raw)
	if err != nil {
		return Ref{}, fmt.Errorf("cannot read %q as a link", s)
	}
	parts := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	if isLink {
		host := strings.ToLower(u.Hostname())
		switch {
		case host == "pin.it":
			if len(parts) != 1 || !shortCode.MatchString(parts[0]) {
				return Ref{}, fmt.Errorf("%q is not a valid pin.it link", s)
			}
			return Ref{Kind: Short, ID: parts[0]}, nil
		case isMediaHost(host):
			u.Scheme = "https"
			return Ref{Kind: Media, URL: u.String()}, nil
		case !pinterestHost.MatchString(host):
			return Ref{}, fmt.Errorf("%q is not a Pinterest link", s)
		}
	}
	if len(parts) == 0 {
		return Ref{}, fmt.Errorf("%q does not point at a profile, board, section, pin or search", s)
	}
	switch {
	case parts[0] == "pin" && len(parts) >= 2:
		id := parts[1]
		if i := strings.LastIndex(id, "--"); i >= 0 && !strings.HasPrefix(id, "e1_") {
			id = id[i+2:] // pin/some-title--123
		}
		if !pinID.MatchString(id) {
			return Ref{}, fmt.Errorf("%q has no valid pin ID", s)
		}
		return Ref{Kind: PinKind, ID: id}, nil
	case parts[0] == "search":
		q := strings.TrimSpace(u.Query().Get("q"))
		if q == "" || (len(parts) > 1 && parts[1] != "pins") {
			return Ref{}, fmt.Errorf("%q is not a pin search link", s)
		}
		return Ref{Kind: Search, Query: q}, nil
	case notProfiles[parts[0]] || strings.ContainsAny(parts[0], " \t"):
		return Ref{}, fmt.Errorf("%q is not a profile, board, section or pin; use search for topics", s)
	case len(parts) == 1 || (len(parts) == 2 && profileTabs[parts[1]]):
		return Ref{Kind: Profile, User: parts[0]}, nil
	case len(parts) == 2:
		return Ref{Kind: Board, User: parts[0], Board: parts[1]}, nil
	case len(parts) == 3:
		return Ref{Kind: Section, User: parts[0], Board: parts[1], Section: parts[2]}, nil
	}
	return Ref{}, fmt.Errorf("%q has too many parts for a Pinterest link", s)
}

func (r Ref) String() string {
	switch r.Kind {
	case Search:
		return "search " + r.Query
	case PinKind:
		return "pin/" + r.ID
	case Short:
		return "pin.it/" + r.ID
	case Media:
		return r.URL
	}
	return strings.TrimRight(r.User+"/"+r.Board+"/"+r.Section, "/")
}

func looksLikeHost(h string) bool {
	return h == "pin.it" || isMediaHost(h) || pinterestHost.MatchString(h)
}

func isMediaHost(h string) bool { return strings.HasSuffix(h, ".pinimg.com") }
