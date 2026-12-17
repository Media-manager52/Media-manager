// Applies the saved theme and design before first paint, so the page never flashes.
try {
  var t = localStorage.getItem("mm-theme")
  if (t === "light" || t === "dark") document.documentElement.dataset.theme = t
  var d = localStorage.getItem("mm-design")
  if (d === "nordisk" || d === "biograf" || d === "redaktionelt") document.documentElement.dataset.design = d
  else document.documentElement.dataset.design = "nordisk"
} catch (e) { /* storage blocked: follow the system theme */ }
