// xlx-observatory: local times, running durations, and live updates.
"use strict";

(function () {
  const pad = (n) => String(n).padStart(2, "0");

  // Times arrive as UTC; show them in the visitor's time zone.
  function localTimes(root) {
    for (const el of root.querySelectorAll("time[data-local]")) {
      const d = new Date(el.getAttribute("datetime"));
      if (isNaN(d)) continue;
      el.textContent = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
      el.title = d.toString();
    }
  }

  // The browser's time zone abbreviation (EST, CET), or a GMT offset
  // where the locale has no abbreviation for it.
  const zoneAbbr = (() => {
    try {
      const part = new Intl.DateTimeFormat(undefined, { timeZoneName: "short" })
        .formatToParts(new Date()).find((p) => p.type === "timeZoneName");
      if (part) return part.value;
    } catch (e) { /* old browser */ }
    const off = -new Date().getTimezoneOffset();
    return `UTC${off >= 0 ? "+" : "−"}${pad(Math.floor(Math.abs(off) / 60))}:${pad(Math.abs(off) % 60)}`;
  })();

  // Label time columns with the zone they're shown in.
  function zoneHints(root) {
    for (const el of root.querySelectorAll("[data-tz]")) {
      if (el.matches("td")) el.setAttribute("data-tz", zoneAbbr);
      else el.textContent = zoneAbbr;
    }
  }

  // Light and dark. The page follows the browser's setting until the
  // visitor picks the other one with the header button; picking the
  // browser's own setting again goes back to following it. The <head>
  // sets data-pw-theme before the first paint, so there's no flash.
  const systemDark = window.matchMedia("(prefers-color-scheme: dark)");
  const systemTheme = () => (systemDark.matches ? "dark" : "light");

  function savedTheme() {
    try {
      const t = localStorage.getItem("theme");
      return t === "light" || t === "dark" ? t : null;
    } catch (e) { return null; }
  }

  function applyTheme() {
    document.documentElement.dataset.pwTheme = savedTheme() || systemTheme();
  }

  function toggleTheme() {
    const next = document.documentElement.dataset.pwTheme === "dark" ? "light" : "dark";
    try {
      if (next === systemTheme()) localStorage.removeItem("theme");
      else localStorage.setItem("theme", next);
    } catch (e) { /* storage blocked: this page only */ }
    document.documentElement.dataset.pwTheme = next;
  }

  // The button is replaced on every live update, so listen on the document.
  document.addEventListener("click", (e) => {
    if (e.target.closest && e.target.closest(".theme-toggle")) toggleTheme();
  });
  systemDark.addEventListener("change", applyTheme);

  function showToggle(root) {
    for (const b of root.querySelectorAll(".theme-toggle")) b.hidden = false;
  }

  function durations(root) {
    const now = Date.now();
    for (const el of root.querySelectorAll("[data-since]")) {
      const t = Date.parse(el.getAttribute("data-since"));
      if (isNaN(t)) continue;
      let s = Math.max(0, Math.floor((now - t) / 1000));
      const d = Math.floor(s / 86400);
      s %= 86400;
      el.textContent = `${d}d ${pad(Math.floor(s / 3600))}:${pad(Math.floor(s / 60) % 60)}:${pad(s % 60)}`;
    }
  }

  // Say where the times come from.
  function timeZoneNote() {
    const el = document.getElementById("tz");
    if (!el) return;
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    const off = -new Date().getTimezoneOffset();
    const sign = off >= 0 ? "+" : "−";
    const utc = `UTC${sign}${pad(Math.floor(Math.abs(off) / 60))}:${pad(Math.abs(off) % 60)}`;
    el.textContent = `Times are shown in your browser's time zone: ${zone ? zone + ", " : ""}${utc}.`;
  }

  // Live updates: the server says when something changed, and the page
  // fetches itself again and swaps in the new content. Updates wait while
  // someone is typing in a filter box.
  let pending = false, busy = false, timer = 0;

  function typing() {
    const a = document.activeElement;
    return a && a.matches && a.matches(".filters input");
  }

  async function refresh() {
    if (typing()) { pending = true; return; }
    if (busy) { pending = true; return; }
    busy = true; pending = false;
    try {
      const res = await fetch(location.href, { headers: { "Accept": "text/html" }, cache: "no-store" });
      if (!res.ok) return;
      const doc = new DOMParser().parseFromString(await res.text(), "text/html");
      const fresh = doc.getElementById("app");
      const app = document.getElementById("app");
      if (!fresh || !app) return;
      app.replaceWith(fresh);
      document.title = doc.title;
      localTimes(fresh);
      zoneHints(fresh);
      showToggle(fresh);
      durations(fresh);
    } catch (e) {
      // network hiccup: the next event or the fallback timer tries again
    } finally {
      busy = false;
      if (pending) schedule();
    }
  }

  function schedule() {
    clearTimeout(timer);
    timer = setTimeout(refresh, 250);
  }

  document.addEventListener("focusout", (e) => {
    if (pending && e.target.matches && e.target.matches(".filters input")) setTimeout(() => { if (!typing()) schedule(); }, 0);
  });

  function connect() {
    if (!window.EventSource) {
      setInterval(refresh, 10000);
      return;
    }
    const es = new EventSource("events");
    es.addEventListener("update", schedule);
    es.addEventListener("onair", schedule);
    // After a dropped connection, catch up on anything missed.
    let wasDown = false;
    es.onerror = () => { wasDown = true; };
    es.onopen = () => { if (wasDown) { wasDown = false; schedule(); } };
  }

  // Pages left open in the background can wait; catch up on return.
  document.addEventListener("visibilitychange", () => { if (!document.hidden) schedule(); });

  function start() {
    localTimes(document);
    zoneHints(document);
    showToggle(document);
    applyTheme();
    durations(document);
    timeZoneNote();
    setInterval(() => durations(document), 1000);
    // A slow safety net in case an event was lost on the way.
    setInterval(() => { if (!document.hidden) schedule(); }, 60000);
    connect();
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", start);
  else start();
})();
