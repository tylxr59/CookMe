// The cookbook: gallery, recipe pages, and the editor, on one page. The view
// follows the query string (?recipe=slug, ?edit=slug, ?new), so links from
// earlier versions of the cookbook keep working and CookMe runs fine under a
// reverse-proxy subpath.
import { closeLucky, openLucky } from "./lucky.js";
import {
  api, cardSizes, confirmDialog, escapeHtml, formatTime, groupsToText, icon, imageMarkup, imageSrc, inline, prose,
  recipeUrl, storageGet, storageSet, textToGroups, toast
} from "./util.js";

const boot = JSON.parse(document.getElementById("boot").textContent);
const app = document.getElementById("app");
const siteName = boot.site.name;
const compareTitles = new Intl.Collator(undefined, { sensitivity: "base" }).compare;
const searchText = new WeakMap();
const state = {
  recipes: boot.recipes || [],
  listETag: boot.listETag || "",
  query: "",
  tag: "all",
  sortKey: "name",
  sortDir: "asc",
  isShuffled: false,
  editorDirty: false,
  lastRefresh: Date.now()
};
let teardown = [];

history.scrollRestoration = "manual";

// ---------- Routing ----------

function params() {
  return new URLSearchParams(window.location.search);
}

function boardUrl(options = {}) {
  const search = new URLSearchParams();
  if (options.query) search.set("q", options.query);
  if (options.tag && options.tag !== "all") search.set("tag", options.tag);
  if (["time", "rating"].includes(options.sortKey)) search.set("sort", options.sortKey);
  if (options.sortDir && options.sortDir !== "asc") search.set("dir", options.sortDir);
  const query = search.toString();
  return query ? `?${query}` : "./";
}

async function navigate(href, { replace = false } = {}) {
  if (state.editorDirty) {
    const leave = await confirmDialog({
      title: "Discard your changes?",
      message: "You have unsaved changes to this recipe.",
      confirm: "Discard",
      danger: true
    });
    if (!leave) return;
    state.editorDirty = false;
  }
  const target = new URL(href, window.location.href);
  history.replaceState({ ...(history.state || {}), scroll: window.scrollY }, "");
  if (replace) history.replaceState({ scroll: 0 }, "", target);
  else history.pushState({ scroll: 0 }, "", target);
  render();
  window.scrollTo(0, 0);
}

document.addEventListener("click", (event) => {
  const link = event.target.closest("a[href]");
  if (!link || event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
  if (link.target || link.hasAttribute("download") || link.dataset.external !== undefined) return;
  const url = new URL(link.href, window.location.href);
  if (url.origin !== window.location.origin || url.pathname !== window.location.pathname) return;
  if (link.getAttribute("href") === "#") {
    event.preventDefault();
    return;
  }
  event.preventDefault();
  navigate(url.href);
});

window.addEventListener("popstate", (event) => {
  if (state.editorDirty && !window.confirm("Discard your changes to this recipe?")) {
    history.go(1);
    return;
  }
  state.editorDirty = false;
  render();
  const scroll = event.state?.scroll || 0;
  window.requestAnimationFrame(() => window.scrollTo(0, scroll));
});

window.addEventListener("beforeunload", (event) => {
  if (state.editorDirty) {
    event.preventDefault();
    event.returnValue = "";
  }
});

function render() {
  closeLucky();
  closePopovers();
  teardown.forEach((fn) => fn());
  teardown = [];
  document.body.classList.remove("has-editor-bar");
  const query = params();

  // Old links used ?recipe=<slug>, which still works as is.
  if (query.has("new")) {
    if (!boot.canEdit) return renderSignInNeeded();
    renderEditor(null);
  } else if (query.has("edit")) {
    if (!boot.canEdit) return renderSignInNeeded();
    const recipe = findRecipe(query.get("edit"));
    if (recipe) renderEditor(recipe);
    else renderRecipe(null);
  } else if (query.has("recipe")) {
    renderRecipe(findRecipe(query.get("recipe")));
  } else {
    state.query = query.get("q") || "";
    state.tag = query.get("tag") || "all";
    state.sortKey = ["name", "time", "rating"].includes(query.get("sort")) ? query.get("sort") : "name";
    state.sortDir = query.get("dir") === "desc" ? "desc" : "asc";
    state.isShuffled = false;
    document.title = siteName;
    renderBoard();
    rememberBoard();
  }
}

// The gallery link on other views returns to the last filters people used.
function rememberBoard() {
  storageSet("cookme:board", window.location.search || "./");
}

function findRecipe(slug) {
  return state.recipes.find((recipe) => recipe.slug === slug);
}

function renderSignInNeeded() {
  document.title = siteName;
  app.innerHTML = `
    <main class="recipe-shell">
      <a class="back-link" href="./">${icon("back")} ${escapeHtml(siteName)}</a>
      <section class="empty-state"><h2>Sign in to add or change recipes</h2>
        <div class="btn-row"><a class="btn primary" href="login" data-external>${icon("login")} Sign in</a></div>
      </section>
    </main>`;
}

// ---------- Recipes in memory ----------

function upsertRecipe(recipe) {
  // A new array, so a refresh already under way can tell it's out of date,
  // and no ETag: this save's response may be older than the last refresh.
  state.listETag = "";
  const recipes = state.recipes.filter((item) => item.slug !== recipe.slug);
  recipes.push(recipe);
  state.recipes = recipes.sort((a, b) => compareTitles(a.title, b.title));
}

// refresh picks up recipes changed elsewhere: another browser, or files
// edited by hand on the server.
async function refresh() {
  try {
    const before = state.recipes;
    const data = await api("api/recipes", { etag: state.listETag });
    state.lastRefresh = Date.now();
    // Unchanged (304), or the list changed here while this was loading.
    if (!data || state.recipes !== before) return;
    state.listETag = data.etag;
    const changed = data.recipes.length !== before.length ||
      data.recipes.some((recipe, i) => recipe.slug !== before[i].slug || recipe.version !== before[i].version);
    state.recipes = data.recipes;
    // Only the gallery redraws on its own: a recipe page keeps its
    // check-offs and screen lock, and the editor keeps what's typed.
    const onBoard = !["recipe", "edit", "new"].some((key) => params().has(key));
    const busy = document.querySelector("[data-lucky-overlay], dialog[open], .popover:not([hidden])");
    if (onBoard && !busy && changed) {
      const scroll = window.scrollY;
      render();
      window.scrollTo(0, scroll);
    }
  } catch (error) {
    /* offline or signed out: keep showing what we have */
  }
}

document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible" && Date.now() - state.lastRefresh > 30000) refresh();
});

