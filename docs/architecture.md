# Grubmoire architecture

Grubmoire is one Go binary. The web assets are compiled in, so it needs nothing
but a data directory.

## Server

- `cmd/cookme`: entry point and command-line tools (`serve`, `users`,
  `reset-password`, `healthcheck`, `version`). Reads `COOKME_ADDR` and
  `COOKME_DATA_DIR`. Everything else is configured in the browser. Started as
  root, it switches to the data directory's owner (or `PUID`/`PGID`) first.
- `internal/recipes`: the Markdown files.
  - `recipe.go`: parsing and writing the format in [recipes.md](recipes.md).
    Unknown frontmatter keys and sections survive a save.
  - `store.go`: the `recipes` and `images` folders. Reads are cached by file
    modification time and size, so hand edits show up at once: every list
    still checks every file, but the sorted list and its JSON are only
    rebuilt when one changed, and the list gets a new ETag. Writes are atomic
    (temp file and rename). Each recipe has a `version`, a hash of its file,
    so a save over someone else's change is refused with `409 conflict`.
- `internal/store`: SQLite through the pure-Go `modernc.org/sqlite` driver for
  settings, accounts, and sessions. Recipes are never stored here. Settings
  and whether any account exists are kept in memory and dropped on each
  write; sessions are looked up every request, so signing out is immediate.
- `internal/thumbs`: smaller copies of photos for gallery cards, 400, 600,
  or 800 pixels wide, made in pure Go the first time they're asked for (and
  in the background at startup) and kept in `thumbs/`, named after the
  photo's modification time and size. The folder is only a cache.
- `internal/importer`: reads schema.org `Recipe` JSON-LD from a web page and
  downloads its photo.
- `internal/getme`: a client for getme 3's API. It sends ingredients through
  `POST /api/list/operations` with operation IDs, so a retried batch never
  adds an item twice.
- `internal/server`: HTTP handlers.
  - `auth.go`: who's asking, what they may do, cross-site checks, sign-in,
    and the lockout after repeated failed sign-ins.
  - `api.go`: the JSON API the browser uses.
  - `pages.go`: the cookbook page, the setup wizard, and settings.
- `web/`: templates and static assets, embedded with `go:embed`.

### Access

| Mode | `users` | `private` setting | Browse | Edit |
| --- | --- | --- | --- | --- |
| Open | none | - | anyone | anyone |
| Public | at least one | unset | anyone | signed in |
| Private | at least one | `1` | signed in | signed in |

Settings for the whole cookbook (name, theme, access, getme) need an
admin, or anyone on an open cookbook. Unsafe requests must come from
Grubmoire's own pages, checked with `Sec-Fetch-Site`, then `Origin`, then
`Referer`.

### JSON API

The browser's API, all under `/api`. Errors are
`{"error": {"code", "message"}}`, the same shape as getme.

| Method | Path | Does |
| --- | --- | --- |
| `GET` | `/api/recipes` | Every recipe, with an `etag`; `304` for `If-None-Match` |
| `POST` | `/api/recipes` | Add a recipe; `image_url` downloads a photo |
| `GET` | `/api/recipes/{slug}` | One recipe |
| `PUT` | `/api/recipes/{slug}` | Replace a recipe; send its `version` |
| `DELETE` | `/api/recipes/{slug}?version=` | Delete a recipe and its unused photo |
| `PUT` | `/api/recipes/{slug}/image` | Upload a photo (the request body) |
| `DELETE` | `/api/recipes/{slug}/image` | Remove the photo |
| `POST` | `/api/import` | `{"url"}` → a draft recipe and `image_url` |
| `POST` | `/api/getme` | `{"items": [...]}` → adds them to getme |
| `GET` | `/healthz` | `{"status":"ok","version":"..."}`; no auth |

Text responses are gzipped for browsers that accept it. Static files are
compressed once at startup and have ETags, since `app.js` imports its modules
without a `?v=`. The cookbook page is cached, plain and gzipped, until the
recipe list changes.

Photos are served from `/images/{file}`; `?w=400`, `600`, or `800` gives a
card-sized copy, or the photo itself when it's small enough already. Cards
offer them with `srcset`, so a tablet doesn't download and decode a
1500-pixel photo for a 300-pixel card. Recipe pages show the original. A
recipe's Markdown is served from `/recipes/{slug}.md`. Both have the same
access as browsing.

## Browser

The cookbook is one page whose view follows the query string: the recipe browser at
`./`, a recipe at `?recipe=slug`, the editor at `?edit=slug` or `?new`. That
keeps links from the original PHP version working and keeps every URL
relative, so a reverse-proxy subpath works. Recipes are embedded in the page
as a JSON data block, so it renders without waiting on the API under a strict
`script-src 'self'` CSP. When the tab comes back into view it re-checks the
list with the ETag from that block, so an unchanged list costs a `304`.

- `web/static/theme.js`: applies the cookbook's palette (from Settings) and
  the browser’s Light, Dark, or Hollow preference before the page paints.
  Light and Dark follow the device by default. Hollow overrides the palette. Loaded in
  `<head>` on every page.
- `web/static/app.js`: routing, the recipe browser, reader, cooking steps, the
  editor, and the getme dialog. Above 660px an open recipe has the recipe list
  beside it, which can be hidden (remembered per browser); on phones it fills
  the page. The search, tag, and sort in the
  query string (`?q=`, `?tag=`, `?sort=`, `?dir=`) are shared by the browser
  and the list, and the way back to the browser keeps them and your place.
- `web/static/lucky.js`: the lucky spinner.
- `web/static/util.js`: escaping, the small Markdown renderer, API calls, and
  the editor's text format. Tested in `tests/web.test.js`.
- `web/static/pages.js`: the setup wizard steps and settings confirmations.

Per-browser state, including favorites, checked-off ingredients and steps, and
where you'd scrolled to in a recipe, is kept in `localStorage`.
