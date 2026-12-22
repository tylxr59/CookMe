# AGENTS.md

## Stack

Grubmoire (formerly CookMe) is a single Go binary (no CGO, pure-Go `modernc.org/sqlite`) with vanilla ES modules embedded in the binary and no frontend build step. See [docs/architecture.md](docs/architecture.md) and [docs/recipes.md](docs/recipes.md) for deeper context.

## Commands

```sh
go run ./cmd/cookme                 # dev server on :8080, data in ./data
go test -race ./...                 # server tests
node --test tests/web.test.js       # browser helper tests
docker build -t cookme .            # container image
```

To verify the Markdown parser round-trips real recipe files without unwanted diffs:

```sh
COOKME_TEST_RECIPES=./data/recipes go test -run RealRecipes ./internal/recipes
```

## Conventions and pitfalls

- **Grubmoire is the product name; `cookme` stays in identifiers.** The GitHub repository is `Grubmoire`, but the image, binary, module path, `COOKME_*` variables, `cookme.db`, session cookie, and `cookme:` localStorage keys must not change, or upgrades break.
- **Recipes never live in SQLite.** `cookme.db` holds only settings, accounts, and sessions; `recipes/*.md` on disk is always the source of truth.
- **Lossless Markdown round-tripping.** Unknown frontmatter keys and extra Markdown sections must survive edits and saves untouched. Writes are atomic (temp file + rename) and guarded by a file-hash version check (`409` on conflict).
- **Keep the frontend build-free.** Stick to plain JS modules; do not introduce a bundler or npm build pipeline.
- **Container user switching.** The binary starts as root only to inspect the data directory owner (or `PUID`/`PGID`) and drops privileges before opening files. Keep this working for both named volumes (UID 65532) and Unraid (`99:100`).
- **Idempotent getme export.** Ingredients are pushed via `POST /api/list/operations` with operation IDs so retries never duplicate items.
- **Security invariants.** Keep `cookme.db` getme tokens server-side (never sent to the browser) and preserve legacy PHP `?recipe=<name>` URL compatibility.

## Releases

Push a `v<version>` tag. `.github/workflows/release.yml` runs tests, publishes multi-arch images (`amd64`, `arm64`, `arm/v7`) to `ghcr.io/tylxr59/cookme` (`latest`, major, minor, exact), and attaches standalone binaries to a GitHub Release with generated notes.
