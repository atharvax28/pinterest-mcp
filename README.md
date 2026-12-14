# pinterest-mcp

Search, browse and save public Pinterest pins from the command line (`pin`) or
from Claude Code (MCP server). One program, no login, no API key.

## Use it

```
pin search brutalist portfolio website     find pins by topic
pin browse user/board                      list a profile, board, section or pin
pin save <link>... -d D:\refs              download images and videos
pin doctor                                 check that Pinterest still works with this tool
```

Links can be pasted from the browser or short: `user`, `user/board`,
`user/board/section`, `pin/123`, `pin.it/abc`. `-n` sets how many, `-skip`
continues a list, `-json` prints a list as JSON.

Running `save` again only downloads what is new. Filenames end in Pinterest's
file ID, and the folder itself is the record of what you have.

Claude gets three tools: `pinterest_search`, `pinterest_browse` (both can return
preview images) and `pinterest_save`.

## Install

```
go build -trimpath -ldflags="-s -w" -o %USERPROFILE%\.local\bin\pin.exe .
claude mcp add -s user pinterest -- %USERPROFILE%\.local\bin\pin.exe mcp
```

Windows cannot replace a running program: close Claude Code sessions before
rebuilding. Streaming-only videos need `ffmpeg` on your PATH.

## When it breaks

Pinterest has no public contract for these endpoints, so one day something will.

1. Run `pin doctor`. It names the broken part.
2. Fix `internal/pinterest/endpoints.go`. Every endpoint name, header, page size
   and field name is there. gallery-dl's `extractor/pinterest.py` is a good place
   to see what changed.
3. `go test ./...`, then rebuild.

## Limits

- Public pins only. Secret boards need a login, which this does not support.
- Pinterest returns slightly fewer pins than a board claims (183 to 189 of 196 in
  tests), and not always the same ones.
- Multi-image pins save their cover image only.
- It does not save a whole profile at once. Browse it and save the boards you want.
