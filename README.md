<p align="center">
  <img src="assets/logo.png" alt="Grubmoire logo" width="96" height="96">
</p>

<h1 align="center">Grubmoire</h1>

<p align="center">
  A self-hosted recipe box backed by plain Markdown files, with web importing and a kitchen-friendly cooking mode.
</p>

<p align="center">
  <a href="https://github.com/tylxr59/Grubmoire/releases/latest">Latest release</a> ·
  <a href="https://github.com/tylxr59/Grubmoire/pkgs/container/cookme">Docker image</a> ·
  <a href="docs/recipes.md">Recipe format</a> ·
  <a href="LICENSE">MIT License</a>
</p>

---

Grubmoire is a household cookbook that stores every recipe as a normal `.md` file in a folder you own. You can edit recipes in the browser or directly on disk, back them up anywhere, or throw them in git, while getting a fast UI built for phones and tablets in the kitchen.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/desktop-dark.webp">
  <img src="docs/screenshots/desktop-light.webp" alt="Grubmoire on a desktop, showing recipes as a grid of photo cards" width="100%">
</picture>

## Highlights

- **Plain Markdown on disk.** One `.md` file per recipe; edits on disk show up right away without a restart. See [the recipe format](docs/recipes.md).
- **Web import.** Paste a recipe URL to pull the ingredients, steps, and photo automatically.
- **Recipe browser.** Every recipe in a grid of photos on any screen, with search, tags, and sorting. On tablets and desktops the list stays beside an open recipe, or hide it to give the recipe the full width. Use the heart to save favorites in your browser and find them under the tag filter.
- **Appearance.** Use the sun, moon, or ghost to choose Light, Dark, or Hollow. The browser follows the device until you pick a mode. Settings lets you restore that behavior.
- **Cooking mode.** Choose Start cooking for one step at a time. You can also check off ingredients and steps, keep the screen awake, or print a clean copy.
- **Search and lucky spinner.** Filter by tag, search titles and ingredients, or spin for a random dinner pick.
- **getme integration.** Send recipe ingredients straight to a [getme](https://github.com/tylxr59/getme) shopping list.
- **Flexible access.** Leave it open, allow public browsing with sign-in to edit, or require accounts for everything.

## Screenshots

An open recipe, with the list beside it:

<img src="docs/screenshots/desktop-recipe.webp" alt="A chicken taco recipe open beside the recipe list" width="100%">

The Hollow theme:

<img src="docs/screenshots/desktop-hollow.webp" alt="The same recipe in the purple and black Hollow theme, with a moonlit village across the header" width="100%">

On a phone:

<p align="center">
  <img src="docs/screenshots/mobile-browse.webp" alt="The recipe grid on a phone, two cards across" width="24%">
  <img src="docs/screenshots/mobile-recipe.webp" alt="A recipe filling the page on a phone" width="24%">
  <img src="docs/screenshots/mobile-cooking.webp" alt="Cooking mode showing step 2 of 5" width="24%">
  <img src="docs/screenshots/mobile-hollow.webp" alt="A ramen recipe on a phone in the Hollow theme" width="24%">
</p>

## Quick start

Already running CookMe? See [Upgrading from CookMe](#upgrading-from-cookme).

Open `http://your-server:8080` after starting to run the setup wizard (no config files or environment variables required). Standalone binaries for Linux, macOS, and Windows are also attached to every [release](https://github.com/tylxr59/Grubmoire/releases/latest).

### Docker

```sh
docker run -d --name cookme --restart unless-stopped \
  -p 8080:8080 -v cookme-data:/data \
  ghcr.io/tylxr59/cookme:latest
```

### Docker Compose

Uses the [`compose.yaml`](compose.yaml) in this repo:

```sh
curl -O https://raw.githubusercontent.com/tylxr59/Grubmoire/main/compose.yaml
docker compose up -d
```

### Unraid

Download the template from the Unraid terminal:

```sh
wget -O /boot/config/plugins/dockerMan/templates-user/my-cookme.xml \
  https://raw.githubusercontent.com/tylxr59/Grubmoire/main/unraid/cookme.xml
```

Then go to **Docker → Add Container**, choose **cookme** from the **Template** dropdown, and click **Apply**.

## Upgrading from CookMe

CookMe was renamed Grubmoire in 1.2.0. Existing installs upgrade in place with no data migration: pull the new image and recreate the container with the same settings and data volume.

Do not rename existing `cookme` identifiers. The image (`ghcr.io/tylxr59/cookme`), `cookme` binary and command, `COOKME_ADDR` and `COOKME_DATA_DIR`, `cookme.db`, `/data` layout, container and volume names, and recipe links (`?recipe=...`) did not change; pointing at a renamed or new volume starts an empty cookbook.

- **Docker Compose:** Run `docker compose pull && docker compose up -d`.
- **Docker:** Run `docker pull ghcr.io/tylxr59/cookme:latest` and `docker rm -f cookme`, then run your original `docker run` command again with the same `-v` data volume or folder. If you used the [Quick start](#docker) command, your data is in the `cookme-data` volume, which removing the container does not delete.
- **Unraid:** Use the normal container update. The existing template keeps working and its appdata path stays `/mnt/user/appdata/cookme`.
- **Standalone binary:** Replace the binary with the new one from the [releases page](https://github.com/tylxr59/Grubmoire/releases/latest) (still named `cookme-<version>-<os>-<arch>`).

What you may notice:

- **Cookbook name:** Saved names are kept, so a cookbook named "CookMe" stays CookMe until an admin changes it in **Settings → Cookbook**.
- **Color palette:** The default palette changed from Ember to Grove (green). Cookbooks that never saved a palette switch to Grove; Ember is still available in **Settings → Cookbook**.
- **GitHub links and clones:** Old GitHub links redirect. If you have a git clone, update its remote with `git remote set-url origin https://github.com/tylxr59/Grubmoire.git`.

## Your recipes and getme

Everything lives under `/data` (`recipes/`, `images/`, and `cookme.db` for accounts and settings, plus `thumbs/`, smaller copies of photos for the recipe list that are safe to delete). Drop existing `recipes/` and `images/` folders in at any time and Grubmoire picks them up automatically.

To enable the **Add to getme** button on recipes, connect your [getme 3](https://github.com/tylxr59/getme) server in the setup wizard or under **Settings → getme** (using an API token if getme has sign-in enabled).

## Configuration

All environment variables are optional:

| Variable | Default | Purpose |
| --- | --- | --- |
| `COOKME_ADDR` | `:8080` | Listen address and port |
| `COOKME_DATA_DIR` | `/data` | Data directory (`./data` outside Docker) |
| `PUID` / `PGID` | data dir owner | User and group to run as |

If exposing Grubmoire to the internet, put it behind an HTTPS reverse proxy (Caddy, Traefik, nginx) that sends `X-Forwarded-Proto: https`, and finish the setup wizard first.

## Troubleshooting

- **Locked out of the only admin account:** Run `docker exec cookme cookme reset-password <username>` (or `cookme users` to list accounts).
- **`can't write to /data/...`:** Set `PUID`/`PGID` to match your data folder's owner, or `chown` the folder.
- **A recipe file doesn't appear:** Make sure it ends in `.md`, sits directly inside `recipes/`, and check the logs for frontmatter parse warnings.
- **Grubmoire can't reach getme by hostname:** Put both containers on the same Docker network and use getme's container name (e.g. `http://getme:8080`).

## License

MIT. See [LICENSE](LICENSE).