// Broken photo links fall back to the placeholder.
document.addEventListener("error", (event) => {
  const img = event.target;
  if (img instanceof HTMLImageElement && img.closest(".card-image, .detail-media, .lucky-card-image")) {
    img.outerHTML = `<span class="image-placeholder">${icon("chef")}</span>`;
  }
}, true);

// ---------- Popovers: the account and recipe menus ----------

function closePopovers(except) {
  document.querySelectorAll("[data-popover]").forEach((button) => {
    const panel = document.getElementById(button.getAttribute("aria-controls"));
    if (panel && panel !== except) {
      panel.hidden = true;
      button.setAttribute("aria-expanded", "false");
    }
  });
}

document.addEventListener("click", (event) => {
  const button = event.target.closest("[data-popover]");
  if (button) {
    const panel = document.getElementById(button.getAttribute("aria-controls"));
    const open = panel.hidden;
    closePopovers(panel);
    panel.hidden = !open;
    button.setAttribute("aria-expanded", String(open));
    if (open) panel.querySelector("button, a")?.focus();
    return;
  }
  if (!event.target.closest(".popover")) closePopovers();
});

document.addEventListener("keydown", (event) => {
  if (event.key !== "Escape") return;
  const open = document.querySelector(".popover:not([hidden])");
  if (open) {
    closePopovers();
    document.querySelector(`[aria-controls="${open.id}"]`)?.focus();
  }
});

function accountButton() {
  if (!boot.protected) {
    return `<a class="icon-btn" href="settings" data-external aria-label="Settings" title="Settings">${icon("settings")}</a>`;
  }
  if (!boot.user) {
    return `<a class="btn" href="login" data-external>${icon("login")}<span class="btn-label">Sign in</span></a>`;
  }
  return `
    <div class="popover-anchor">
      <button class="icon-btn" type="button" data-popover aria-controls="account-popover" aria-expanded="false" aria-label="Account" title="${escapeHtml(boot.user.username)}">${icon("user")}</button>
      <div class="popover" id="account-popover" hidden>
        <p class="menu-note">Signed in as <strong>${escapeHtml(boot.user.username)}</strong></p>
        <a class="menu-item" href="settings" data-external>${icon("settings")} Settings</a>
        <form method="post" action="logout">
          <button class="menu-item" type="submit">${icon("logout")} Sign out</button>
        </form>
      </div>
    </div>`;
}

// ---------- Gallery ----------

function allTags() {
  const seen = new Map();
  state.recipes.forEach((recipe) => recipe.tags.forEach((tag) => {
    if (!seen.has(tag.toLowerCase())) seen.set(tag.toLowerCase(), tag);
  }));
  return [...seen.values()].sort((a, b) => a.localeCompare(b));
}

function hasTag(recipe, tag) {
  return recipe.tags.some((t) => t.toLowerCase() === tag.toLowerCase());
}

function filteredRecipes() {
  const q = state.query.trim().toLowerCase();
  const words = q.split(/\s+/);
  return state.recipes.filter((recipe) => {
    if (state.tag !== "all" && !hasTag(recipe, state.tag)) return false;
    if (!q) return true;
    // Saves and refreshes replace recipe objects, invalidating their text.
    let haystack = searchText.get(recipe);
    if (haystack === undefined) {
      haystack = [
        recipe.title,
        recipe.description,
        recipe.tags.join(" "),
        recipe.ingredients.flatMap((g) => [g.heading || "", ...g.items]).join(" ")
      ].join(" ").toLowerCase();
      searchText.set(recipe, haystack);
    }
    return words.every((word) => haystack.includes(word));
  });
}

function totalTime(recipe) {
  return (Number(recipe.prep_time) || 0) + (Number(recipe.cook_time) || 0);
}

function sortValue(recipe, key) {
  if (key === "time") return totalTime(recipe) || Number.NaN;
  if (key === "rating") return recipe.rating || Number.NaN;
  return recipe.title || "";
}

function compareNumbers(a, b, direction) {
  const aValid = Number.isFinite(a);
  const bValid = Number.isFinite(b);
  if (aValid && bValid) return (a - b) * direction;
  if (aValid) return -1;
  if (bValid) return 1;
  return 0;
}

function sortedRecipes(recipes) {
  if (state.isShuffled) return recipes;
  const direction = state.sortDir === "desc" ? -1 : 1;
  return [...recipes].sort((a, b) => {
    const aValue = sortValue(a, state.sortKey);
    const bValue = sortValue(b, state.sortKey);
    const numeric = typeof aValue === "number" || typeof bValue === "number";
    const comparison = numeric
      ? compareNumbers(aValue, bValue, direction)
      : compareTitles(aValue, bValue);
    return comparison ? comparison * (numeric ? 1 : direction) : a.title.localeCompare(b.title);
  });
}

function shuffleRecipes() {
  for (let index = state.recipes.length - 1; index > 0; index -= 1) {
    const target = Math.floor(Math.random() * (index + 1));
    [state.recipes[index], state.recipes[target]] = [state.recipes[target], state.recipes[index]];
  }
}

function sortDirectionIcon() {
  return state.sortDir === "asc" ? icon("down") : icon("up");
}

