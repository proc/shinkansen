'use strict';
// Loaded in <head>, before the page is first drawn, so a saved theme is on
// from the first paint (app.js runs at the end of <body>, too late for
// that). A file of its own because the page's CSP allows no inline script.
// app.js owns the rest: the list of themes, the picker, later changes.
(() => {
  let t = null;
  try { t = localStorage.getItem('theme'); } catch { /* storage blocked: the default */ }
  if (t === 'auto') t = window.matchMedia('(prefers-color-scheme: light)').matches ? 'daylight' : 'midnight';
  // An id app.css does not know matches no theme block, which leaves the default.
  if (t && /^[a-z-]+$/.test(t)) document.documentElement.dataset.theme = t;
})();
