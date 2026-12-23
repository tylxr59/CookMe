// Small helpers shared by the cookbook's modules.

export function escapeHtml(value) {
  return String(value ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#039;");
}

export function recipeUrl(recipe) {
  return `?recipe=${encodeURIComponent(recipe.slug)}`;
}

// imageSrc returns a URL for a recipe photo: a file in the images folder or
// a web address from a hand-written recipe.
export function imageSrc(image) {
  if (!image) return "";
  if (/^https?:\/\//i.test(image)) return image;
  const name = image.replace(/^\.?\/?images\//, "");
  return `images/${encodeURIComponent(name)}`;
}

// imageMarkup is a recipe's photo. Given sizes (the CSS width it's shown
// at), a photo in the images folder offers the server's smaller copies, so a
// card doesn't download and decode the full-size photo.
export function imageMarkup(recipe, loading = "lazy", sizes = "") {
  const src = imageSrc(recipe.image);
  if (!src) return `<span class="image-placeholder">${icon("chef")}</span>`;
  const srcset = sizes && src.startsWith("images/")
    ? ` srcset="${escapeHtml(`${src}?w=400 400w, ${src}?w=600 600w, ${src}?w=800 800w`)}" sizes="${escapeHtml(sizes)}"`
    : "";
  return `<img src="${escapeHtml(src)}"${srcset} alt="" loading="${loading}" decoding="async">`;
}

// cardSizes is about how wide a card in the recipe browser is: half a phone,
// otherwise a column of the grid.
export const cardSizes = "(max-width: 660px) 50vw, 350px";

// tagGroups counts how many recipes use each tag, ignoring case. A long list
// is split, with the tags people use most first.
export function tagGroups(recipes) {
  const tags = new Map();
  recipes.forEach((recipe) => new Set(recipe.tags.map((tag) => tag.toLowerCase())).forEach((key) => {
    const name = tags.get(key)?.[0] ?? recipe.tags.find((tag) => tag.toLowerCase() === key);
    tags.set(key, [name, (tags.get(key)?.[1] || 0) + 1]);
  }));
  const all = [...tags.values()].sort((a, b) => a[0].localeCompare(b[0]));
  if (all.length <= 12) return { popular: [], more: all };
  return {
    popular: all.filter(([, count]) => count >= 3).sort((a, b) => b[1] - a[1]),
    more: all.filter(([, count]) => count < 3)
  };
}

export function formatTime(minutes) {
  const value = Number(minutes);
  if (!value) return "–";
  if (value < 60) return `${value}m`;
  const hours = Math.floor(value / 60);
  const rest = value % 60;
  return rest ? `${hours}h ${rest}m` : `${hours}h`;
}

// inline renders the bits of Markdown people use inside a line: **bold**,
// *italic*, and [links](https://...). Everything else is escaped.
export function inline(text) {
  return escapeHtml(text)
    .replace(/\*\*(.+?)\*\*/g, "<strong>$1</strong>")
    .replace(/(^|[^*])\*([^*\s][^*]*?)\*(?!\*)/g, "$1<em>$2</em>")
    .replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, '<a href="$2" target="_blank" rel="noreferrer">$1</a>');
}

// prose renders a block of text: paragraphs, and "- " lists.
export function prose(text) {
  return String(text || "")
    .split(/\n\s*\n/)
    .map((block) => {
      const lines = block.split("\n").map((line) => line.trim()).filter(Boolean);
      if (!lines.length) return "";
      if (lines.every((line) => /^[-*]\s+/.test(line))) {
        return `<ul>${lines.map((line) => `<li>${inline(line.replace(/^[-*]\s+/, ""))}</li>`).join("")}</ul>`;
      }
      return `<p>${lines.map(inline).join("<br>")}</p>`;
    })
    .join("");
}

// The editor shows ingredients and steps one per line, with "# Heading"
// lines between groups.
export function groupsToText(groups) {
  return (groups || []).map((group) => {
    const lines = group.items.map((item) => item.replace(/\s*\n\s*/g, " "));
    return (group.heading ? [`# ${group.heading}`, ...lines] : lines).join("\n");
  }).join("\n");
}

export function textToGroups(text) {
  const groups = [];
  let current = null;
  String(text || "").split("\n").forEach((line) => {
    const trimmed = line.trim();
    if (!trimmed) return;
    if (trimmed.startsWith("#")) {
      current = { heading: trimmed.replace(/^#+\s*/, ""), items: [] };
      groups.push(current);
      return;
    }
    if (!current) {
      current = { heading: "", items: [] };
      groups.push(current);
    }
    current.items.push(trimmed.replace(/^(\d+[.)]|[-*•])\s+/, ""));
  });
  return groups;
}

const ICONS = {
  book: '<path d="M12 6C9 4 5 4 2 4v15c3 0 7 0 10 2 3-2 7-2 10-2V4c-3 0-7 0-10 2v15"/>',
  heart: '<path d="M12 21 4 13C-2 6 6 0 11 5l1 1 1-1c5-5 13 1 7 8Z"/>',
  play: '<path stroke="none" fill="currentColor" d="M6 4q0-2 2-1l13 8q1.5 1 0 2L8 21q-2 1-2-1Z"/>',
  plus: '<path d="M12 5v14"/><path d="M5 12h14"/>',
  palette: '<path d="M12 22a10 10 0 1 1 10-10c0 2.8-2.2 4-4 4h-1.8a2 2 0 0 0-1.5 3.3c.4.5.3 2.7-2.7 2.7Z"/><circle cx="7.5" cy="10.5" r="1"/><circle cx="12" cy="7.5" r="1"/><circle cx="16.5" cy="10.5" r="1"/>',
  user: '<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>',
  settings: '<path d="M4 7h10"/><path d="M18 7h2"/><path d="M4 17h4"/><path d="M12 17h8"/><circle cx="16" cy="7" r="2"/><circle cx="10" cy="17" r="2"/>',
  logout: '<path d="M10 5H5v14h5"/><path d="m14 8 4 4-4 4"/><path d="M18 12H9"/>',
  login: '<path d="M14 5h5v14h-5"/><path d="m10 8 4 4-4 4"/><path d="M14 12H5"/>',
  edit: '<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/>',
  trash: '<path d="M4 7h16"/><path d="M10 11v6"/><path d="M14 11v6"/><path d="M6 7l1 13h10l1-13"/><path d="M9 7V4h6v3"/>',
  cart: '<circle cx="9" cy="20" r="1.5"/><circle cx="18" cy="20" r="1.5"/><path d="M2 3h3l2.7 12.4a2 2 0 0 0 2 1.6h7.8a2 2 0 0 0 2-1.5L21 8H6"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.9 4.9 1.4 1.4"/><path d="m17.7 17.7 1.4 1.4"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m4.9 19.1 1.4-1.4"/><path d="m17.7 6.3 1.4-1.4"/>',
  print: '<path d="M6 9V3h12v6"/><rect x="3" y="9" width="18" height="8" rx="2"/><path d="M6 14h12v7H6z"/>',
  file: '<path d="M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9Z"/><path d="M14 3v6h6"/><path d="M8 13h8"/><path d="M8 17h5"/>',
  expand: '<path d="m7 10 5 5 5-5"/>',
  sidebar: '<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="M9.5 4v16"/>',
  back: '<path d="m15 6-6 6 6 6"/>',
  more: '<circle cx="5" cy="12" r="1.2"/><circle cx="12" cy="12" r="1.2"/><circle cx="19" cy="12" r="1.2"/>',
  upload: '<path d="M12 15V3"/><path d="m7 8 5-5 5 5"/><path d="M4 15v4a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4"/>',
  link: '<path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7"/><path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7"/>',
  reset: '<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/>',
  close: '<path d="M18 6 6 18"/><path d="m6 6 12 12"/>',
  dice: '<rect x="3" y="3" width="18" height="18" rx="3"/><path d="M8 8h.01"/><path d="M16 8h.01"/><path d="M12 12h.01"/><path d="M8 16h.01"/><path d="M16 16h.01"/>',
  shuffle: '<path d="M16 3h5v5"/><path d="M4 20 21 3"/><path d="M21 16v5h-5"/><path d="m15 15 6 6"/><path d="m4 4 5 5"/>',
  search: '<path d="m21 21-4.35-4.35"/><circle cx="11" cy="11" r="7"/>',
  tag: '<path d="M20.59 13.41 13.42 20.58a2 2 0 0 1-2.83 0L3 13V3h10l7.59 7.59a2 2 0 0 1 0 2.82Z"/><path d="M7 7h.01"/>',
  sort: '<path d="M11 5h10"/><path d="M11 12h7"/><path d="M11 19h4"/><path d="M4 7v10"/><path d="m7 14-3 3-3-3"/>',
  down: '<path d="M12 5v14"/><path d="m18 13-6 6-6-6"/>',
  up: '<path d="M12 19V5"/><path d="m6 11 6-6 6 6"/>',
  chef: '<path d="M6 13.9A4 4 0 0 1 7.6 6.2a5 5 0 0 1 8.8 0A4 4 0 0 1 18 13.9V20H6Z"/><path d="M6 17h12"/>'
};

export function icon(name, label = "") {
  const a11y = label ? `role="img" aria-label="${escapeHtml(label)}"` : 'aria-hidden="true"';
  return `<svg class="icon" viewBox="0 0 24 24" ${a11y}>${ICONS[name] || ""}</svg>`;
}

// api calls Grubmoire's JSON API and throws an Error with a message for people.
export async function api(path, { method = "GET", body, raw, etag } = {}) {
  const headers = { Accept: "application/json" };
  // A 304 for this ETag means nothing changed: api returns null.
  if (etag) headers["If-None-Match"] = etag;
  let payload = body;
  if (body !== undefined && !raw) {
    headers["Content-Type"] = "application/json";
    payload = JSON.stringify(body);
  } else if (raw) {
    headers["Content-Type"] = body.type || "application/octet-stream";
  }
  let response;
  try {
    response = await fetch(path, { method, headers, body: payload, credentials: "same-origin" });
  } catch (error) {
    throw new Error("Couldn't reach Grubmoire. Check your connection and try again.");
  }
  if (response.status === 204 || response.status === 304) return null;
  const data = await response.json().catch(() => null);
  if (!response.ok) {
    if (response.status === 401) {
      window.location.href = "login";
    }
    const error = new Error(data?.error?.message || `Something went wrong (${response.status}).`);
    error.code = data?.error?.code;
    error.status = response.status;
    throw error;
  }
  return data;
}

let toastTimer = 0;
export function toast(message, { error = false } = {}) {
  const element = document.getElementById("toast");
  if (!element) return;
  element.textContent = message;
  element.classList.toggle("is-error", error);
  element.classList.add("visible");
  window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => element.classList.remove("visible"), error ? 6000 : 3500);
}

export function storageGet(key, fallback = null) {
  try {
    const value = window.localStorage.getItem(key);
    return value === null ? fallback : JSON.parse(value);
  } catch (error) {
    return fallback;
  }
}

export function storageSet(key, value) {
  try {
    if (value === null || value === undefined) window.localStorage.removeItem(key);
    else window.localStorage.setItem(key, JSON.stringify(value));
  } catch (error) {
    /* storage unavailable: the state just isn't remembered */
  }
}

// confirmDialog asks a yes/no question in a modal and resolves to a boolean.
export function confirmDialog({ title, message, confirm = "OK", danger = false }) {
  return new Promise((resolve) => {
    const dialog = document.createElement("dialog");
    dialog.className = "sheet";
    dialog.innerHTML = `
      <header class="sheet-head"><h2>${escapeHtml(title)}</h2></header>
      <div class="sheet-body"><p>${escapeHtml(message)}</p></div>
      <footer class="sheet-foot">
        <button class="btn" type="button" value="cancel">Cancel</button>
        <button class="btn ${danger ? "danger" : "primary"}" type="button" value="ok">${escapeHtml(confirm)}</button>
      </footer>`;
    document.body.append(dialog);
    let answer = false;
    dialog.addEventListener("click", (event) => {
      const button = event.target.closest("button[value]");
      if (button) {
        answer = button.value === "ok";
        dialog.close();
      } else if (event.target === dialog) {
        dialog.close();
      }
    });
    dialog.addEventListener("close", () => {
      dialog.remove();
      resolve(answer);
    });
    dialog.showModal();
    dialog.querySelector('button[value="cancel"]').focus();
  });
}
