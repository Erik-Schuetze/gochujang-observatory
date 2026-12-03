/* Theme toggle and a deliberately quiet live-status poll. No framework, no tracking. */
(function () {
  var root = document.documentElement;
  var button = document.querySelector("[data-theme-toggle]");

  function effectiveTheme() {
    var explicit = root.getAttribute("data-theme");
    if (explicit === "light" || explicit === "dark") return explicit;
    return window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  }

  function updateToggle() {
    if (!button) return;
    var dark = effectiveTheme() === "dark";
    button.textContent = dark ? "light" : "dark";
    button.setAttribute("aria-pressed", dark ? "true" : "false");
    button.setAttribute("aria-label", dark ? "Switch to light theme" : "Switch to dark theme");
  }

  if (button) {
    updateToggle();
    button.addEventListener("click", function () {
      var next = effectiveTheme() === "dark" ? "light" : "dark";
      root.setAttribute("data-theme", next);
      try { window.localStorage.setItem("gochu-theme", next); } catch (e) { /* private mode */ }
      updateToggle();
    });
  }

  var live = document.querySelector("[data-live]");
  if (!live) return;

  var initialRaw = live.getAttribute("data-latest") || "";
  var initialSet = new Set(initialRaw.split(/[,\s]+/).filter(Boolean));
  var timer = null;
  var failures = 0;
  var notice = live.parentElement ? live.parentElement.querySelector("[data-live-notice]") : null;

  function setText(selector, value) {
    if (!value) return;
    var el = live.querySelector(selector);
    if (el) el.textContent = value;
  }

  async function poll() {
    if (document.hidden) return;
    try {
      var res = await fetch("/api/live", { headers: { Accept: "application/json" }, cache: "no-store" });
      if (!res.ok) throw new Error("status " + res.status);
      var d = await res.json();
      failures = 0;
      live.className = "ops ops-" + (d.state || "idle");
      setText("[data-live-label]", d.label);
      setText("[data-live-detail]", d.detail);
      var newIds = (d.latest_ids || []).filter(function (id) { return !initialSet.has(id); });
      if (notice && newIds.length) notice.hidden = false;
    } catch (e) {
      failures++;
      live.className = "ops ops-unreachable";
      setText("[data-live-label]", "Connection lost");
      setText("[data-live-detail]", "Showing the last successful view; current activity is unknown.");
    }
    var delay = Math.min(120000, 20000 * Math.pow(1.5, failures));
    timer = window.setTimeout(poll, delay);
  }

  poll();
  document.addEventListener("visibilitychange", function () {
    if (!document.hidden) {
      window.clearTimeout(timer);
      poll();
    }
  });
})();
