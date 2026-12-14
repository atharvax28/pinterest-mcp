<p align="center">
  <img src="docs/banner.svg" alt="pin: find it, see it, keep it. The letter i is a push pin beside a wall of abstract posters." width="100%">
</p>

<p align="center">
  Search, browse and save public Pinterest pins from your terminal,<br>
  or let your AI agent do it over MCP.
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#command-line">Command line</a> ·
  <a href="#mcp-server">MCP server</a> ·
  <a href="#folders">Folders</a> ·
  <a href="#before-you-use-it">Before you use it</a>
</p>

---

`pin` is one small Go program that works as a command line tool and as an MCP
server. It needs no login and no API key.

> [!IMPORTANT]
> This is an unofficial personal project, not affiliated with or endorsed by
> Pinterest. Pinterest's terms do not allow automated access without its
> permission. Read [Before you use it](#before-you-use-it) first.

## Install

You need [Go](https://go.dev/dl/) 1.26.1 or newer. Streaming-only videos also need
[ffmpeg](https://ffmpeg.org/) on your PATH.

```sh
git clone https://github.com/atharvax28/pinterest-mcp
cd pinterest-mcp
go build -o pin .        # on Windows: go build -o pin.exe .
```

Move the program to a folder on your PATH, then run `pin doctor` to check that
Pinterest still works with it.

## Command line

```
pin search brutalist portfolio website      find pins by topic
pin search red car -n 5 -save -d refs       save the results of a search
pin browse user/board                       list a profile, board, section or pin
pin save <link>... -d refs                  download images and videos
pin doctor                                  check that everything still works
```

Paste links from the browser or type them short: `user`, `user/board`,
`user/board/section`, `pin/123`, `pin.it/abc`.

| Option | What it does |
|---|---|
| `-n 10` | How many pins to list (25 if not set) or save |
| `-skip 25` | Continue a list from there |
| `-save` | Save the results of a search instead of listing them |
| `-d refs` | Where to save |
| `-in posters/blue` | Choose the folder inside it |
| `-json` | Print a list as JSON |

## MCP server

For Claude Code, with the full path to the program:

```sh
claude mcp add -s user pinterest -- /full/path/to/pin mcp
```

Any other MCP client works too: have it run `pin mcp`.

| Tool | What your agent can do with it |
|---|---|
| `pinterest_search` | Find pins by topic and look at previews |
| `pinterest_browse` | Open a profile, board, section or pin |
| `pinterest_save` | Save chosen pins, boards or searches into folders |

Then ask in plain words:

> Find ten brutalist portfolio sites, show me the three with the boldest type,
> and save those to my refs folder under `web/brutalist`.

## Folders

Saves sort themselves. Every file is kept once, wherever it is in the tree.

```
refs
├── brutalist-portfolio-website     from a search
├── user-board                      from a board
│   └── section                     with its sections inside
├── posters
│   └── blue                        from -in posters/blue
└── unsorted                        from single links
```

- **Carousels** save every slide, numbered in order. `-n` counts pins, not files.
- **Running it again** downloads only what is new. Filenames end in Pinterest's
  file ID, so the folder itself is the record. There is no database.
- **Sorting by what a picture shows** is your agent's job: it looks at the
  previews and picks the folder.

## Before you use it

- **Pinterest's rules.** Its [terms](https://policy.pinterest.com/en/terms-of-service)
  do not allow automated access without permission, and its
  [robots.txt](https://www.pinterest.com/robots.txt) disallows bots it has not
  listed. You are responsible for how you use this, and Pinterest may block you.
  To ask for access, use its [bot form](https://help.pinterest.com/bot-submission-form).
- **Other people's work.** Pins belong to whoever made them. Use them as
  references, follow the source link for credit, and get permission before you
  publish or sell anything that contains them.
- **How it behaves.** It uses no cookies, does not get around logins, and calls
  itself `pinterest-mcp` in its requests. Streaming videos are fetched by ffmpeg,
  which uses its own name.

## Limits

- Public pins only. Secret boards are not visible.
- Pinterest returns slightly fewer pins than a board claims (183 to 189 of 196 in
  tests), and not always the same ones.
- It does not save a whole profile at once. Browse it and save the boards you want.
- Used on Windows. It builds for macOS and Linux but has not been tested there.

## When it breaks

Pinterest makes no promises about these endpoints, so one day something will.

1. Run `pin doctor`. It names the broken part.
2. Fix [`internal/pinterest/endpoints.go`](internal/pinterest/endpoints.go). Every
   endpoint name, header, page size and field name is there.
   [gallery-dl](https://github.com/mikf/gallery-dl) is a good place to see what changed.
3. Run `go test ./...` and rebuild. The tests never contact Pinterest. On Windows,
   close any agent that is running `pin` first.

The reasons behind the design are in [docs/design.md](docs/design.md).

## License

[MIT](LICENSE) for the code. It does not cover anything you download with it.
