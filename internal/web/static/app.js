// simstim client script: small enhancements on top of the server-rendered
// page. Plain JavaScript, no build step. Behaviour and messages follow
// spike.news.
"use strict";

// Cookies hold URI-encoded JSON, kept for 400 days.
const COOKIE_MAX_AGE = 34560000;
// The feeds cookie is capped, encoded, at this many characters.
const FEEDS_COOKIE_LIMIT = 3800;
// An import keeps at most this many feeds and checks this many at a time.
const IMPORT_MAX = 100;
const IMPORT_BATCH = 5;
const EXPORT_FILE = "simstim.feeds.txt";

function readCookie(name) {
  const prefix = name + "=";
  for (const part of document.cookie.split("; ")) {
    if (part.startsWith(prefix)) {
      try {
        return JSON.parse(decodeURIComponent(part.slice(prefix.length)));
      } catch {
        return null;
      }
    }
  }
  return null;
}

function encodeCookie(value) {
  return encodeURIComponent(JSON.stringify(value));
}

function writeCookie(name, value) {
  const secure = location.protocol === "https:" ? "; secure" : "";
  document.cookie = `${name}=${encodeCookie(value)}; max-age=${COOKIE_MAX_AGE}; samesite=lax${secure}`;
}

function deleteCookie(name) {
  document.cookie = `${name}=; max-age=0; samesite=lax`;
}

// Toasts: a message that goes away after five seconds, or when clicked.
function notify(type, message) {
  const toast = document.createElement("button");
  toast.type = "button";
  toast.className = `toast ${type}`;
  toast.textContent = message;
  toast.addEventListener("click", () => toast.remove());
  document.querySelector(".toasts").append(toast);
  setTimeout(() => toast.remove(), 5000);
}

// The spinner shows while any request is in flight.
let busy = 0;
function spinner(on) {
  busy += on ? 1 : -1;
  document.querySelector(".spinner").hidden = busy === 0;
}

// A feed whose favicon fails to load shows the simstim logo instead.
function watchIcon(img) {
  const fallback = () => { img.src = "static/logo.svg"; };
  if (img.complete && img.naturalWidth === 0 && img.getAttribute("src")) {
    fallback();
  } else {
    img.addEventListener("error", fallback, { once: true });
  }
}

// Show More / Show Less, remembered per feed in the "expanded" cookie.
document.addEventListener("click", (event) => {
  const button = event.target.closest("button.more");
  if (!button) return;
  const section = button.closest("[data-feed]");
  const expanded = section.classList.toggle("expanded");
  button.textContent = expanded ? "Show Less" : "Show More";
  button.setAttribute("aria-checked", expanded);
  button.setAttribute("aria-label", expanded ? "Read less" : "Read more");

  const url = section.dataset.feed;
  const list = (readCookie("expanded") || []).filter((u) => u !== url);
  if (expanded) list.push(url);
  writeCookie("expanded", list);
});

// Fold / unfold a source down to its title, remembered per feed in the
// "folded" cookie.
document.addEventListener("click", (event) => {
  const button = event.target.closest("button.fold");
  if (!button) return;
  const section = button.closest("[data-feed]");
  const folded = section.classList.toggle("folded");
  button.setAttribute("aria-expanded", !folded);

  const url = section.dataset.feed;
  const list = (readCookie("folded") || []).filter((u) => u !== url);
  if (folded) list.push(url);
  writeCookie("folded", list);
});

// Back to top: the button shows once the page has scrolled a screen.
const toTop = document.getElementById("to-top");
function updateToTop() {
  toTop.hidden = window.scrollY < window.innerHeight;
}
window.addEventListener("scroll", updateToTop, { passive: true });
toTop.addEventListener("click", () => {
  const smooth = !matchMedia("(prefers-reduced-motion: reduce)").matches;
  window.scrollTo({ top: 0, behavior: smooth ? "smooth" : "auto" });
});

// ---- Links and refresh ------------------------------------------------------

// As on spike.news, headlines open in a new tab on wide screens and in the
// same tab below 1024px.
function applyLinkTargets() {
  const target = window.innerWidth < 1024 ? "_self" : "_blank";
  document.querySelectorAll("#feeds a.headline, #feeds a.comments").forEach((a) => { a.target = target; });
}

