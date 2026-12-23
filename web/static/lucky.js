// The lucky spinner: a case-opening reel that lands on a random recipe.
// Card rarity follows the recipe's rating; a 6 is a gold "rare special".
import { escapeHtml, imageMarkup, recipeUrl } from "./util.js";

const SPIN_DURATION = 7200;
const SPIN_EASING = "cubic-bezier(0.18, 0.58, 0.08, 1)";
const SPIN_BUFFER = 650;
// A beat after the reel is laid out before it starts moving.
const START_DELAY = 300;
const REVEAL_DURATION = 1400;

const RARITIES = [
  { name: "Consumer Grade", color: "#B0C3D9" },
  { name: "Industrial Grade", color: "#5E98D9" },
  { name: "Mil-Spec", color: "#4B69FF" },
  { name: "Restricted", color: "#8847FF" },
  { name: "Classified", color: "#D32CE6" },
  { name: "Covert", color: "#EB4B4B" },
  { name: "Rare Special", color: "#FFD700" }
];

let spinTimer = 0;
let revealTimer = 0;
let opener = null;

function rarity(recipe) {
  const rating = Number(recipe.rating);
  const index = Number.isFinite(rating) && rating > 0 ? Math.min(Math.round(rating), RARITIES.length - 1) : 0;
  return RARITIES[index];
}