function controls() {
  const searchOpen = state.query ? " is-open has-value" : "";
  const tagOpen = state.tag !== "all" ? " is-open has-value" : "";
  const sortOpen = state.sortKey !== "name" || state.sortDir !== "asc" ? " is-open has-value" : "";
  const sortLabel = state.sortDir === "asc" ? "Ascending" : "Descending";
  const tags = allTags();
  return `
    <div class="controls">
      <button class="lucky-button" type="button" aria-label="Pick a random recipe" title="Pick a random recipe" id="lucky-recipes">${icon("dice")}</button>
      <button class="shuffle-button" type="button" aria-label="Shuffle recipes" title="Shuffle recipes" id="shuffle-recipes">${icon("shuffle")}</button>
      <div class="filter-control filter-control-search${searchOpen}" data-filter-control>
        <button class="filter-toggle" type="button" aria-label="Search" title="Search (/)" aria-expanded="${state.query ? "true" : "false"}" aria-controls="recipe-search-panel" data-filter-toggle>${icon("search")}</button>
        <label class="filter-panel" id="recipe-search-panel">
          <span>Search</span>
          <input id="recipe-search" type="search" value="${escapeHtml(state.query)}" placeholder="Recipe, ingredient, tag" autocomplete="off">
        </label>
      </div>
      <div class="filter-control filter-control-tag${tagOpen}" data-filter-control>
        <button class="filter-toggle" type="button" aria-label="Filter by tag" title="Filter by tag" aria-expanded="${state.tag !== "all" ? "true" : "false"}" aria-controls="recipe-tag-panel" data-filter-toggle>${icon("tag")}</button>
        <label class="filter-panel" id="recipe-tag-panel">
          <span>Tag</span>
          <select id="recipe-tag">
            <option value="all">All tags</option>
            ${tags.map((tag) => `<option value="${escapeHtml(tag)}" ${state.tag.toLowerCase() === tag.toLowerCase() ? "selected" : ""}>${escapeHtml(tag)}</option>`).join("")}
          </select>
        </label>
      </div>
      <div class="filter-control filter-control-sort${sortOpen}" data-filter-control>
        <button class="filter-toggle" type="button" aria-label="Sort" title="Sort" aria-expanded="${sortOpen ? "true" : "false"}" aria-controls="recipe-sort-panel" data-filter-toggle>${icon("sort")}</button>
        <div class="filter-panel sort-panel" id="recipe-sort-panel">
          <span>Sort</span>
          <select id="recipe-sort" aria-label="Sort recipes by">
            <option value="name" ${state.sortKey === "name" ? "selected" : ""}>Name</option>
            <option value="time" ${state.sortKey === "time" ? "selected" : ""}>Total time</option>
            <option value="rating" ${state.sortKey === "rating" ? "selected" : ""}>Rating</option>
          </select>
          <button class="sort-direction" type="button" id="recipe-sort-direction" aria-label="Sort direction: ${sortLabel}" title="${sortLabel}">${sortDirectionIcon()}</button>
        </div>
      </div>
    </div>`;
}

function ratingBadge(recipe) {
  const rating = Number(recipe.rating);
  if (!Number.isFinite(rating) || rating <= 0) return "";
  if (rating >= 6) {
    return `<span class="rating-badge is-special" aria-label="Rare special: better than five stars">&#10022; <span aria-hidden="true">&#9733;</span></span>`;
  }
  return `<span class="rating-badge" aria-label="${rating} out of 5 stars">${rating} <span aria-hidden="true">&#9733;</span></span>`;
}

function servingCount(recipe) {
  return recipe.servings ? String(recipe.servings) : "–";
}

function metaGrid(recipe) {
  return `
    <span><strong>${escapeHtml(servingCount(recipe))}</strong><small>serves</small></span>
    <span><strong>${formatTime(recipe.prep_time)}</strong><small>prep</small></span>
    <span><strong>${formatTime(recipe.cook_time)}</strong><small>cook</small></span>`;
}

function recipeCard(recipe) {
  return `
    <a class="recipe-card" href="${recipeUrl(recipe)}">
      <span class="card-image">${imageMarkup(recipe, "lazy", cardSizes)}${ratingBadge(recipe)}</span>
      <span class="card-copy">
        <strong>${escapeHtml(recipe.title)}</strong>
        <small>${escapeHtml(recipe.description || "Open recipe")}</small>
      </span>
      <span class="card-meta">${metaGrid(recipe)}</span>
    </a>`;
}

function topbar() {
  const count = state.recipes.length;
  return `
    <header class="topbar">
      <div class="topbar-start"><span class="topbar-count">${count} recipe${count === 1 ? "" : "s"}</span></div>
      <div class="topbar-end">
        ${boot.canEdit ? `<a class="btn primary" href="?new">${icon("plus")}<span class="btn-label">New recipe</span></a>` : ""}
        ${accountButton()}
      </div>
    </header>`;
}

function emptyBoard() {
  if (state.recipes.length) {
    return `<section class="empty-state"><h2>No recipes match</h2><p>Try a different search or tag.</p>
      <div class="btn-row"><a class="btn" href="./">Show all recipes</a></div></section>`;
  }
  const add = boot.canEdit
    ? `<div class="btn-row"><a class="btn primary" href="?new">${icon("plus")} Add your first recipe</a></div>
       <p>You can import one from a recipe website, or copy Markdown files into the <code>recipes</code> folder in CookMe's data directory.</p>`
    : "<p>Nobody has added any yet.</p>";
  return `<section class="empty-state"><h2>No recipes yet</h2>${add}</section>`;
}

function renderBoardResults() {
  const recipes = sortedRecipes(filteredRecipes());
  const grid = document.getElementById("card-grid");
  if (!grid) return;
  grid.innerHTML = recipes.map(recipeCard).join("");
  document.getElementById("board-empty").innerHTML = recipes.length ? "" : emptyBoard();
}

function renderBoard() {
  app.innerHTML = `
    <main class="gallery-shell">
      ${topbar()}
      <section class="gallery-head">
        <div><h1>${escapeHtml(siteName)}</h1></div>
        ${state.recipes.length ? controls() : ""}
      </section>
      <section class="card-grid" id="card-grid" aria-label="Recipes"></section>
      <div id="board-empty"></div>
    </main>`;
  bindControls();
  renderBoardResults();
}

