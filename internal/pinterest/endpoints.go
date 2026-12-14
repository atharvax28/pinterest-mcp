package pinterest

import (
	"encoding/json"
	"regexp"
)

// Everything Pinterest can change lives in this file. If `pin doctor` reports
// a broken endpoint, start here.

const (
	siteURL      = "https://www.pinterest.com"
	shortenerURL = "https://api.pinterest.com/url_shortener/%s/redirect/"
	userAgent    = "pinterest-mcp/1.0"

	// Pinterest answers 403 without this header.
	handlerHeader = "X-Pinterest-PWS-Handler"
	handlerValue  = "www/[username].js"

	// Page sizes. Bigger pages list faster, but each endpoint has its own
	// ceiling: above it a search answers an empty list and a section answers 400.
	minPage, normalPage, bigPage = 25, 50, 100
)

type options map[string]any

func searchPins(query string) (string, options) {
	return "BaseSearch", options{"query": query, "scope": "pins", "page_size": bigPage}
}

func userBoards(user string) (string, options) {
	return "Boards", options{"username": user, "field_set_key": "profile_grid_item", "sort": "last_pinned_to", "page_size": normalPage}
}

func boardInfo(user, slug string) (string, options) {
	return "Board", options{"username": user, "slug": slug, "field_set_key": "detailed"}
}

func boardPins(id string) (string, options) {
	return "BoardFeed", options{"board_id": id, "field_set_key": "react_grid_pin", "page_size": bigPage}
}

func boardSections(id string) (string, options) {
	return "BoardSections", options{"board_id": id, "page_size": normalPage}
}

func sectionInfo(user, board, slug string) (string, options) {
	return "BoardSection", options{"username": user, "board_slug": board, "section_slug": slug}
}

func sectionPins(id string) (string, options) {
	return "BoardSectionPins", options{"section_id": id, "page_size": normalPage}
}

func pinInfo(id string) (string, options) {
	return "Pin", options{"id": id, "field_set_key": "detailed"}
}

type envelope struct {
	ResourceResponse *struct {
		Data  json.RawMessage `json:"data"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	} `json:"resource_response"`
	Resource struct {
		Options struct {
			Bookmarks []string `json:"bookmarks"`
		} `json:"options"`
	} `json:"resource"`
}

// endOfList is the bookmark Pinterest sends with the last page.
const endOfList = "-end-"

type rawBoard struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	URL          string `json:"url"`
	PinCount     int    `json:"pin_count"`
	SectionCount int    `json:"section_count"`
}

type rawSection struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Slug     string `json:"slug"`
	PinCount int    `json:"pin_count"`
}

type rawMedia struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type rawVideo struct {
	VideoList map[string]rawMedia `json:"video_list"`
}

// rawPin reads every field loosely. Feeds mix in cards whose fields have other
// types, and one odd card must not lose the whole board. Pins left without
// media are counted, and a list where every pin is unreadable is an error.
type rawPin struct {
	ID            loose[string]              `json:"id"`
	Type          loose[string]              `json:"type"`
	Title         loose[string]              `json:"title"`
	GridTitle     loose[string]              `json:"grid_title"`
	Description   loose[string]              `json:"description"`
	AltText       loose[string]              `json:"alt_text"`
	AutoAltText   loose[string]              `json:"auto_alt_text"`
	SEOAltText    loose[string]              `json:"seo_alt_text"`
	Link          loose[string]              `json:"link"`
	DominantColor loose[string]              `json:"dominant_color"`
	Images        loose[map[string]rawMedia] `json:"images"`
	Videos        loose[*rawVideo]           `json:"videos"`
	StoryPinData  loose[struct {
		Pages []struct {
			Blocks []struct {
				Video *rawVideo `json:"video"`
			} `json:"blocks"`
		} `json:"pages"`
	}] `json:"story_pin_data"`
	Carousel loose[struct {
		Slots []struct {
			Images loose[map[string]rawMedia] `json:"images"`
			Videos loose[*rawVideo]           `json:"videos"`
		} `json:"carousel_slots"`
	}] `json:"carousel_data"`
}

// sizeDir is the folder that sets an image's size, as in /736x/ab/cd/ef/ID.jpg.
var sizeDir = regexp.MustCompile(`^https://i\.pinimg\.com/[0-9]+x[0-9]*/`)

// fullSize turns a resized image link into the original. Slides only list
// resized ones.
func fullSize(link string) string {
	return sizeDir.ReplaceAllString(link, "https://i.pinimg.com/originals/")
}

// loose holds a T, or the zero value if the JSON has another type.
type loose[T any] struct{ v T }

func (l *loose[T]) UnmarshalJSON(b []byte) error {
	var v T
	if json.Unmarshal(b, &v) == nil {
		l.v = v
	}
	return nil
}
