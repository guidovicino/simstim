// simstim client script: small enhancements on top of the server-rendered
// page. Plain JavaScript, no build step.
"use strict";

// Cookies hold URI-encoded JSON, kept for 400 days like spike.news.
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

function writeCookie(name, value) {
  const secure = location.protocol === "https:" ? "; secure" : "";
  document.cookie = `${name}=${encodeURIComponent(JSON.stringify(value))}; max-age=34560000; samesite=lax${secure}`;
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

// A feed whose favicon fails to load shows the simstim logo instead.
document.addEventListener("DOMContentLoaded", () => {
  for (const img of document.querySelectorAll("img.icon")) {
    const fallback = () => { img.src = "static/logo.svg"; };
    if (img.complete && img.naturalWidth === 0) {
      fallback();
    } else {
      img.addEventListener("error", fallback, { once: true });
    }
  }
});