function bindControls() {
  const search = document.getElementById("recipe-search");
  const tag = document.getElementById("recipe-tag");
  const sort = document.getElementById("recipe-sort");
  const sortDirection = document.getElementById("recipe-sort-direction");
  const controlsEl = document.querySelector(".controls");
  if (!controlsEl) return;

  function setOpen(control, open, focus = false) {
    if (!control) return;
    control.classList.toggle("is-open", open);
    control.querySelector("[data-filter-toggle]")?.setAttribute("aria-expanded", String(open));
    const field = control.querySelector("input, select");
    if (open && focus && field) window.setTimeout(() => field.focus(), 120);
  }

  function hasValue(field) {
    if (!field) return false;
    if (field.id === "recipe-tag") return field.value !== "all";
    if (field.id === "recipe-sort") return state.sortKey !== "name" || state.sortDir !== "asc";
    return field.value.trim() !== "";
  }

  function updateUrl() {
    history.replaceState(history.state, "", boardUrl(state));
    rememberBoard();
  }

  function updateSortState() {
    sort.closest("[data-filter-control]")?.classList.toggle("has-value", state.sortKey !== "name" || state.sortDir !== "asc");
    const label = state.sortDir === "asc" ? "Ascending" : "Descending";
    sortDirection.setAttribute("aria-label", `Sort direction: ${label}`);
    sortDirection.title = label;
    sortDirection.innerHTML = sortDirectionIcon();
  }

  controlsEl.querySelectorAll("[data-filter-toggle]").forEach((button) => {
    button.addEventListener("click", () => {
      const control = button.closest("[data-filter-control]");
      const open = !control.classList.contains("is-open");
      setOpen(control, open, open);
    });
  });

  controlsEl.querySelectorAll("input, select").forEach((field) => {
    field.addEventListener("focus", () => setOpen(field.closest("[data-filter-control]"), true));
    field.addEventListener("keydown", (event) => {
      if (event.key !== "Escape") return;
      const control = field.closest("[data-filter-control]");
      setOpen(control, false);
      control.querySelector("[data-filter-toggle]")?.focus();
    });
  });

  const closeIdle = (event) => {
    if (controlsEl.contains(event.target)) return;
    controlsEl.querySelectorAll("[data-filter-control]").forEach((control) => {
      setOpen(control, hasValue(control.querySelector("input, select")));
    });
  };
  document.addEventListener("click", closeIdle);
  teardown.push(() => document.removeEventListener("click", closeIdle));

  const slashToSearch = (event) => {
    if (event.key !== "/" || event.target.closest("input, textarea, select") || document.querySelector("dialog[open], [data-lucky-overlay]")) return;
    event.preventDefault();
    setOpen(search.closest("[data-filter-control]"), true, true);
  };
  document.addEventListener("keydown", slashToSearch);
  teardown.push(() => document.removeEventListener("keydown", slashToSearch));

  search.addEventListener("input", () => {
    state.query = search.value;
    search.closest("[data-filter-control]")?.classList.toggle("has-value", Boolean(state.query.trim()));
    updateUrl();
    renderBoardResults();
  });
  tag.addEventListener("change", () => {
    state.tag = tag.value;
    tag.closest("[data-filter-control]")?.classList.toggle("has-value", state.tag !== "all");
    updateUrl();
    renderBoardResults();
  });
  sort.addEventListener("change", () => {
    state.sortKey = sort.value;
    state.isShuffled = false;
    updateSortState();
    updateUrl();
    renderBoardResults();
  });
  sortDirection.addEventListener("click", () => {
    state.isShuffled = false;
    state.sortDir = state.sortDir === "asc" ? "desc" : "asc";
    updateSortState();
    setOpen(sortDirection.closest("[data-filter-control]"), true);
    updateUrl();
    renderBoardResults();
  });
  document.getElementById("shuffle-recipes").addEventListener("click", () => {
    shuffleRecipes();
    state.sortKey = "name";
    state.sortDir = "asc";
    state.isShuffled = true;
    sort.value = "name";
    updateSortState();
    setOpen(sort.closest("[data-filter-control]"), false);
    updateUrl();
    renderBoardResults();
  });
  document.getElementById("lucky-recipes").addEventListener("click", () => {
    const pool = filteredRecipes();
    openLucky(pool.length ? pool : state.recipes);
  });
}

// ---------- Recipe page ----------

function progressKey(slug) {
  return `cookme:progress:${slug}`;
}

function scrollKey(slug) {
  return `cookme:scroll:${slug}`;
}

function groupsMarkup(groups, renderItem) {
  let index = 0;
  return groups.map((group) => {
    const heading = group.heading ? `<h4 class="group-heading">${inline(group.heading)}</h4>` : "";
    const items = group.items.map((item) => renderItem(item, index++)).join("");
    return { heading, items };
  });
}

function starsMarkup(rating) {
  if (!rating) return "";
  if (rating >= 6) {
    return `<div class="stars is-special" role="img" aria-label="Rare special: better than five stars">★★★★★ ✦</div>`;
  }
  const stars = Array.from({ length: 5 }, (_, i) => `<span class="${i < rating ? "" : "off"}">★</span>`).join("");
  return `<div class="stars" role="img" aria-label="${rating} out of 5 stars">${stars}</div>`;
}

function recipeToolbar(recipe) {
  const canWake = "wakeLock" in navigator;
  return `
    <nav class="recipe-toolbar" aria-label="Recipe actions">
      <a class="back-link" href="${escapeHtml(currentBoardReturn())}">${icon("back")} ${escapeHtml(siteName)}</a>
      <span class="spacer"></span>
      ${boot.getme ? `<button class="btn" type="button" id="send-getme">${icon("cart")}<span class="btn-label">Add to getme</span></button>` : ""}
      ${canWake ? `<button class="btn" type="button" id="wake-lock" aria-pressed="false" title="Keep the screen on while you cook">${icon("sun")}<span class="btn-label">Keep screen on</span></button>` : ""}
      ${boot.canEdit ? `<a class="btn" href="?edit=${encodeURIComponent(recipe.slug)}">${icon("edit")}<span class="btn-label">Edit</span></a>` : ""}
      <div class="popover-anchor">
        <button class="icon-btn" type="button" data-popover aria-controls="recipe-menu" aria-expanded="false" aria-label="More" title="More">${icon("more")}</button>
        <div class="popover" id="recipe-menu" hidden>
          <button class="menu-item" type="button" id="print-recipe">${icon("print")} Print</button>
          <a class="menu-item" href="recipes/${encodeURIComponent(recipe.slug)}.md" target="_blank" rel="noopener">${icon("file")} View Markdown</a>
          ${boot.canEdit ? `<hr><button class="menu-item danger" type="button" id="delete-recipe">${icon("trash")} Delete recipe</button>` : ""}
        </div>
      </div>
    </nav>`;
}