let resizeTimer;
window.addEventListener("resize", () => {
  clearTimeout(resizeTimer);
  resizeTimer = setTimeout(applyLinkTargets, 50);
});

// refreshFeeds reloads the sources from the server without reloading the
// page, so edit mode, scroll position and open sections stay as they are.
let refreshing = false;
async function refreshFeeds() {
  if (refreshing) return;
  refreshing = true;
  const button = document.getElementById("refresh");
  button.classList.add("loading");
  try {
    const res = await fetch(location.href, { cache: "no-store" });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const fresh = new DOMParser().parseFromString(await res.text(), "text/html").getElementById("feeds");
    if (!fresh) throw new Error("no feeds in the page");
    const grid = document.getElementById("feeds");
    const selected = currentHeadline();
    const selectedFeed = selected?.closest("section.feed").dataset.feed;
    grid.replaceChildren(...fresh.childNodes);
    grid.querySelectorAll("img.icon").forEach(watchIcon);
    applyLinkTargets();
    renderedList = listURLs(); // the grid now shows the saved list
    // The selection stays on the same headline or, if it has gone, on the
    // first headline of the same source.
    if (selected) {
      const again = grid.querySelector(`a.headline[href="${CSS.escape(selected.getAttribute("href"))}"]`) ||
        grid.querySelector(`section.feed[data-feed="${CSS.escape(selectedFeed)}"] a.headline`);
      again?.focus({ preventScroll: true });
    }
  } catch (err) {
    console.error("refreshFeeds", err);
    notify("danger", "Could not load feeds");
  } finally {
    button.classList.remove("loading");
    refreshing = false;
  }
}

// ---- Keyboard shortcuts -----------------------------------------------------

// The selected headline is simply the focused one, so Enter, Tab and the
// browser's focus ring work as usual.

function visibleHeadlines(scope) {
  return [...scope.querySelectorAll("a.headline")].filter((a) => a.checkVisibility());
}

function currentHeadline() {
  return document.activeElement?.closest("#feeds .item")?.querySelector("a.headline") || null;
}

function selectHeadline(a) {
  if (!a) return;
  a.focus({ preventScroll: true });
  a.scrollIntoView({ block: "nearest" });
}

// moveHeadline goes to the next (+1) or previous (-1) headline on the page.
function moveHeadline(step) {
  const list = visibleHeadlines(document.getElementById("feeds"));
  const i = list.indexOf(currentHeadline());
  selectHeadline(i < 0 ? list[0] : list[Math.min(Math.max(i + step, 0), list.length - 1)]);
}

// edgeHeadline goes to the first or the last headline on the page; going to
// the first also takes the page back to the top, as gg does in vim.
function edgeHeadline(last) {
  const list = visibleHeadlines(document.getElementById("feeds"));
  selectHeadline(last ? list.at(-1) : list[0]);
  if (!last) window.scrollTo({ top: 0 });
}

// moveSection goes to the first headline of the next (+1) or previous (-1)
// source, with the source's title in view.
function moveSection(step) {
  const sections = [...document.querySelectorAll("#feeds section.feed")].filter((s) => visibleHeadlines(s).length);
  const i = sections.indexOf(currentHeadline()?.closest("section.feed"));
  const target = i < 0 ? sections[0] : sections[i + step];
  if (!target) return;
  selectHeadline(visibleHeadlines(target)[0]);
  target.scrollIntoView({ block: "start" });
}

// toggleMore opens or closes the selected source; a headline that closing
// hides hands the selection to the last one still shown.
function toggleMore() {
  const current = currentHeadline();
  const section = current?.closest("section.feed");
  section?.querySelector("button.more")?.click();
  if (current && !current.checkVisibility()) selectHeadline(visibleHeadlines(section).at(-1));
}

function shortcutsOn() {
  return document.querySelector("button[data-pref=shortcuts]")?.getAttribute("aria-checked") === "true";
}

function toggleShortcuts(button) {
  const on = button.getAttribute("aria-checked") !== "true";
  button.setAttribute("aria-checked", on);
  savePref("no_shortcuts", !on);
}

function toggleAge(button) {
  const on = button.getAttribute("aria-checked") !== "true";
  document.documentElement.toggleAttribute("data-no-age", !on);
  button.setAttribute("aria-checked", on);
  savePref("no_age", !on);
}

