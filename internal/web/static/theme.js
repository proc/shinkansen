'use strict';
// Loaded in <head>, before the page is first drawn, so the saved theme is on
// from the first paint (app.js runs at the end of <body>, too late for
// that). A file of its own because the page's CSP allows no inline script.
// It puts the choice on <html>; app.js has the list of themes, the picker
// and the editor, and calls back into Theme for the rest.
//
// The choice is per browser, in localStorage:
//   theme        a theme's id (its colours are in app.css), 'auto' to follow
//                the system between the two defaults, or 'custom'
//   themeCustom  the custom theme, as JSON: {base, vars, board}: the theme it
//                starts from, the colours changed ({"--accent": "#rrggbb"})
//                and a board style ('' for the base theme's own)
const Theme = (() => {
  // The colours a custom theme may change.
  const VARS = ['--bg', '--panel', '--panel2', '--line', '--text', '--muted', '--accent', '--green', '--red', '--yellow',
    '--sq-light', '--sq-dark', '--hl-light', '--hl-dark'];
  const sysLight = window.matchMedia('(prefers-color-scheme: light)');
  const get = (k) => { try { return localStorage.getItem(k); } catch { return null; } }; // storage blocked: the defaults
  const isId = (t) => typeof t === 'string' && /^[a-z-]+$/.test(t);
  // Relative luminance of #rrggbb, 0 (black) to 1 (white).
  const lum = (hex) => {
    const n = parseInt(hex.slice(1), 16);
    const f = (v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; };
    return 0.2126 * f(n >> 16) + 0.7152 * f((n >> 8) & 255) + 0.0722 * f(n & 255);
  };

  // An id app.css does not know matches no theme block, which leaves the default.
  const pref = () => { const p = get('theme'); return isId(p) ? p : 'midnight'; };

  // The saved custom theme, with anything malformed dropped.
  function custom() {
    const out = { base: 'midnight', vars: {}, board: '' };
    let c = null;
    try { c = JSON.parse(get('themeCustom')); } catch { /* none, or not JSON */ }
    if (!c || typeof c !== 'object') return out;
    if (isId(c.base) && c.base !== 'custom' && c.base !== 'auto') out.base = c.base;
    if (isId(c.board)) out.board = c.board;
    for (const v of VARS) if (c.vars && /^#[0-9a-f]{6}$/i.test(c.vars[v])) out.vars[v] = c.vars[v];
    return out;
  }

  // paint puts a custom theme's changes on el (whose data-theme is its base),
  // or with no c takes them off again.
  function paint(el, c) {
    for (const v of VARS) el.style.removeProperty(v);
    el.style.removeProperty('--on-accent');
    el.style.removeProperty('color-scheme');
    delete el.dataset.bstyle;
    if (!c) return;
    for (const v of Object.keys(c.vars)) el.style.setProperty(v, c.vars[v]);
    // What follows from the colours: text on the accent, and light or dark
    // form controls and scrollbars.
    if (c.vars['--accent']) el.style.setProperty('--on-accent', lum(c.vars['--accent']) > 0.2 ? '#0b0d12' : '#ffffff');
    if (c.vars['--bg']) el.style.setProperty('color-scheme', lum(c.vars['--bg']) > 0.4 ? 'light' : 'dark');
    if (c.board) el.dataset.bstyle = c.board;
  }

  function apply() {
    const root = document.documentElement, p = pref();
    const c = p === 'custom' ? custom() : null;
    root.dataset.theme = c ? c.base : p === 'auto' ? (sysLight.matches ? 'daylight' : 'midnight') : p;
    paint(root, c);
  }

  apply();
  return { VARS, sysLight, pref, custom, paint, apply };
})();