// The gallery link returns to the last filters people used.
function currentBoardReturn() {
  return storageGet("cookme:board", "./") || "./";
}

function renderRecipe(recipe) {
  if (!recipe) {
    document.title = `Recipe not found · ${siteName}`;
    app.innerHTML = `
      <main class="recipe-shell">
        <nav class="recipe-toolbar"><a class="back-link" href="./">${icon("back")} ${escapeHtml(siteName)}</a></nav>
        <section class="empty-state"><h2>Recipe not found</h2><p>It may have been renamed or deleted.</p></section>
      </main>`;
    return;
  }
  document.title = `${recipe.title} · ${siteName}`;
  const progress = storageGet(progressKey(recipe.slug), { i: [], d: [] });
  const ingredientGroups = groupsMarkup(recipe.ingredients, (item, index) => `
    <li><label><input type="checkbox" data-ingredient="${index}" ${progress.i.includes(index) ? "checked" : ""}> <span>${inline(item)}</span></label></li>`);
  const directionGroups = groupsMarkup(recipe.directions, (item, index) => `
    <li><button class="step" type="button" data-step="${index}" aria-pressed="${progress.d.includes(index)}"><span class="step-text">${prose(item)}</span></button></li>`);
  const extras = [
    recipe.notes ? `<h3>Notes</h3><div class="prose">${prose(recipe.notes)}</div>` : "",
    ...(recipe.sections || []).map((section) => `<h3>${inline(section.heading)}</h3><div class="prose">${prose(section.body)}</div>`)
  ].join("");
  const source = recipe.source_url
    ? `<a class="source-link" href="${escapeHtml(recipe.source_url)}" target="_blank" rel="noreferrer">Original source</a>`
    : "";
  const tags = recipe.tags.length
    ? `<div class="chips">${recipe.tags.map((tag) => `<a class="chip" href="${boardUrl({ tag })}">${escapeHtml(tag)}</a>`).join("")}</div>`
    : "<span></span>";

  app.innerHTML = `
    <main class="recipe-shell">
      ${recipeToolbar(recipe)}
      <article class="recipe-detail" id="recipe-detail">
        <div class="detail-media">${imageMarkup(recipe, "eager")}</div>
        <div class="detail-content">
          <p class="eyebrow">Now cooking</p>
          <h2>${escapeHtml(recipe.title)}</h2>
          ${starsMarkup(recipe.rating)}
          ${recipe.description ? `<div class="description">${prose(recipe.description)}</div>` : ""}
          <div class="detail-meta">${metaGrid(recipe)}</div>
          <div class="detail-actions">${tags}${source}</div>
        </div>
        <section class="ingredients" aria-labelledby="ingredients-title">
          <div class="section-head">
            <h3 id="ingredients-title">Ingredients</h3>
            <button class="btn small ghost no-print" type="button" id="reset-progress" hidden>${icon("reset")} Reset</button>
          </div>
          ${ingredientGroups.map((g) => `${g.heading}<ul>${g.items}</ul>`).join("") || `<p class="help">No ingredients listed.</p>`}
        </section>
        <section class="directions" aria-labelledby="directions-title">
          <div class="section-head"><h3 id="directions-title">Directions</h3></div>
          ${directionGroups.map((g) => `${g.heading}<ol>${g.items}</ol>`).join("") || `<p class="help">No directions listed.</p>`}
        </section>
        ${extras ? `<section class="notes">${extras}</section>` : ""}
      </article>
    </main>`;

  bindRecipe(recipe, progress);
  restoreRecipeScroll(recipe.slug);
}

function bindRecipe(recipe, progress) {
  const reset = document.getElementById("reset-progress");
  const save = () => {
    storageSet(progressKey(recipe.slug), progress.i.length || progress.d.length ? progress : null);
    reset.hidden = !progress.i.length && !progress.d.length;
  };
  save();

  app.querySelectorAll("[data-ingredient]").forEach((box) => {
    box.addEventListener("change", () => {
      const index = Number(box.dataset.ingredient);
      progress.i = box.checked ? [...new Set([...progress.i, index])] : progress.i.filter((i) => i !== index);
      save();
    });
  });
  app.querySelectorAll("[data-step]").forEach((step) => {
    step.addEventListener("click", (event) => {
      if (event.target.closest("a")) return;
      const index = Number(step.dataset.step);
      const done = step.getAttribute("aria-pressed") !== "true";
      step.setAttribute("aria-pressed", String(done));
      progress.d = done ? [...new Set([...progress.d, index])] : progress.d.filter((i) => i !== index);
      save();
    });
  });
  reset.addEventListener("click", () => {
    progress.i = [];
    progress.d = [];
    app.querySelectorAll("[data-ingredient]").forEach((box) => { box.checked = false; });
    app.querySelectorAll("[data-step]").forEach((step) => step.setAttribute("aria-pressed", "false"));
    save();
  });

  document.getElementById("print-recipe")?.addEventListener("click", () => {
    closePopovers();
    window.print();
  });
  document.getElementById("delete-recipe")?.addEventListener("click", () => deleteRecipe(recipe));
  document.getElementById("send-getme")?.addEventListener("click", () => openGetme(recipe, progress));
  bindWakeLock();

  let ticking = false;
  const onScroll = () => {
    if (ticking) return;
    ticking = true;
    window.requestAnimationFrame(() => {
      storageSet(scrollKey(recipe.slug), Math.round(window.scrollY) || null);
      ticking = false;
    });
  };
  window.addEventListener("scroll", onScroll, { passive: true });
  teardown.push(() => window.removeEventListener("scroll", onScroll));
}