// "gg" is two presses of g within this many milliseconds.
const SEQUENCE_WAIT = 1000;
let gPressed = 0;

const SHORTCUTS = {
  g: () => {
    if (Date.now() - gPressed < SEQUENCE_WAIT) {
      gPressed = 0;
      edgeHeadline(false);
    } else {
      gPressed = Date.now();
    }
  },
  G: () => edgeHeadline(true),
  j: () => moveHeadline(1),
  k: () => moveHeadline(-1),
  l: () => moveSection(1),
  h: () => moveSection(-1),
  o: () => currentHeadline()?.click(),
  c: () => currentHeadline()?.closest(".item").querySelector("a.comments")?.click(),
  m: toggleMore,
  r: refreshFeeds,
  "?": () => document.getElementById("shortcuts").showModal(),
  Escape: () => {
    if (document.getElementById("edit-toggle").getAttribute("aria-pressed") === "true") setEditing(false);
    else currentHeadline()?.blur();
  },
};

// Shortcuts are single keys: they stay quiet while a modifier is held, while
// the visitor types, while the help is open and when switched off.
document.addEventListener("keydown", (event) => {
  if (event.ctrlKey || event.metaKey || event.altKey || !shortcutsOn()) return;
  if (document.getElementById("shortcuts").open) return;
  const t = event.target;
  if (t?.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(t?.tagName)) return;
  // G is its own key; any other letter counts the same in either case.
  const key = event.key === "G" || event.key.length > 1 ? event.key : event.key.toLowerCase();
  if (key !== "g") gPressed = 0;
  const action = SHORTCUTS[key];
  if (!action) return;
  event.preventDefault();
  action();
});

// ---- Preferences ----------------------------------------------------------

// Each change applies at once and is saved in the "prefs" cookie; the
// server renders the page with it from then on.
function savePref(key, value) {
  const prefs = readCookie("prefs");
  writeCookie("prefs", { ...(prefs && typeof prefs === "object" ? prefs : {}), [key]: value });
}

const COUNT_PREFS = ["collapsed", "expanded"];

const MODE_MEDIA = {
  auto: ["(prefers-color-scheme: dark)", "(prefers-color-scheme: light)"],
  dark: ["all", "not all"],
  light: ["not all", "all"],
};

function applyPref(key, select) {
  const root = document.documentElement;
  switch (key) {
    case "theme_dark":
    case "theme_light": {
      const kind = key.slice("theme_".length);
      const option = select.selectedOptions[0];
      document.getElementById(`theme-${kind}`).href = option.dataset.href;
      document.getElementById(`theme-color-${kind}`).content = option.dataset.bg;
      break;
    }
    case "mode":
      ["dark", "light"].forEach((kind, i) => {
        document.getElementById(`theme-${kind}`).media = MODE_MEDIA[select.value][i];
        document.getElementById(`theme-color-${kind}`).media = MODE_MEDIA[select.value][i];
      });
      break;
    case "font":
      root.dataset.font = select.value;
      break;
    case "size":
      root.dataset.size = select.value;
      break;
  }
}

function toggleSinister(button) {
  const on = button.getAttribute("aria-checked") !== "true";
  document.documentElement.toggleAttribute("data-sinister", on);
  button.setAttribute("aria-checked", on);
  button.setAttribute("aria-label", on ? "Right handed mode" : "Left handed mode");
  button.classList.toggle("flip", on);
  savePref("sinister", on);
}

// ---- Edit mode -----------------------------------------------------------

const editList = document.getElementById("edit-list");
// The list as the page was rendered; leaving edit mode reloads the page only
// when the saved list differs from it.
let renderedList = [];

function listURLs() {
  return [...editList.querySelectorAll(".edit-row")].map((row) => row.dataset.url);
}

// saveFeeds stores the edit list in the feeds cookie. Feeds beyond what
// the cookie can hold are dropped from the end, with a toast.
function saveFeeds() {
  const urls = listURLs();
  const fits = (list) => encodeCookie(list).length <= FEEDS_COOKIE_LIMIT;
  let kept = urls;
  while (kept.length && !fits(kept)) kept = kept.slice(0, -1);
  writeCookie("feeds", kept);
  if (kept.length < urls.length) {
    notify("danger", `Too many feeds to save - only the first ${kept.length} were kept`);
  }
}

