<p align="center">
  <img src="assets/logo.png" alt="CookMe logo" width="112" height="112">
</p>

<h1 align="center">CookMe</h1>

<p align="center">
  A self-hosted cookbook that keeps every recipe as a plain Markdown file. One small container.
</p>

<p align="center">
  <a href="https://github.com/tylxr59/CookMe/actions/workflows/ci.yml"><img alt="CI status" src="https://github.com/tylxr59/CookMe/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/tylxr59/CookMe/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/tylxr59/CookMe?display_name=tag&sort=semver"></a>
  <a href="#-quick-start"><img alt="Docker image" src="https://img.shields.io/badge/docker-ghcr.io%2Ftylxr59%2Fcookme-2496ed?logo=docker&logoColor=white"></a>
  <a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/badge/license-MIT-97ca00"></a>
</p>

<p align="center">
  <a href="#-features">Features</a> ·
  <a href="#-quick-start">Quick start</a> ·
  <a href="#-your-recipes">Your recipes</a> ·
  <a href="#-who-can-see-and-edit">Access</a> ·
  <a href="#-getme">getme</a> ·
  <a href="docs/recipes.md">Recipe format</a>
</p>

---

CookMe is a recipe box for your household. Recipes live in a folder of
Markdown files you can read, edit, back up, or put in git, and CookMe gives
them a fast, good-looking home on every screen in the kitchen.

## 🎯 Features

| Feature                     | What it does                                                                                              |
| --------------------------- | --------------------------------------------------------------------------------------------------------- |
| 📝 **Markdown recipes**     | One `.md` file per recipe. Edit in the browser or by hand; CookMe picks up changes without a restart.      |
| 🌐 **Import from websites** | Paste a link and CookMe fills in the recipe and downloads its photo. Works with most recipe sites.        |
| 🍳 **Made for cooking**     | Check off ingredients and steps as you go, keep the screen awake, and print a clean copy.                 |
| 🔎 **Find something fast**  | Search titles, ingredients, and tags. Filter by tag, sort by time or rating, or shuffle.                  |
| 🎰 **Can't decide?**        | The lucky spinner picks for you. Higher-rated recipes glow rarer.                                         |
| 🛒 **getme integration**    | Send a recipe's ingredients to your [getme](https://github.com/tylxr59/getme) shopping list in two taps.  |
| 👥 **Your choice of access** | Let anyone browse while cooks sign in to edit, keep everything private, or skip accounts entirely.       |
| 🎨 **Themes**               | Six palettes, each in light and dark. Pick one in Settings; light or dark follows each device.            |
| 🧙 **Setup wizard**         | Name your cookbook and create accounts in the browser. No config files or environment variables.          |

## 🚀 Quick start

```bash
docker run -d --name cookme --restart unless-stopped \
  -p 8080:8080 -v cookme-data:/data \
  ghcr.io/tylxr59/cookme:latest
```

Open `http://your-server:8080` and the setup wizard walks you through the rest:

1. **Name your cookbook.**
2. **Choose who can see it:** anyone, with sign-in to edit; only people with an
   account; or anyone with no accounts at all.
3. **Optionally connect getme**, for the shopping-list button.

Or with Docker Compose, using the [`compose.yaml`](compose.yaml) in this repo:

```yaml
services:
  cookme:
    image: ghcr.io/tylxr59/cookme:latest
    container_name: cookme
    restart: unless-stopped
    ports:
      - "8080:8080"
    volumes:
      - cookme-data:/data

volumes:
  cookme-data:
```

Images are published for `amd64`, `arm64`, and `arm/v7`. The `latest` tag
follows every release. To stay on a version, use a tag like `1`, `1.0`, or
`1.0.1` instead.

### Configuration

None is required. A few optional environment variables exist:

| Variable          | Default             | Purpose                                            |
| ----------------- | ------------------- | -------------------------------------------------- |
| `COOKME_ADDR`     | `:8080`             | Address and port to listen on                      |
| `COOKME_DATA_DIR` | `/data`             | Where recipes, photos, and settings live (`./data` outside Docker) |
| `PUID` / `PGID`   | data folder's owner | User and group to run as                           |

CookMe runs as whoever owns its data folder, so bind mounts work without
`chown`. With a named volume, as above, that's an unprivileged user
(UID 65532). The container starts as root only to check the folder, then
switches users before opening anything. Set `PUID` and `PGID` to pick the user
yourself. Passing `--user` also works.

### Unraid

**From the template.** Download it to Unraid's user templates folder from the
Unraid terminal (**>_** in the top bar):

```bash
wget -O /boot/config/plugins/dockerMan/templates-user/my-cookme.xml \
  https://raw.githubusercontent.com/tylxr59/CookMe/main/unraid/cookme.xml
```

Then go to **Docker → Add Container**, choose **cookme** under **Template**,
and click **Apply**.

Your recipes live in `/mnt/user/appdata/cookme/recipes`, so Unraid's appdata
backup covers them. CookMe runs as `nobody:users` (99:100), the owner of its
appdata folder, like your other containers.

### Without Docker