function restoreRecipeScroll(slug) {
  const saved = Number(storageGet(scrollKey(slug), 0));
  if (saved) window.requestAnimationFrame(() => window.setTimeout(() => window.scrollTo(0, saved), 80));
}

function bindWakeLock() {
  const button = document.getElementById("wake-lock");
  if (!button) return;
  let lock = null;
  let wanted = false;
  const set = (on) => button.setAttribute("aria-pressed", String(on));
  async function acquire() {
    try {
      lock = await navigator.wakeLock.request("screen");
      set(true);
      lock.addEventListener("release", () => {
        lock = null;
        if (!wanted) set(false);
      });
    } catch (error) {
      wanted = false;
      set(false);
      toast("Your browser didn't allow keeping the screen on.", { error: true });
    }
  }
  button.addEventListener("click", () => {
    wanted = !wanted;
    if (wanted) acquire();
    else {
      lock?.release();
      set(false);
    }
  });
  const onVisible = () => {
    if (wanted && !lock && document.visibilityState === "visible") acquire();
  };
  document.addEventListener("visibilitychange", onVisible);
  teardown.push(() => {
    wanted = false;
    lock?.release();
    document.removeEventListener("visibilitychange", onVisible);
  });
}

async function deleteRecipe(recipe) {
  closePopovers();
  const ok = await confirmDialog({
    title: `Delete ${recipe.title}?`,
    message: "This removes the recipe and its photo for everyone. It can't be undone.",
    confirm: "Delete",
    danger: true
  });
  if (!ok) return;
  try {
    await api(`api/recipes/${encodeURIComponent(recipe.slug)}?version=${encodeURIComponent(recipe.version)}`, { method: "DELETE" });
    state.recipes = state.recipes.filter((r) => r.slug !== recipe.slug);
    state.listETag = "";
    storageSet(progressKey(recipe.slug), null);
    storageSet(scrollKey(recipe.slug), null);
    toast(`Deleted ${recipe.title}.`);
    navigate(currentBoardReturn(), { replace: true });
  } catch (error) {
    toast(error.message, { error: true });
  }
}

// ---------- Sending ingredients to getme ----------

function openGetme(recipe, progress) {
  const dialog = document.createElement("dialog");
  dialog.className = "sheet";
  let index = 0;
  const rows = recipe.ingredients.map((group) => {
    const heading = group.heading ? `<li><h4 class="group-heading">${escapeHtml(group.heading)}</h4></li>` : "";
    return heading + group.items.map((item) => {
      const i = index++;
      const have = progress.i.includes(i);
      return `<li class="${have ? "is-off" : ""}">
        <input type="checkbox" aria-label="Add this item" ${have ? "" : "checked"}>
        <input class="input" type="text" value="${escapeHtml(item)}" aria-label="Item name" maxlength="160">
      </li>`;
    }).join("");
  }).join("");
  dialog.innerHTML = `
    <header class="sheet-head">
      <h2>Add to getme</h2>
      <button class="icon-btn" type="button" data-close aria-label="Close">${icon("close")}</button>
    </header>
    <div class="sheet-body">
      <p class="help">Uncheck what you already have, and tidy up names if you like.${progress.i.length ? " Ingredients you checked off on the recipe start unchecked." : ""}</p>
      <ul class="getme-list">${rows}</ul>
    </div>
    <footer class="sheet-foot">
      <button class="btn ghost" type="button" data-toggle-all>Select none</button>
      <span class="spacer"></span>
      <button class="btn" type="button" data-close>Cancel</button>
      <button class="btn primary" type="button" data-send>Add items</button>
    </footer>`;
  document.body.append(dialog);

  const boxes = () => [...dialog.querySelectorAll('.getme-list input[type="checkbox"]')];
  const send = dialog.querySelector("[data-send]");
  const toggleAll = dialog.querySelector("[data-toggle-all]");
  function update() {
    const chosen = boxes().filter((box) => box.checked).length;
    send.textContent = chosen === 1 ? "Add 1 item" : `Add ${chosen} items`;
    send.disabled = chosen === 0;
    toggleAll.textContent = chosen === boxes().length ? "Select none" : "Select all";
    boxes().forEach((box) => box.closest("li").classList.toggle("is-off", !box.checked));
  }
  dialog.addEventListener("change", update);
  toggleAll.addEventListener("click", () => {
    const all = boxes().every((box) => box.checked);
    boxes().forEach((box) => { box.checked = !all; });
    update();
  });
  dialog.addEventListener("click", (event) => {
    if (event.target.closest("[data-close]") || event.target === dialog) dialog.close();
  });
  dialog.addEventListener("close", () => dialog.remove());
  send.addEventListener("click", async () => {
    const items = boxes().filter((box) => box.checked)
      .map((box) => box.closest("li").querySelector(".input").value.trim())
      .filter(Boolean);
    send.disabled = true;
    send.textContent = "Adding…";
    try {
      const result = await api("api/getme", { method: "POST", body: { items } });
      dialog.close();
      toast(`Added ${result.added} item${result.added === 1 ? "" : "s"} to ${result.list}.`);
    } catch (error) {
      toast(error.message, { error: true });
      update();
    }
  });
  update();
  dialog.showModal();
  send.focus();
}

// ---------- Editor ----------

const RATING_LABELS = ["Not rated", "1 star", "2 stars", "3 stars", "4 stars", "5 stars", "Rare special: glows gold in the lucky spinner"];

