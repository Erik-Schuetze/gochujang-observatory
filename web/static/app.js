/* Theme toggle. No framework, no tracking, no background polling. */
(function () {
  var root = document.documentElement;
  var button = document.querySelector("[data-theme-toggle]");
  if (!button) return;

  function effectiveTheme() {
    var explicit = root.getAttribute("data-theme");
    if (explicit === "light" || explicit === "dark") return explicit;
    return window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  }

  function updateToggle() {
    var dark = effectiveTheme() === "dark";
    button.textContent = dark ? "light" : "dark";
    button.setAttribute("aria-pressed", dark ? "true" : "false");
    button.setAttribute("aria-label", dark ? "Switch to light theme" : "Switch to dark theme");
  }

  updateToggle();
  button.addEventListener("click", function () {
    var next = effectiveTheme() === "dark" ? "light" : "dark";
    root.setAttribute("data-theme", next);
    try { window.localStorage.setItem("gochujang-theme", next); } catch (e) { /* private mode */ }
    updateToggle();
    if (window.gochuApplyThemeColor) window.gochuApplyThemeColor();
  });
})();
