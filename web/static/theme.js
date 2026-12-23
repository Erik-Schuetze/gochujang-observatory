/* Apply a stored or explicitly requested theme before first paint, and keep
   the browser theme-color in step with the effective theme. */
(function () {
  function applyThemeColor() {
    var explicit = document.documentElement.getAttribute("data-theme");
    var dark = explicit === "dark" ||
      (explicit !== "light" && window.matchMedia &&
        window.matchMedia("(prefers-color-scheme: dark)").matches);
    var meta = document.querySelector("meta[data-theme-color]");
    if (meta) meta.setAttribute("content", dark ? "#171815" : "#F5F3ED");
  }

  try {
    var q = new URLSearchParams(window.location.search).get("theme");
    var stored = window.localStorage.getItem("gochujang-theme");
    var theme = (q === "light" || q === "dark") ? q : (stored === "light" || stored === "dark" ? stored : "");
    if (theme) document.documentElement.setAttribute("data-theme", theme);
  } catch (e) {
    /* no-op: the CSS prefers-color-scheme default remains */
  }

  applyThemeColor();
  window.gochuApplyThemeColor = applyThemeColor;

  if (window.matchMedia) {
    var mq = window.matchMedia("(prefers-color-scheme: dark)");
    if (mq.addEventListener) mq.addEventListener("change", applyThemeColor);
    else if (mq.addListener) mq.addListener(applyThemeColor);
  }
})();