function reducedMotion() {
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

function stopTimers() {
  if (spinTimer) window.clearTimeout(spinTimer);
  if (revealTimer) window.clearTimeout(revealTimer);
  spinTimer = revealTimer = 0;
}

function rgba(hex, alpha) {
  const value = hex.trim().replace(/^#/, "");
  const full = value.length === 3 ? value.split("").map((c) => c + c).join("") : value;
  const number = Number.parseInt(full, 16);
  if (!Number.isFinite(number)) return `rgba(240, 155, 120, ${alpha})`;
  return `rgba(${(number >> 16) & 255}, ${(number >> 8) & 255}, ${number & 255}, ${alpha})`;
}

function animate(element, keyframes, options) {
  if (!element || typeof element.animate !== "function" || reducedMotion()) return Promise.resolve();
  return element.animate(keyframes, options).finished.catch(() => {});
}

function card(recipe, index, isWinner, link) {
  const tier = rarity(recipe);
  return `
    <a class="lucky-card${isWinner ? " is-winner" : ""}" href="${escapeHtml(link(recipe))}" ${isWinner ? "data-winning-card" : `tabindex="-1" aria-hidden="true"`} data-rarity="${escapeHtml(tier.name)}" style="--delay-index: ${index}; --rarity-color: ${tier.color}">
      <span class="lucky-card-image">${imageMarkup(recipe, "lazy", "240px")}</span>
      <strong>${escapeHtml(recipe.title)}</strong>
      <span class="lucky-card-aura" aria-hidden="true"></span>
      <span class="lucky-card-gleam" aria-hidden="true"></span>
    </a>
  `;
}

function playReveal(winningCard) {
  const color = window.getComputedStyle(winningCard).getPropertyValue("--rarity-color").trim() || "#f09b78";
  const timing = { duration: REVEAL_DURATION, easing: "cubic-bezier(0.16, 1, 0.3, 1)", fill: "both" };
  return Promise.all([
    animate(winningCard, [
      { borderColor: rgba(color, 0.28), boxShadow: "0 12px 32px rgba(0, 0, 0, 0.22)", transform: "translateY(0) scale(1)" },
      { borderColor: rgba(color, 0.95), boxShadow: `0 0 0 1px ${rgba(color, 0.74)}, 0 0 64px ${rgba(color, 0.72)}, 0 24px 70px ${rgba(color, 0.42)}`, transform: "translateY(-9px) scale(1.045)", offset: 0.28 },
      { boxShadow: `0 0 0 1px ${rgba(color, 0.58)}, 0 0 48px ${rgba(color, 0.48)}, 0 20px 52px ${rgba(color, 0.3)}`, transform: "translateY(-4px) scale(0.995)", offset: 0.62 },
      { borderColor: color, boxShadow: `0 0 0 1px ${rgba(color, 0.42)}, 0 0 34px ${rgba(color, 0.32)}, 0 18px 46px ${rgba(color, 0.26)}`, transform: "translateY(-3px) scale(1)" }
    ], timing),
    animate(winningCard.querySelector(".lucky-card-aura"), [
      { opacity: 0, transform: "scale(0.82)" },
      { opacity: 1, transform: "scale(1.12)", offset: 0.28 },
      { opacity: 0.72, transform: "scale(0.98)", offset: 0.62 },
      { opacity: 0.56, transform: "scale(1)" }
    ], timing),
    animate(winningCard.querySelector(".lucky-card-image img"), [
      { filter: "brightness(0.84) saturate(0.9)", transform: "scale(1)" },
      { filter: "brightness(1.24) saturate(1.22)", transform: "scale(1.035)", offset: 0.28 },
      { filter: "brightness(1.05) saturate(1.08)", transform: "scale(1.01)", offset: 0.62 },
      { filter: "none", transform: "scale(1)" }
    ], timing),
    animate(winningCard.querySelector(".lucky-card-gleam"), [
      { opacity: 0, transform: "translateX(-190%) skewX(-14deg)" },
      { opacity: 1, offset: 0.16 },
      { opacity: 0.82, offset: 0.72 },
      { opacity: 0, transform: "translateX(345%) skewX(-14deg)" }
    ], { duration: 980, delay: 120, easing: "cubic-bezier(0.2, 0.82, 0.2, 1)", fill: "both" })
  ]);
}

// link gives a recipe's address, so the pick can keep the current filters.
export function openLucky(recipes, link = recipeUrl) {
  closeLucky();
  if (!recipes.length) return;
  opener = document.activeElement;
  document.body.insertAdjacentHTML("beforeend", `
    <div class="lucky-overlay" data-lucky-overlay>
      <section class="lucky-modal" role="dialog" aria-modal="true" aria-labelledby="lucky-title">
        <header class="lucky-head">
          <h2 id="lucky-title">Pick a recipe</h2>
          <button class="lucky-close" type="button" aria-label="Close" data-lucky-close>
            <svg aria-hidden="true" viewBox="0 0 24 24"><path d="M18 6 6 18"></path><path d="m6 6 12 12"></path></svg>
          </button>
        </header>
        <div class="lucky-reel-shell">
          <div class="lucky-marker" aria-hidden="true"></div>
          <div class="lucky-reel-viewport">
            <div class="lucky-reel-track" id="lucky-reel-track"></div>
          </div>
        </div>
        <footer class="lucky-actions">
          <a class="lucky-result" id="lucky-result" href="#" aria-live="polite">Open recipe</a>
          <button class="spin-again" type="button" id="spin-again">Spin again</button>
        </footer>
      </section>
    </div>
  `);
  const overlay = document.querySelector("[data-lucky-overlay]");
  overlay.addEventListener("click", (event) => {
    if (event.target === overlay || event.target.closest("[data-lucky-close]")) closeLucky();
  });
  overlay.closeOnEscape = (event) => {
    if (event.key === "Escape") closeLucky();
  };
  document.addEventListener("keydown", overlay.closeOnEscape);
  document.body.classList.add("modal-open");
  overlay.querySelector("[data-lucky-close]").focus();
  document.getElementById("spin-again").addEventListener("click", () => spin(recipes, link));
  window.requestAnimationFrame(() => spin(recipes, link));
}

export function closeLucky() {
  const overlay = document.querySelector("[data-lucky-overlay]");
  if (!overlay) return;
  stopTimers();
  document.removeEventListener("keydown", overlay.closeOnEscape);
  overlay.remove();
  document.body.classList.remove("modal-open");
  if (opener && document.contains(opener)) opener.focus();
  opener = null;
}

function spin(recipes, link) {
  const overlay = document.querySelector("[data-lucky-overlay]");
  const track = document.getElementById("lucky-reel-track");
  const viewport = overlay?.querySelector(".lucky-reel-viewport");
  const result = document.getElementById("lucky-result");
  const again = document.getElementById("spin-again");
  if (!overlay || !track || !viewport) return;
  stopTimers();

  const pick = () => recipes[Math.floor(Math.random() * recipes.length)];
  const winner = pick();
  const leading = Array.from({ length: 34 }, pick);
  const winnerIndex = leading.length;
  const reel = leading.concat(winner, Array.from({ length: 8 }, pick));
  overlay.classList.remove("is-done", "is-revealing");
  overlay.classList.add("is-spinning");
  result.href = "#";
  result.textContent = "Open recipe";
  again.disabled = true;

  track.style.setProperty("transition", "none");
  track.style.transform = "translateX(0)";
  track.innerHTML = reel.map((recipe, index) => card(recipe, index, index === winnerIndex, link)).join("");

  const duration = reducedMotion() ? 600 : SPIN_DURATION;
  spinTimer = window.setTimeout(() => {
    spinTimer = 0;
    const winning = track.querySelector("[data-winning-card]");
    if (!winning) return;
    const target = winning.offsetLeft - (viewport.clientWidth - winning.offsetWidth) / 2;
    track.style.setProperty("transition", `transform ${duration}ms ${SPIN_EASING}`, "important");
    track.style.transform = `translateX(-${Math.max(0, target)}px)`;

    const settle = () => {
      if (!overlay.classList.contains("is-revealing")) return;
      overlay.classList.remove("is-revealing");
      overlay.classList.add("is-done");
      again.disabled = false;
    };
    const finish = () => {
      if (!overlay.classList.contains("is-spinning")) return;
      overlay.classList.remove("is-spinning");
      overlay.classList.add("is-revealing");
      result.href = link(winner);
      result.textContent = `Open ${winner.title}`;
      winning.removeAttribute("tabindex");
      winning.removeAttribute("aria-hidden");
      playReveal(winning).then(settle);
      revealTimer = window.setTimeout(settle, REVEAL_DURATION + 180);
    };
    track.addEventListener("transitionend", finish, { once: true });
    window.setTimeout(finish, duration + SPIN_BUFFER);
  }, START_DELAY);
}