function makeRow(feed) {
  const row = document.getElementById("row-template").content.firstElementChild.cloneNode(true);
  row.dataset.url = feed.url;
  row.querySelector(".edit-title").textContent = feed.title || feed.url;
  const img = row.querySelector("img");
  img.src = feed.icon;
  watchIcon(img);
  return row;
}

function setRows(rows) {
  editList.replaceChildren(...rows);
  saveFeeds();
}

// resetFeeds goes back to the default feeds. It asks the server for them: the
// ones in this page may have changed since it was loaded. It leaves no feeds
// cookie, so this browser follows the defaults when they change again.
async function resetFeeds() {
  const button = document.getElementById("reset");
  button.disabled = true;
  spinner(true);
  try {
    const res = await fetch(location.href, { cache: "no-store" });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const fresh = new DOMParser().parseFromString(await res.text(), "text/html").getElementById("default-rows");
    if (!fresh) throw new Error("no default feeds in the page");
    editList.replaceChildren(...fresh.content.children);
    deleteCookie("feeds");
    editList.querySelectorAll("img.icon").forEach(watchIcon);
  } catch (err) {
    console.error("resetFeeds", err);
    notify("danger", "Could not load the default feeds");
  } finally {
    spinner(false);
    button.disabled = false;
  }
}

// checkFeed asks the server to validate and register a feed.
async function checkFeed(url) {
  const res = await fetch("api/feeds?url=" + encodeURIComponent(url), { method: "POST" });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw Object.assign(new Error(body.error || `HTTP ${res.status}`), { status: res.status });
  return body;
}

// addFeed puts a feed at the top of the list; a feed already in the list
// moves to the top.
async function addFeed(url) {
  spinner(true);
  try {
    const feed = await checkFeed(url);
    editList.querySelector(`[data-url="${CSS.escape(feed.url)}"]`)?.remove();
    editList.prepend(makeRow(feed));
    saveFeeds();
    return true;
  } catch (err) {
    console.error("addFeed", err);
    notify("danger", err.status === 429 ? "Too many new feeds right now - try again in a few minutes" : "Bad RSS feed");
    return false;
  } finally {
    spinner(false);
  }
}

function setEditing(on) {
  const toggle = document.getElementById("edit-toggle");
  if (on === (toggle.getAttribute("aria-pressed") === "true")) return;
  toggle.setAttribute("aria-pressed", on);
  document.getElementById("edit").hidden = !on;
  const grid = document.getElementById("feeds");
  grid.hidden = on;
  if (on) return;

  const saved = listURLs();
  if (saved.length === 0) {
    // As on spike.news, an emptied list shows "No feeds yet" until reload.
    grid.replaceChildren(document.getElementById("no-feeds-template").content.cloneNode(true));
  } else if (saved.join("\n") !== renderedList.join("\n")) {
    location.reload();
  }
}

function parseImport(text) {
  const valid = (u) => {
    try {
      return ["http:", "https:"].includes(new URL(u).protocol);
    } catch {
      return false;
    }
  };
  const urls = text.split(/\r?\n/).map((l) => l.trim()).filter((l) => l && !l.startsWith("#")).filter(valid);
  return [...new Set(urls)].slice(0, IMPORT_MAX);
}

async function importFeeds(file) {
  spinner(true);
  try {
    const urls = parseImport(await file.text());
    if (!urls.length) {
      notify("danger", "No feed urls found in that file");
      return;
    }
    const results = [];
    for (let i = 0; i < urls.length; i += IMPORT_BATCH) {
      results.push(...await Promise.allSettled(urls.slice(i, i + IMPORT_BATCH).map(checkFeed)));
    }
    const rows = [];
    const failed = [];
    results.forEach((r, i) => {
      if (r.status === "fulfilled") rows.push(makeRow(r.value));
      else failed.push(urls[i]);
    });
    if (failed.length) console.error("importFeeds could not add", failed);
    if (!rows.length) {
      notify("danger", "None of those feeds could be read");
      return;
    }
    setRows(rows);
    notify("success", `Imported ${rows.length} feeds`);
    if (failed.length) {
      const hosts = failed.map((u) => new URL(u).hostname);
      const more = hosts.length - 3;
      notify("danger", `Could not add ${hosts.slice(0, 3).join(", ")}${more > 0 ? ` +${more} more` : ""}`);
    }
  } catch (err) {
    console.error("importFeeds", err);
    notify("danger", "Could not import that file");
  } finally {
    spinner(false);
  }
}