function renderEditor(recipe) {
  const isNew = !recipe;
  const original = recipe || {
    title: "", description: "", source_url: "", image: "", tags: [], servings: "",
    prep_time: 0, cook_time: 0, rating: 0, ingredients: [], directions: [], notes: "", sections: []
  };
  const edit = { rating: original.rating || 0, imageFile: null, imageURL: "", removeImage: false, previewURL: "" };
  const cancelHref = isNew ? currentBoardReturn() : recipeUrl(original);
  document.title = `${isNew ? "New recipe" : `Edit ${original.title}`} · ${siteName}`;
  document.body.classList.add("has-editor-bar");

  app.innerHTML = `
    <main class="editor-shell">
      <nav class="recipe-toolbar"><a class="back-link" href="${escapeHtml(cancelHref)}">${icon("back")} ${isNew ? escapeHtml(siteName) : escapeHtml(original.title)}</a></nav>
      <h1>${isNew ? "New recipe" : "Edit recipe"}</h1>
      ${isNew ? `
      <section class="panel import-panel" aria-labelledby="import-title">
        <h2 id="import-title">${icon("link")} Import from a website</h2>
        <p class="help">Paste a link to a recipe page and CookMe fills in the form. Check it over, then save.</p>
        <form class="import-row" id="import-form">
          <input class="input" type="url" name="url" placeholder="https://www.example.com/best-lasagna" required aria-label="Recipe web address">
          <button class="btn primary" type="submit">Import</button>
        </form>
        <p class="import-status" id="import-status" aria-live="polite" hidden></p>
      </section>` : ""}
      <form id="editor" class="editor-grid" novalidate>
        <div class="editor-side">
          <section class="panel">
            <span class="field-label" id="photo-label">Photo</span>
            <div class="photo-drop" id="photo-drop" role="button" tabindex="0" aria-labelledby="photo-label"></div>
            <input type="file" id="photo-input" accept="image/jpeg,image/png,image/webp,image/gif,image/avif" hidden>
            <div class="photo-actions">
              <button class="btn small" type="button" id="photo-pick">${icon("upload")} Choose photo</button>
              <button class="btn small danger" type="button" id="photo-remove">${icon("trash")} Remove</button>
            </div>
          </section>
          <section class="panel">
            <div class="field">
              <span class="field-label" id="rating-label">Rating</span>
              <div class="rating-picker" role="radiogroup" aria-labelledby="rating-label" id="rating-picker"></div>
              <small class="rating-label" id="rating-text"></small>
            </div>
            <div class="field-row">
              <label class="field"><span>Servings</span><input name="servings" value="${escapeHtml(original.servings)}" maxlength="40" inputmode="text" placeholder="4"></label>
              <label class="field"><span>Prep min</span><input name="prep_time" type="number" min="0" max="100000" value="${original.prep_time || ""}" inputmode="numeric"></label>
              <label class="field"><span>Cook min</span><input name="cook_time" type="number" min="0" max="100000" value="${original.cook_time || ""}" inputmode="numeric"></label>
            </div>
            <label class="field"><span>Tags</span><input name="tags" value="${escapeHtml(original.tags.join(", "))}" placeholder="dinner, chicken, quick" autocomplete="off" list="tag-options"><small>Separate tags with commas.</small></label>
            <datalist id="tag-options">${allTags().map((tag) => `<option value="${escapeHtml(tag)}">`).join("")}</datalist>
            <label class="field"><span>Source link</span><input name="source_url" type="url" value="${escapeHtml(original.source_url)}" placeholder="https://"></label>
          </section>
        </div>
        <div class="editor-main">
          <section class="panel">
            <label class="field"><span>Title</span><input name="title" value="${escapeHtml(original.title)}" maxlength="200" required autocomplete="off"></label>
            <label class="field"><span>Description</span><textarea name="description" rows="3" placeholder="What makes this one worth making?">${escapeHtml(original.description)}</textarea></label>
          </section>
          <section class="panel">
            <label class="field"><span>Ingredients</span><textarea name="ingredients" rows="10" placeholder="2 cups flour&#10;1 tsp salt&#10;# For the sauce&#10;1 cup cream">${escapeHtml(groupsToText(original.ingredients))}</textarea>
            <small>One per line. Start a line with # for a heading, like “# Sauce”.</small></label>
          </section>
          <section class="panel">
            <label class="field"><span>Directions</span><textarea name="directions" rows="12" placeholder="Preheat the oven to 400°F.&#10;Mix everything together.">${escapeHtml(groupsToText(original.directions))}</textarea>
            <small>One step per line. Start a line with # for a heading.</small></label>
          </section>
          <section class="panel">
            <label class="field"><span>Notes</span><textarea name="notes" rows="4" placeholder="Tips, swaps, what you'd change next time">${escapeHtml(original.notes)}</textarea></label>
          </section>
        </div>
      </form>
    </main>
    <div class="editor-bar">
      <div class="editor-bar-inner">
        ${isNew ? "" : `<button class="btn danger" type="button" id="editor-delete">${icon("trash")}<span class="btn-label">Delete</span></button>`}
        <span class="spacer"></span>
        <a class="btn" href="${escapeHtml(cancelHref)}">Cancel</a>
        <button class="btn primary" type="submit" form="editor" id="editor-save">Save recipe</button>
      </div>
    </div>`;

  const form = document.getElementById("editor");
  const field = (name) => form.elements[name];
  const markDirty = () => { state.editorDirty = true; };
  form.addEventListener("input", markDirty);

  // Photo
  const drop = document.getElementById("photo-drop");
  const input = document.getElementById("photo-input");
  const remove = document.getElementById("photo-remove");
  function showPhoto() {
    if (edit.previewURL) URL.revokeObjectURL(edit.previewURL);
    edit.previewURL = edit.imageFile ? URL.createObjectURL(edit.imageFile) : "";
    const src = edit.previewURL || edit.imageURL || (edit.removeImage ? "" : imageSrc(original.image));
    drop.innerHTML = src
      ? `<img src="${escapeHtml(src)}" alt="Recipe photo">`
      : `<span>Drop a photo here, or click to choose one</span>`;
    remove.hidden = !src;
  }
  function takeFile(file) {
    if (!file) return;
    if (!file.type.startsWith("image/")) {
      toast("That file isn't an image.", { error: true });
      return;
    }
    if (file.size > 15 * 1024 * 1024) {
      toast("That photo is too large. The limit is 15 MB.", { error: true });
      return;
    }
    edit.imageFile = file;
    edit.imageURL = "";
    edit.removeImage = false;
    markDirty();
    showPhoto();
  }
  document.getElementById("photo-pick").addEventListener("click", () => input.click());
  drop.addEventListener("click", () => input.click());
  drop.addEventListener("keydown", (event) => {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      input.click();
    }
  });
  input.addEventListener("change", () => takeFile(input.files[0]));
  drop.addEventListener("dragover", (event) => {
    event.preventDefault();
    drop.classList.add("is-dragging");
  });
  drop.addEventListener("dragleave", () => drop.classList.remove("is-dragging"));
  drop.addEventListener("drop", (event) => {
    event.preventDefault();
    drop.classList.remove("is-dragging");
    takeFile(event.dataTransfer.files[0]);
  });
  remove.addEventListener("click", () => {
    edit.imageFile = null;
    edit.imageURL = "";
    edit.removeImage = true;
    input.value = "";
    markDirty();
    showPhoto();
  });
  teardown.push(() => { if (edit.previewURL) URL.revokeObjectURL(edit.previewURL); });
  showPhoto();

  // Rating
  const picker = document.getElementById("rating-picker");
  function showRating() {
    picker.innerHTML = [1, 2, 3, 4, 5].map((n) =>
      `<button type="button" role="radio" aria-checked="${edit.rating === n}" aria-label="${RATING_LABELS[n]}" data-rating="${n}" class="${edit.rating >= n ? "on" : ""}">★</button>`).join("")
      + `<button type="button" role="radio" aria-checked="${edit.rating === 6}" aria-label="${RATING_LABELS[6]}" title="Rare special" data-rating="6" class="special ${edit.rating === 6 ? "on" : ""}">✦</button>`
      + `<button type="button" class="clear" data-rating="0" ${edit.rating ? "" : "hidden"}>Clear</button>`;
    document.getElementById("rating-text").textContent = RATING_LABELS[edit.rating] || "";
  }
  picker.addEventListener("click", (event) => {
    const button = event.target.closest("[data-rating]");
    if (!button) return;
    edit.rating = Number(button.dataset.rating);
    markDirty();
    showRating();
    picker.querySelector(`[data-rating="${edit.rating || 1}"]`)?.focus();
  });
  showRating();

  // Import
  const importForm = document.getElementById("import-form");
  importForm?.addEventListener("submit", async (event) => {
    event.preventDefault();
    const status = document.getElementById("import-status");
    const button = importForm.querySelector("button");
    const url = importForm.elements.url.value.trim();
    if (!url) {
      importForm.elements.url.focus();
      return;
    }
    if (state.editorDirty && field("title").value.trim()) {
      const ok = await confirmDialog({ title: "Replace what you've typed?", message: "Importing fills in the form from the website.", confirm: "Import" });
      if (!ok) return;
    }
    button.disabled = true;
    status.hidden = false;
    status.classList.remove("is-error");
    status.textContent = "Reading the recipe…";
    try {
      const draft = await api("api/import", { method: "POST", body: { url } });
      const r = draft.recipe;
      field("title").value = r.title || "";
      field("description").value = r.description || "";
      field("servings").value = r.servings || "";
      field("prep_time").value = r.prep_time || "";
      field("cook_time").value = r.cook_time || "";
      field("tags").value = (r.tags || []).join(", ");
      field("source_url").value = r.source_url || url;
      field("ingredients").value = groupsToText(r.ingredients);
      field("directions").value = groupsToText(r.directions);
      edit.imageFile = null;
      edit.imageURL = draft.image_url || "";
      edit.removeImage = false;
      showPhoto();
      markDirty();
      status.textContent = `Imported “${r.title}”. Check it over, then save.`;
      field("title").focus();
    } catch (error) {
      status.classList.add("is-error");
      status.textContent = error.message;
    } finally {
      button.disabled = false;
    }
  });

  document.getElementById("editor-delete")?.addEventListener("click", async () => {
    const ok = await confirmDialog({
      title: `Delete ${original.title}?`,
      message: "This removes the recipe and its photo for everyone. It can't be undone.",
      confirm: "Delete",
      danger: true
    });
    if (!ok) return;
    try {
      await api(`api/recipes/${encodeURIComponent(original.slug)}?version=${encodeURIComponent(original.version)}`, { method: "DELETE" });
      state.recipes = state.recipes.filter((r) => r.slug !== original.slug);
      state.listETag = "";
      state.editorDirty = false;
      toast(`Deleted ${original.title}.`);
      navigate(currentBoardReturn(), { replace: true });
    } catch (error) {
      toast(error.message, { error: true });
    }
  });

  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    const title = field("title").value.trim();
    if (!title) {
      field("title").focus();
      toast("Give the recipe a title.", { error: true });
      return;
    }
    const save = document.getElementById("editor-save");
    save.disabled = true;
    save.textContent = "Saving…";
    const body = {
      ...original,
      title,
      description: field("description").value,
      servings: field("servings").value.trim(),
      prep_time: Math.max(0, Math.round(Number(field("prep_time").value) || 0)),
      cook_time: Math.max(0, Math.round(Number(field("cook_time").value) || 0)),
      rating: edit.rating,
      tags: field("tags").value.split(",").map((tag) => tag.trim()).filter(Boolean),
      source_url: field("source_url").value.trim(),
      ingredients: textToGroups(field("ingredients").value),
      directions: textToGroups(field("directions").value),
      notes: field("notes").value,
      image: edit.removeImage ? "" : original.image,
      image_url: edit.imageFile ? "" : edit.imageURL
    };
    try {
      const result = isNew
        ? await api("api/recipes", { method: "POST", body })
        : await api(`api/recipes/${encodeURIComponent(original.slug)}`, { method: "PUT", body });
      let saved = result.recipe;
      if (edit.imageFile) {
        try {
          saved = (await api(`api/recipes/${encodeURIComponent(saved.slug)}/image`, { method: "PUT", body: edit.imageFile, raw: true })).recipe;
        } catch (error) {
          result.warning = `The recipe is saved, but the photo didn't upload: ${error.message}`;
        }
      }
      upsertRecipe(saved);
      state.editorDirty = false;
      if (result.warning) toast(result.warning, { error: true });
      else toast(isNew ? `Added ${saved.title}.` : "Saved.");
      navigate(recipeUrl(saved), { replace: !isNew });
    } catch (error) {
      toast(error.message, { error: true });
      save.disabled = false;
      save.textContent = "Save recipe";
    }
  });

  if (isNew) document.querySelector("#import-form input")?.focus();
  else field("title").focus();
}

// ---------- Start ----------

render();
