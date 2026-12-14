# Design (approved 2026-12-14)

**Goal:** give Claude and the command line Pinterest references and board
downloads, with as little maintenance as possible for 3-4 years.

**Shape:** paste anything, list it, save it. Chosen over one command per
endpoint: without a login, lists return scrambled `e1_...` IDs that the pin
lookup rejects, so that shape needs a stored ID-to-link table. This one keeps
no state.

| What | Only owner |
|---|---|
| Everything Pinterest can change | `internal/pinterest/endpoints.go` |
| What a link means | `internal/pinterest/ref.go` |
| What is already downloaded | the folder, through file IDs in names |
| CLI and MCP | thin wrappers: `main.go`, `mcp.go`, `render.go` |

**Rules**
- JSON endpoints only, never web pages. Reading pages is what broke
  limkokhole/pinterest-downloader, the project this replaces.
- A format change is an error, never "nothing found". One odd card may cost
  itself, never the whole list.
- Network access only to pinterest.com, pin.it and pinimg.com, with no cookies.
- Downloads go to a `.part` file first.

**Go, not Rust.** Go's MCP library promises no breaking API changes; Rust's had
three major versions in 2026. Speed does not change this: in a profiled 9.2 s
board download, reading Pinterest's JSON took 0.04 s, and 87% of CPU time was
Windows network and disk calls. What helped was 16 parallel downloads and
downloading while the board is still being listed.