function exportFeeds() {
  const urls = listURLs();
  if (!urls.length) {
    notify("danger", "No feeds to export");
    return;
  }
  const blob = new Blob([urls.join("\n") + "\n"], { type: "text/plain" });
  const href = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = href;
  a.download = EXPORT_FILE;
  a.click();
  URL.revokeObjectURL(href);
}

async function searchFeeds(query) {
  const results = document.getElementById("search-results");
  spinner(true);
  try {
    const res = await fetch("api/search?q=" + encodeURIComponent(query));
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const found = await res.json();
    results.replaceChildren(...found.map((f) => {
      const button = document.createElement("button");
      button.type = "button";
      button.className = "result";
      const title = document.createElement("span");
      title.className = "result-title";
      title.textContent = f.title;
      const desc = document.createElement("span");
      desc.className = "result-desc";
      desc.textContent = f.description;
      button.append(title, desc);
      button.addEventListener("click", () => addFeed(f.url));
      return button;
    }));
  } catch (err) {
    console.error("searchFeeds", err);
    results.replaceChildren();
    notify("danger", "Feed search failed");
  } finally {
    spinner(false);
  }
}

// A form's submit button is enabled only while its input has a value.
function wireForm(form, onSubmit) {
  if (!form) return;
  const input = form.querySelector("input");
  const button = form.querySelector("button");
  input.addEventListener("input", () => { button.disabled = !input.value; });
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (await onSubmit(input.value) === true) {
      input.value = "";
      button.disabled = true;
    }
  });
}

document.addEventListener("DOMContentLoaded", () => {
  document.querySelectorAll("img.icon").forEach(watchIcon);
  renderedList = listURLs();
  applyLinkTargets();
  document.getElementById("refresh").addEventListener("click", refreshFeeds);

  const toggle = document.getElementById("edit-toggle");
  toggle.addEventListener("click", () => setEditing(toggle.getAttribute("aria-pressed") !== "true"));
  document.querySelectorAll("[data-leave-edit]").forEach((b) => b.addEventListener("click", () => setEditing(false)));

  wireForm(document.getElementById("add-form"), addFeed);
  wireForm(document.getElementById("search-form"), searchFeeds);

  editList.addEventListener("click", (event) => {
    const remove = event.target.closest(".remove");
    if (!remove) return;
    const url = remove.closest(".edit-row").dataset.url;
    remove.closest(".edit-row").remove();
    saveFeeds();
    for (const name of ["expanded", "folded"]) {
      const list = readCookie(name);
      if (Array.isArray(list) && list.includes(url)) {
        writeCookie(name, list.filter((u) => u !== url));
      }
    }
  });

  document.getElementById("reset").addEventListener("click", resetFeeds);

  document.querySelectorAll("select[data-pref]").forEach((select) => {
    select.addEventListener("change", () => {
      const key = select.dataset.pref;
      applyPref(key, select);
      // The headline counts are numbers, and the server renders them:
      // reload the sources to show the new count.
      if (COUNT_PREFS.includes(key)) {
        savePref(key, Number(select.value));
        refreshFeeds();
      } else {
        savePref(key, select.value);
      }
    });
  });
  document.querySelector("button[data-pref=sinister]").addEventListener("click", (e) => toggleSinister(e.currentTarget));
  document.querySelector("button[data-pref=shortcuts]").addEventListener("click", (e) => toggleShortcuts(e.currentTarget));
  document.querySelector("button[data-pref=age]").addEventListener("click", (e) => toggleAge(e.currentTarget));

  document.getElementById("export").addEventListener("click", exportFeeds);
  const file = document.getElementById("import-file");
  document.getElementById("import").addEventListener("click", () => file.click());
  file.addEventListener("change", async () => {
    if (file.files[0]) await importFeeds(file.files[0]);
    file.value = "";
  });

  if (window.Sortable) {
    Sortable.create(editList, {
      animation: 200,
      delay: 200,
      delayOnTouchOnly: true,
      ghostClass: "ghost",
      onEnd: saveFeeds,
    });
  }
});
