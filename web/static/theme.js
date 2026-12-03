/* Apply a stored or explicitly requested theme before first paint. */
(function () {
  try {
    var q = new URLSearchParams(window.location.search).get("theme");
    var stored = window.localStorage.getItem("gochu-theme");
    var theme = (q === "light" || q === "dark") ? q : (stored === "light" || stored === "dark" ? stored : "");
    if (theme) document.documentElement.setAttribute("data-theme", theme);
  } catch (e) {
    /* no-op: the CSS prefers-color-scheme default remains */
  }
})();