Each [release](https://github.com/tylxr59/CookMe/releases/latest) includes
single-file binaries for Linux (amd64, arm64, arm), macOS, and Windows:

```bash
./cookme   # serves on :8080 and stores data in ./data
```

## 📂 Your recipes

Everything lives in the data folder (`/data` in the container):

```text
data/
├── recipes/          one Markdown file per recipe, like marry-me-chicken.md
├── images/           recipe photos, referenced from each recipe's frontmatter
└── cookme.db         accounts, sessions, and settings (not your recipes)
```

A recipe looks like this. See [the recipe format](docs/recipes.md) for every
field.

```markdown
---
title: "Marry Me Chicken"
source_url: "https://www.allrecipes.com/recipe/275590/marry-me-chicken/"
image: "images/marry-me-chicken.jpg"
tags: ["dinner", "chicken"]
servings: 6
working_time: 15
waiting_time: 20
rating: 4
---

# Marry Me Chicken

Chicken and bacon in a creamy sun-dried tomato sauce.

## Ingredients

- 1.5 pound chicken breasts

## Directions

1. Preheat the oven to 350°F.
```

**Bringing recipes along.** Copy your `recipes` and `images` folders into the
data folder, before or after setup. With a named volume:

```bash
docker cp recipes cookme:/data/
docker cp images cookme:/data/
```

CookMe sees new and changed files right away. If you used the original PHP
version of this cookbook, its files work as they are, and old
`?recipe=<name>` links still open the right recipe.

## 👥 Who can see and edit

You pick one of three modes in the setup wizard and can change it later in
**Settings**:

| Mode                            | Browsing recipes    | Adding and editing |
| ------------------------------- | ------------------- | ------------------ |
| **Anyone can browse**           | Anyone with the link | People signed in   |
| **Only people with an account** | People signed in    | People signed in   |
| **Anyone, no accounts**         | Anyone with the link | Anyone with the link |

With accounts on, the account created in the setup wizard is an admin.
Admins add people in **Settings → People**, which gives each new person a
temporary password to change after signing in. Everyone with an account can
add and edit recipes; admins also manage people and the cookbook's settings.

### Forgot your password?

Ask an admin to reset it in Settings. If you're the only admin, reset it from
the server:

```bash
docker exec cookme cookme users                     # list accounts
docker exec cookme cookme reset-password <username> # prints a temporary password
```

## 🛒 getme

[getme](https://github.com/tylxr59/getme) is a self-hosted shared shopping
list. Connect it in the setup wizard or **Settings → getme**:

1. Enter getme's address, like `https://list.example.com`. If getme runs on
   the same Docker host, put both containers on one Docker network and use
   getme's container name instead, like `http://getme:8080`.
2. If your getme list has sign-in on, create a token in getme under
   **Settings → API tokens** and paste it in. Name the token "CookMe" and
   items show up in getme as added by "alice via CookMe".

Each recipe then has an **Add to getme** button. It lists the ingredients so
you can uncheck what you have and tidy up names before sending. Ingredients
you've already checked off on the recipe start unchecked. The button appears
for people who can edit recipes, and needs getme 3 or later.

## 🔐 Security

- Passwords are hashed with bcrypt. Session cookies are random 256-bit
  secrets, and only their hashes are stored.
- Repeated failed sign-ins from one address are locked out for increasing
  periods.
- Requests from other websites can't change your cookbook through a visitor's
  browser.
- The getme token is stored in `cookme.db` and never sent to the browser. It's
  only ever sent to the getme address it was saved with.
- Serve CookMe over HTTPS if it's reachable from the internet. Put it behind a
  reverse proxy such as Caddy, Traefik, or nginx. CookMe marks its cookie
  `Secure` when the proxy sends `X-Forwarded-Proto: https`. Subpaths like
  `https://example.com/recipes/` work if the proxy strips the prefix.
- The setup wizard is open to whoever reaches CookMe first, so finish it
  before exposing CookMe to the internet. "Anyone, no accounts" is best kept
  to your home network or VPN.

## 🩺 Troubleshooting

| Symptom                                         | Fix                                                                                                                         |
| ----------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| `can't write to /data/...` in the logs          | CookMe's user can't write to that folder. Set `PUID`/`PGID` to the folder's owner, or `chown` it to the user in the message. |
| A recipe file doesn't show up                   | It must end in `.md` and sit directly in `recipes/`. Check the logs for `skipping recipes/...` if its frontmatter is invalid. |
| "refused to share the page" when importing      | That site blocks apps. Add the recipe by hand, or copy its text into the editor.                                             |
| "couldn't find getme... in DNS"                  | The name only exists on your home network's DNS. Use getme's container name (`http://getme:8080`) on a shared Docker network, or start CookMe with `--dns <your DNS server>`. |
| "getme didn't accept the API token"             | The token was revoked or its owner removed. Create a new one in getme and save it in Settings.                               |
| Signed out after every restart                  | Sessions are stored in `cookme.db`, so check that `/data` is a persistent volume.                                            |
| Locked out of the only admin account            | `docker exec cookme cookme reset-password <username>`                                                                       |

## 👋 Development

CookMe is a Go module with no CGO. The browser code is plain JavaScript
modules with no build step. See the [architecture notes](docs/architecture.md).

```bash
go run ./cmd/cookme                 # http://localhost:8080, data in ./data
go test -race ./...                 # server tests
node --test tests/web.test.js       # browser helper tests
docker build -t cookme .            # container image
```

To check the Markdown reader against a folder of real recipes (every file
should read and write back unchanged):

```bash
COOKME_TEST_RECIPES=./data/recipes go test -run RealRecipes ./internal/recipes
```

Bug reports and contributions are welcome through
[GitHub Issues](https://github.com/tylxr59/CookMe/issues).

## 📦 Releases

Push a `v<version>` tag. The [release workflow](.github/workflows/release.yml)
runs the tests, then:

- Publishes multi-arch images to `ghcr.io/tylxr59/cookme` with tags for the
  version, the minor version, and the major version.
- Attaches standalone binaries to a GitHub release with generated notes.

## 📃 License

CookMe is available under the [MIT License](LICENSE).
