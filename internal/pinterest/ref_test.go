package pinterest

import "testing"

func TestParseRef(t *testing.T) {
	good := map[string]Ref{
		"user":                                   {Kind: Profile, User: "user"},
		"https://www.pinterest.com/user/_saved/": {Kind: Profile, User: "user"},
		"user/board":                             {Kind: Board, User: "user", Board: "board"},
		"https://in.pinterest.com/user/my-board/?invite=1#x": {Kind: Board, User: "user", Board: "my-board"},
		"www.pinterest.co.uk/user/board/part":                {Kind: Section, User: "user", Board: "board", Section: "part"},
		"https://www.pinterest.com/flory/abc-%E8%91%89/":     {Kind: Board, User: "flory", Board: "abc-葉"},
		"pin/123": {Kind: PinKind, ID: "123"},
		"https://www.pinterest.com/pin/a-title--123/":              {Kind: PinKind, ID: "123"},
		"https://www.pinterest.com/pin/123/sent/?invite_code=a":    {Kind: PinKind, ID: "123"},
		"https://pin.it/3xa5RlZ":                                   {Kind: Short, ID: "3xa5RlZ"},
		"pin.it/3xa5RlZ":                                           {Kind: Short, ID: "3xa5RlZ"},
		"https://www.pinterest.com/search/pins/?q=red%20car&rs=ty": {Kind: Search, Query: "red car"},
		"https://i.pinimg.com/originals/a/b.jpg":                   {Kind: Media, URL: "https://i.pinimg.com/originals/a/b.jpg"},
	}
	for in, want := range good {
		if got, err := ParseRef(in); err != nil || got != want {
			t.Errorf("ParseRef(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{
		"", "red car", "https://evil.example/user/board", "https://pinterest.com.evil.example/a/b",
		"https://evilpinterest.com/a/b", "https://i.pinimg.com.evil.example/a.jpg",
		"https://www.pinterest.com/", "https://www.pinterest.com/ideas/food/123/",
		"pin/../../etc", "https://pin.it/a/b", "https://www.pinterest.com/search/users/?q=x", "a/b/c/d",
	} {
		if got, err := ParseRef(in); err == nil {
			t.Errorf("ParseRef(%q) = %+v; want an error", in, got)
		}
	}
}
