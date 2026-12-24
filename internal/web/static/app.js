'use strict';
// Shinkansen control panel. Plain JS, no build step.

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];
const esc = (v) => String(v ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

// A player's title, with a space after it; BOT in lichess's purple.
const titleHTML = (t) => (t ? `<span class="title${t === 'BOT' ? ' bot' : ''}">${esc(t)}</span> ` : '');
const siteOf = (b) => (b?.url || 'https://lichess.org/').replace(/\/$/, '');
// playerHTML is a player's name as a link to their profile on b's site, with
// a card on hover (see "player card"). Names that are no account ("AI level
// 5") stay plain text.
function playerHTML(b, title, name) {
  const label = `${titleHTML(title)}<span class="pname">${esc(name)}</span>`;
  if (!b || !/^[\w-]{2,30}$/.test(name || '')) return label;
  return `<a class="player" href="${esc(siteOf(b))}/@/${esc(name)}" target="_blank" rel="noopener" data-player="${esc(name)}" data-pbot="${esc(b.id)}">${label}</a>`;
}
// The same for names that come with the title in front ("BOT name").
function fullNameHTML(b, full) {
  const m = /^([A-Z]{2,3}) ([\w-]+)$/.exec(full || '');
  return m ? playerHTML(b, m[1], m[2]) : playerHTML(b, '', full);
}

// ---------- icons ----------
// Inline SVG icons drawn on Lucide's 24px grid (lucide.dev, ISC licence):
// 2px round strokes in currentColor, so they follow the text colour of the
// control they sit in.
const ICONS = {
  bell: '<path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.94 1.94 0 0 0 3.4 0"/>',
  volume: '<path d="M11 4.7a.7.7 0 0 0-1.2-.5L6.4 7.6A1.4 1.4 0 0 1 5.4 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.4a1.4 1.4 0 0 1 1 .4l3.4 3.4a.7.7 0 0 0 1.2-.5z"/><path d="M16 9a5 5 0 0 1 0 6"/><path d="M19.4 18.4a9 9 0 0 0 0-12.8"/>',
  'volume-x': '<path d="M11 4.7a.7.7 0 0 0-1.2-.5L6.4 7.6A1.4 1.4 0 0 1 5.4 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.4a1.4 1.4 0 0 1 1 .4l3.4 3.4a.7.7 0 0 0 1.2-.5z"/><line x1="22" x2="16" y1="9" y2="15"/><line x1="16" x2="22" y1="9" y2="15"/>',
  'bell-off': '<path d="M8.7 3A6 6 0 0 1 18 8a21.3 21.3 0 0 0 .6 5"/><path d="M17 17H3s3-2 3-9a4.67 4.67 0 0 1 .3-1.7"/><path d="M10.3 21a1.94 1.94 0 0 0 3.4 0"/><path d="m2 2 20 20"/>',
  plus: '<path d="M5 12h14"/><path d="M12 5v14"/>',
  copy: '<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>',
  play: '<polygon points="6 3 20 12 6 21 6 3"/>',
  square: '<rect x="5" y="5" width="14" height="14" rx="2" fill="currentColor"/>',
  stop: '<circle cx="12" cy="12" r="10"/><rect x="9" y="9" width="6" height="6" rx="1" fill="currentColor"/>',
  power: '<path d="M12 2v10"/><path d="M18.4 6.6a9 9 0 1 1-12.77.04"/>',
  x: '<path d="M18 6 6 18"/><path d="m6 6 12 12"/>',
  check: '<path d="M20 6 9 17l-5-5"/>',
  send: '<path d="M14.536 21.686a.5.5 0 0 0 .937-.024l6.5-19a.496.496 0 0 0-.635-.635l-19 6.5a.5.5 0 0 0-.024.937l7.93 3.18a2 2 0 0 1 1.112 1.11z"/><path d="m21.854 2.147-10.94 10.939"/>',
  flag: '<path d="M4 15s1-1 4-1 5 2 8 2 4-1 4-1V3s-1 1-4 1-5-2-8-2-4 1-4 1z"/><line x1="4" x2="4" y1="22" y2="15"/>',
  ban: '<circle cx="12" cy="12" r="10"/><path d="m4.9 4.9 14.2 14.2"/>',
  save: '<path d="M15.2 3a2 2 0 0 1 1.4.6l3.8 3.8a2 2 0 0 1 .6 1.4V19a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z"/><path d="M17 21v-7a1 1 0 0 0-1-1H8a1 1 0 0 0-1 1v7"/><path d="M7 3v4a1 1 0 0 0 1 1h7"/>',
  undo: '<path d="M9 14 4 9l5-5"/><path d="M4 9h10.5a5.5 5.5 0 0 1 5.5 5.5a5.5 5.5 0 0 1-5.5 5.5H11"/>',
  refresh: '<path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/><path d="M8 16H3v5"/>',
  'rotate-ccw': '<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/>',
  'rotate-cw': '<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>',
  loader: '<path d="M21 12a9 9 0 1 1-6.219-8.56"/>',
  'folder-open': '<path d="m6 14 1.5-2.9A2 2 0 0 1 9.24 10H20a2 2 0 0 1 1.94 2.5l-1.54 6a2 2 0 0 1-1.95 1.5H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H18a2 2 0 0 1 2 2v2"/>',
  home: '<path d="M15 21v-8a1 1 0 0 0-1-1h-4a1 1 0 0 0-1 1v8"/><path d="M3 10a2 2 0 0 1 .709-1.528l7-5.999a2 2 0 0 1 2.582 0l7 5.999A2 2 0 0 1 21 10v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  folder: '<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>',
  file: '<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/>',
  'file-code': '<path d="M10 12.5 8 15l2 2.5"/><path d="m14 12.5 2 2.5-2 2.5"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7z"/>',
  terminal: '<path d="m7 11 2-2-2-2"/><path d="M11 13h4"/><rect width="18" height="18" x="3" y="3" rx="2" ry="2"/>',
  'parent-dir': '<polyline points="14 9 9 4 4 9"/><path d="M20 20h-7a4 4 0 0 1-4-4V4"/>',
  settings: '<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>',
  server: '<rect width="20" height="8" x="2" y="2" rx="2" ry="2"/><rect width="20" height="8" x="2" y="14" rx="2" ry="2"/><line x1="6" x2="6.01" y1="6" y2="6"/><line x1="6" x2="6.01" y1="18" y2="18"/>',
  key: '<path d="M2.586 17.414A2 2 0 0 0 2 18.828V21a1 1 0 0 0 1 1h3a1 1 0 0 0 1-1v-1a1 1 0 0 1 1-1h1a1 1 0 0 0 1-1v-1a1 1 0 0 1 1-1h.172a2 2 0 0 0 1.414-.586l.814-.814a6.5 6.5 0 1 0-4-4z"/><circle cx="16.5" cy="7.5" r=".5" fill="currentColor"/>',
  'log-out': '<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" x2="9" y1="12" y2="12"/>',
  'log-in': '<path d="M15 3h4a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-4"/><polyline points="10 17 15 12 10 7"/><line x1="15" x2="3" y1="12" y2="12"/>',
  'chevron-down': '<path d="m6 9 6 6 6-6"/>',
  'chevron-right': '<path d="m9 18 6-6-6-6"/>',
  'chevron-left': '<path d="m15 18-6-6 6-6"/>',
  'skip-back': '<polygon points="19 20 9 12 19 4 19 20"/><line x1="5" x2="5" y1="19" y2="5"/>',
  'skip-forward': '<polygon points="5 4 15 12 5 20 5 4"/><line x1="19" x2="19" y1="5" y2="19"/>',
  menu: '<path d="M4 6h16"/><path d="M4 12h16"/><path d="M4 18h16"/>',
  calendar: '<path d="M8 2v4"/><path d="M16 2v4"/><rect width="18" height="18" x="3" y="4" rx="2"/><path d="M3 10h18"/>',
  pencil: '<path d="M21.2 6.8a1 1 0 0 0-4-4L3.8 16.2a2 2 0 0 0-.5.8l-1.3 4.4a.5.5 0 0 0 .6.6L7 20.7a2 2 0 0 0 .8-.5z"/><path d="m15 5 4 4"/>',
  chart: '<path d="M3 3v16a2 2 0 0 0 2 2h16"/><path d="M18 17V9"/><path d="M13 17V5"/><path d="M8 17v-3"/>',
  search: '<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>',
  user: '<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>',
  message: '<path d="M7.9 20A9 9 0 1 0 4 16.1L2 22Z"/>',
  bullet: '<path d="M13 2 3 14h9l-1 8 10-12h-9z"/>',
  blitz: '<path d="M8.5 14.5A2.5 2.5 0 0 0 11 12c0-1.38-.5-2-1-3-1.07-2.14-.22-4.05 2-6 .5 2.5 2 4.9 4 6.5s3 3.5 3 5.5a7 7 0 1 1-14 0c0-1.15.43-2.29 1-3a2.5 2.5 0 0 0 2.5 2.5z"/>',
  rapid: '<path d="M13 16a3 3 0 0 1 2.24 5"/><path d="M18 12h.01"/><path d="M18 21h-8a4 4 0 0 1-4-4 7 7 0 0 1 7-7h.2L9.6 6.4a1 1 0 1 1 2.8-2.8L15.8 7h.2c3.3 0 6 2.7 6 6v1a2 2 0 0 1-2 2h-1a3 3 0 0 0-3 3"/><path d="M20 8.54V4a2 2 0 1 0-4 0v3"/><path d="M7.61 12.52a3 3 0 1 0-1.6 4.3"/>',
  classical: '<path d="m12 10 2 4v3a1 1 0 0 0 1 1h2a1 1 0 0 0 1-1v-3a8 8 0 1 0-16 0v3a1 1 0 0 0 1 1h2a1 1 0 0 0 1-1v-3l2-4z"/><path d="M4.82 7.9 8 10"/><path d="M15.18 7.9 12 10"/><path d="M16.93 10H20a2 2 0 0 1 0 4H2"/>',
  dice: '<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M8 8h.01M16 8h.01M8 12h.01M16 12h.01M8 16h.01M16 16h.01"/>',
  tv: '<rect width="20" height="15" x="2" y="7" rx="2" ry="2"/><polyline points="17 2 12 7 7 2"/>',
  dashboard: '<rect width="7" height="9" x="3" y="3" rx="1"/><rect width="7" height="5" x="14" y="3" rx="1"/><rect width="7" height="9" x="14" y="12" rx="1"/><rect width="7" height="5" x="3" y="16" rx="1"/>',
  history: '<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/><path d="M12 7v5l4 2"/>',
  activity: '<path d="M22 12h-2.48a2 2 0 0 0-1.93 1.46l-2.35 8.36a.25.25 0 0 1-.48 0L9.24 2.18a.25.25 0 0 0-.48 0l-2.35 8.36A2 2 0 0 1 4.49 12H2"/>',
  palette: '<circle cx="13.5" cy="6.5" r=".5" fill="currentColor"/><circle cx="17.5" cy="10.5" r=".5" fill="currentColor"/><circle cx="8.5" cy="7.5" r=".5" fill="currentColor"/><circle cx="6.5" cy="12.5" r=".5" fill="currentColor"/><path d="M12 2C6.5 2 2 6.5 2 12s4.5 10 10 10c.926 0 1.648-.746 1.648-1.688 0-.437-.18-.835-.437-1.125-.29-.289-.438-.652-.438-1.125a1.64 1.64 0 0 1 1.668-1.668h1.996c3.051 0 5.555-2.503 5.555-5.554C21.965 6.012 17.461 2 12 2z"/>',
  gauge: '<path d="m12 14 4-4"/><path d="M3.34 19a10 10 0 1 1 17.32 0"/>',
  cpu: '<rect width="16" height="16" x="4" y="4" rx="2"/><rect width="6" height="6" x="9" y="9" rx="1"/><path d="M15 2v2"/><path d="M15 20v2"/><path d="M2 15h2"/><path d="M2 9h2"/><path d="M20 15h2"/><path d="M20 9h2"/><path d="M9 2v2"/><path d="M9 20v2"/>',
  scale: '<path d="m16 16 3-8 3 8c-.87.65-1.92 1-3 1s-2.13-.35-3-1Z"/><path d="m2 16 3-8 3 8c-.87.65-1.92 1-3 1s-2.13-.35-3-1Z"/><path d="M7 21h10"/><path d="M12 3v18"/><path d="M3 7h2c2 0 5-1 7-2 2 1 5 2 7 2h2"/>',
  swords: '<polyline points="14.5 17.5 3 6 3 3 6 3 17.5 14.5"/><line x1="13" x2="19" y1="19" y2="13"/><line x1="16" x2="20" y1="16" y2="20"/><line x1="19" x2="21" y1="21" y2="19"/><polyline points="14.5 6.5 18 3 21 3 21 6 17.5 9.5"/><line x1="5" x2="9" y1="14" y2="18"/><line x1="7" x2="4" y1="17" y2="20"/><line x1="3" x2="5" y1="19" y2="21"/>',
  shuffle: '<path d="m18 14 4 4-4 4"/><path d="m18 2 4 4-4 4"/><path d="M2 18h1.973a4 4 0 0 0 3.3-1.7l5.454-7.6a4 4 0 0 1 3.3-1.7H22"/><path d="M2 6h1.972a4 4 0 0 1 3.6 2.2"/><path d="M22 18h-6.041a4 4 0 0 1-3.3-1.8l-.359-.45"/>',
  flask: '<path d="M14 2v6a2 2 0 0 0 .245.96l5.51 10.08A2 2 0 0 1 18 22H6a2 2 0 0 1-1.755-2.96l5.51-10.08A2 2 0 0 0 10 8V2"/><path d="M6.453 15h11.094"/><path d="M8.5 2h7"/>',
  'shield-check': '<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/><path d="m9 12 2 2 4-4"/>',
  'user-check': '<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><polyline points="16 11 18 13 22 9"/>',
  bot: '<path d="M12 8V4H8"/><rect width="16" height="12" x="4" y="8" rx="2"/><path d="M2 14h2"/><path d="M20 14h2"/><path d="M15 13v2"/><path d="M9 13v2"/>',
  trash: '<path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/><line x1="10" x2="10" y1="11" y2="17"/><line x1="14" x2="14" y1="11" y2="17"/>',
  maximize: '<path d="M8 3H5a2 2 0 0 0-2 2v3"/><path d="M21 8V5a2 2 0 0 0-2-2h-3"/><path d="M3 16v3a2 2 0 0 0 2 2h3"/><path d="M16 21h3a2 2 0 0 0 2-2v-3"/>',
  flag: '<path d="M4 15s1-1 4-1 5 2 8 2 4-1 4-1V3s-1 1-4 1-5-2-8-2-4 1-4 1z"/><line x1="4" x2="4" y1="22" y2="15"/>',
  download: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" x2="12" y1="15" y2="3"/>',
  eye: '<path d="M2 12s3-7 10-7 10 7 10 7-3 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="3"/>',
  minimize: '<path d="M8 3v3a2 2 0 0 1-2 2H3"/><path d="M21 8h-3a2 2 0 0 1-2-2V3"/><path d="M3 16h3a2 2 0 0 1 2 2v3"/><path d="M16 21v-3a2 2 0 0 1 2-2h3"/>',
};
const ic = (name, cls = '') => `<svg class="i${cls ? ` ${cls}` : ''}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false">${ICONS[name] || ''}</svg>`;
const spinner = () => ic('loader', 'spin');

// Finger input: no keyboard popping up by itself when a dialog opens.
const isTouch = () => window.matchMedia('(pointer: coarse)').matches;

// ---------- themes ----------
// The colours of each theme are in app.css ([data-theme="…"]); this is the
// list for the picker. The choice is per browser (localStorage): a theme's
// id, or 'auto' to follow the system between the two defaults.
const THEMES = [
  ['midnight', 'Midnight'], ['graphite', 'Graphite'], ['oled', 'Pitch black'], ['nord', 'Nord'],
  ['dracula', 'Dracula'], ['tokyo-night', 'Tokyo Night'], ['mocha', 'Catppuccin Mocha'], ['gruvbox', 'Gruvbox'],
  ['solarized', 'Solarized'], ['rose-pine', 'Rosé Pine'], ['hayabusa', 'Hayabusa'], ['dr-yellow', 'Doctor Yellow'],
  ['ember', 'Ember'], ['forest', 'Forest'], ['neon', 'Neon'],
  ['daylight', 'Daylight', 'light'], ['latte', 'Catppuccin Latte', 'light'], ['solarized-light', 'Solarized Light', 'light'],
  ['gruvbox-light', 'Gruvbox Light', 'light'], ['sakura', 'Sakura', 'light'],
];
// The colours a custom theme may change (Theme.VARS, in theme.js), as the
// editor names them.
const CUSTOM_COLORS = [
  ['--bg', 'Background'], ['--panel', 'Panels'], ['--panel2', 'Raised surfaces'], ['--line', 'Borders'],
  ['--text', 'Text'], ['--muted', 'Muted text'], ['--accent', 'Accent'],
  ['--green', 'Wins, running'], ['--red', 'Losses, errors'], ['--yellow', 'Draws, warnings'],
  ['--sq-light', 'Light squares'], ['--sq-dark', 'Dark squares'], ['--hl-light', 'Last move, light'], ['--hl-dark', 'Last move, dark'],
];
// Board styles ([data-bstyle] in app.css); '' is the base theme's own.
const BOARD_STYLES = [['', 'As in the base theme'], ['plain', 'Plain'], ['wood', 'Wood'], ['marble', 'Marble'], ['gloss', 'Glossy'],
  ['glow', 'Spotlight'], ['paper', 'Paper'], ['metal', 'Brushed metal'], ['blossom', 'Blossom']];
// theme.js (in <head>) has already put the saved theme on the page; it reads
// and applies the choice, here it is checked against the list and changed.
const themePref = () => { const p = Theme.pref(); return p === 'auto' || p === 'custom' || THEMES.some((t) => t[0] === p) ? p : 'midnight'; };
function applyTheme() {
  Theme.apply();
  // The browser's own chrome (mobile address bar) takes the top bar's colour.
  const meta = document.querySelector('meta[name=theme-color]');
  if (meta) meta.content = getComputedStyle(document.documentElement).getPropertyValue('--panel').trim();
}
applyTheme();
Theme.sysLight.addEventListener('change', () => { if (themePref() === 'auto') applyTheme(); });
// Another tab changed it: follow.
window.addEventListener('storage', (e) => { if (e.key === 'theme' || e.key === 'themeCustom') applyTheme(); });
// A theme's own colours, read from app.css through an element that wears it.
function themeColors(id) {
  const el = document.createElement('i');
  el.hidden = true; el.dataset.theme = id;
  document.body.appendChild(el);
  const cs = getComputedStyle(el), out = {};
  for (const v of Theme.VARS) out[v] = cs.getPropertyValue(v).trim();
  el.remove();
  return out;
}

function themeModal() {
  const preview = '<span class="th-side"><i></i><i></i><i></i></span><span class="th-main"><span class="th-board"></span><span class="th-lines"><i></i><i></i><i></i></span></span>';
  const card = ([id, name]) => `<button type="button" class="theme-card" data-theme="${id}" data-pick="${id}"><span class="th-prev">${preview}</span><span class="th-name">${esc(name)}${ic('check')}</span></button>`;
  const auto = `<button type="button" class="theme-card" data-pick="auto"><span class="th-prev th-auto"><span data-theme="midnight"><span class="th-board"></span></span><span data-theme="daylight"><span class="th-board"></span></span></span><span class="th-name">Match system${ic('check')}</span></button>`;
  modal(`<h2>Theme</h2>
    <div class="theme-group">Dark</div>
    <div class="theme-grid">${THEMES.filter((t) => !t[2]).map(card).join('')}</div>
    <div class="theme-group">Light</div>
    <div class="theme-grid">${THEMES.filter((t) => t[2]).map(card).join('')}</div>
    <div class="theme-group">Automatic</div>
    <div class="theme-grid">${auto}</div>
    <div class="theme-group">Your own</div>
    <div class="theme-grid">
      <button type="button" class="theme-card" data-pick="custom"><span class="th-prev">${preview}</span><span class="th-name">Custom${ic('check')}</span></button>
      <button type="button" class="theme-card cz-open" id="czOpen">${ic('palette')}Customize…</button>
    </div>
    <div class="buttons"><button data-close>Done</button></div>`, (m, close) => {
    $('.modal', m).classList.add('wide');
    // The custom card wears the custom theme: its base, then the changes.
    const cc = $('[data-pick=custom]', m), c = Theme.custom();
    cc.dataset.theme = c.base; Theme.paint(cc, c);
    const mark = () => $$('[data-pick]', m).forEach((n) => n.setAttribute('aria-pressed', String(n.dataset.pick === themePref())));
    $$('[data-pick]', m).forEach((n) => n.onclick = () => { localStorage.setItem('theme', n.dataset.pick); applyTheme(); mark(); });
    $('#czOpen', m).onclick = () => { close(); customizeModal(); };
    mark();
    const cur = $('[aria-pressed=true]', m); if (cur && !isTouch()) cur.focus();
  });
}

// The editor of the custom theme: a theme to start from, the colours changed
// on top of it, and a board style. Every change is saved and applied at
// once, so the page behind the dialog is the preview.
function customizeModal() {
  // First time: start from the theme in use, so opening the editor changes
  // nothing on screen.
  const c = Theme.custom();
  if (themePref() !== 'custom' && !localStorage.getItem('themeCustom')) c.base = document.documentElement.dataset.theme;
  if (!THEMES.some((t) => t[0] === c.base)) c.base = 'midnight';
  const save = () => { localStorage.setItem('themeCustom', JSON.stringify(c)); localStorage.setItem('theme', 'custom'); applyTheme(); };
  save();
  const opt = (cur) => ([v, name]) => `<option value="${v}"${v === cur ? ' selected' : ''}>${esc(name)}</option>`;
  modal(`<h2>Customize theme</h2>
    <div class="cz">
      <div class="cz-side"><div class="th-board cz-board"></div><div class="help">Changes apply as you make them, and are kept in this browser.</div></div>
      <div>
        <div class="cz-fields">
          <div><label for="czBase">Start from</label><select id="czBase">${THEMES.map(opt(c.base)).join('')}</select></div>
          <div><label for="czBoard">Board style</label><select id="czBoard">${BOARD_STYLES.map(opt(c.board)).join('')}</select></div>
        </div>
        <div class="cz-colors">${CUSTOM_COLORS.map(([v, name]) => `<div class="cz-color" data-var="${v}"><input type="color" id="cz${v}" aria-label="${esc(name)}"><span>${esc(name)}</span><button type="button" title="Back to the base theme's colour" aria-label="Reset ${esc(name)}">${ic('rotate-ccw')}</button></div>`).join('')}</div>
      </div>
    </div>
    <div class="buttons"><button class="cz-reset" id="czReset">${ic('rotate-ccw')}Reset colours</button><button id="czBack">All themes</button><button class="primary" data-close>Done</button></div>`, (m, close) => {
    $('.modal', m).classList.add('wide');
    let base = themeColors(c.base);
    // Each field shows the colour in effect; the changed ones are marked and
    // can go back to the base theme's.
    const sync = () => $$('.cz-color', m).forEach((row) => {
      const v = row.dataset.var;
      $('input', row).value = c.vars[v] || base[v];
      row.classList.toggle('changed', !!c.vars[v]);
    });
    $$('.cz-color', m).forEach((row) => {
      const v = row.dataset.var;
      $('input', row).oninput = (e) => { c.vars[v] = e.target.value; row.classList.add('changed'); save(); };
      $('button', row).onclick = () => { delete c.vars[v]; save(); sync(); };
    });
    $('#czBase', m).onchange = (e) => { c.base = e.target.value; save(); base = themeColors(c.base); sync(); };
    $('#czBoard', m).onchange = (e) => { c.board = e.target.value; save(); };
    $('#czReset', m).onclick = () => { c.vars = {}; save(); sync(); };
    $('#czBack', m).onclick = () => { close(); themeModal(); };
    sync();
  });
}

const S = {
  me: null, meta: null, bots: [], fetchedAt: 0,
  sel: localStorage.getItem('sel') || null,
  tab: localStorage.getItem('tab') || 'overview',
  logs: [], logFilter: { level: 'info', q: '', follow: true },
  draft: null, orig: null, yaml: null, probe: null, history: null, account: null,
  connected: false,
  view: viewOf(location.pathname),
};

// The page's views, by path: the control panel, TV, history, analytics and tournaments.
function viewOf(path) { return ['tv', 'history', 'analytics', 'tournaments'].find((v) => path === `/${v}`) || 'panel'; }
function pathOf(view) { return view === 'panel' ? '/' : `/${view}`; }

// ---------- API ----------
async function api(method, path, body) {
  const opts = { method, headers: { 'X-Shinkansen': '1' }, credentials: 'same-origin' };
  if (body !== undefined) { opts.headers['Content-Type'] = 'application/json'; opts.body = JSON.stringify(body); }
  const r = await fetch(path, opts);
  let data = null;
  try { data = await r.json(); } catch { /* empty */ }
  if (r.status === 401 && path !== '/api/login') { S.me = null; render(); throw new Error('Not logged in'); }
  if (!r.ok) throw new Error((data && data.error) || `HTTP ${r.status}`);
  return data;
}

function toast(msg, kind = '') {
  const el = document.createElement('div');
  el.className = `toast ${kind}`;
  el.textContent = msg;
  $('#toasts').appendChild(el);
  setTimeout(() => el.remove(), kind === 'err' ? 7000 : 3500);
}

async function act(fn, okMsg) {
  try { const r = await fn(); if (okMsg) toast(okMsg, 'ok'); return r; } catch (e) { toast(e.message, 'err'); throw e; }
}

// ---------- boot ----------
async function boot() {
  try {
    S.me = await api('GET', '/api/me');
    S.meta = await api('GET', '/api/meta');
    await refreshBots();
    connectEvents();
  } catch { S.me = null; }
  render();
}

// The event stream must survive server restarts. EventSource retries on its
// own only after a dropped connection: an error response (a proxy's 502
// while shinkansen is down) closes it for good, and a connection a restart
// left half-open just goes quiet. So: retry a closed stream with back-off,
// reconnect a stream that has been silent longer than the server's pings
// allow, and on every reconnect reload all state, since what happened while
// away (games started and ended, bots restarted) was never sent.
let es = null;
let esRetry = null;
let esBackoff = 1000;
let esLastMsg = 0;
const ES_SILENT_MS = 40000; // the server pings every 15 s

function connectEvents() {
  clearTimeout(esRetry); esRetry = null;
  if (es) es.close();
  es = new EventSource('/api/events');
  esLastMsg = Date.now();
  es.onopen = () => { esLastMsg = Date.now(); S.connected = true; renderTopbar(); };
  es.onerror = () => {
    S.connected = false; renderTopbar();
    if (es.readyState === EventSource.CLOSED) retryEvents();
  };
  // The server names its UI build on every connect: after a restart with a
  // new build, reload to pick it up (the unsaved-changes prompt still guards
  // a dirty config); with the same build, reload the state.
  es.addEventListener('hello', (m) => {
    esLastMsg = Date.now(); esBackoff = 1000;
    let ui; try { ui = JSON.parse(m.data).ui; } catch { return; }
    if (!ui) return;
    if (S.uiVersion && S.uiVersion !== ui) { location.reload(); return; }
    const reconnect = !!S.uiVersion;
    S.uiVersion = ui;
    if (reconnect) resync();
  });
  es.addEventListener('ping', () => { esLastMsg = Date.now(); });
  es.onmessage = (m) => {
    esLastMsg = Date.now();
    let e; try { e = JSON.parse(m.data); } catch { return; }
    if (e.kind === 'log') {
      if (e.bot === S.sel) {
        S.logs.push(e);
        if (S.logs.length > 3000) S.logs.splice(0, S.logs.length - 3000);
        if (S.tab === 'activity') appendLogRow(e);
      }
    } else if (e.kind === 'schedules') {
      if (S.view === 'tournaments') loadTournaments();
    } else if (e.kind === 'history') {
      // A game finished: reload the full history now if it is on screen,
      // otherwise the next visit to the tab fetches it fresh.
      if (e.bot === S.sel) { if (S.tab === 'games') loadHistory(); else S.history = null; }
      if (e.data && e.data.result) playSound(e.data.result);
      // A lost game's report is written just after the history event.
      S.losses = null;
      if (S.tab === 'losses') setTimeout(() => { if (S.tab === 'losses' && !S.losses) loadLosses(); }, 1500);
      if (S.view === 'history') loadAllHistory();
      scheduleRefresh();
    } else {
      scheduleRefresh();
    }
  };
}

// retryEvents reconnects a closed stream once the server answers again. A
// 401 (the session is gone) shows the login page instead (api does that).
function retryEvents() {
  if (esRetry || !S.me) return;
  esRetry = setTimeout(async () => {
    esRetry = null;
    try {
      await api('GET', '/api/me');
    } catch {
      if (!S.me) return; // logged out: the login page is up
      esBackoff = Math.min(esBackoff * 2, 15000);
      retryEvents();
      return;
    }
    connectEvents();
  }, esBackoff);
}

// Watchdog for a stream that went silent without an error.
setInterval(() => {
  if (!S.me || !es || esRetry) return;
  if (Date.now() - esLastMsg > ES_SILENT_MS) {
    S.connected = false; renderTopbar();
    connectEvents();
  }
}, 5000);

// Phones suspend background pages: on coming back, reconnect a stream that
// missed a ping at once instead of waiting for the watchdog.
document.addEventListener('visibilitychange', () => {
  if (document.hidden || !S.me || !es || esRetry) return;
  if (Date.now() - esLastMsg > 20000) connectEvents();
});

// resync reloads everything the page shows after a reconnect.
async function resync() {
  S.logsLoaded = false; S.history = null; S.account = null; S.losses = null;
  try {
    S.meta = await api('GET', '/api/meta');
    await refreshBots();
  } catch { return; }
  renderLive();
  if (S.view === 'tournaments') loadTournaments();
  if (S.view === 'history') loadAllHistory();
  if (S.tab === 'activity' || S.tab === 'games' || S.tab === 'losses') renderBody();
}

let refreshTimer = null;
function scheduleRefresh() {
  if (refreshTimer) return;
  refreshTimer = setTimeout(async () => {
    refreshTimer = null;
    try { await refreshBots(); renderLive(); } catch { /* ignore */ }
  }, 300);
}

async function refreshBots() {
  let lat;
  const prev = S.bots || [];
  [S.bots, S.settings, lat] = await Promise.all([api('GET', '/api/bots'), api('GET', '/api/settings'), api('GET', '/api/latency')]);
  S.lag = lat.samples || [];
  S.fetchedAt = Date.now();
  trackGames(prev);
  notifyNewGames();
  soundGameUpdates();
  if (S.sel && !S.bots.find((b) => b.id === S.sel)) S.sel = null;
  if (!S.sel && S.bots.length) S.sel = S.bots[0].id;
}

const cur = () => S.bots.find((b) => b.id === S.sel);

// ---------- games coming and going ----------
// A new game's card grows into place, and a finished game stays on screen for
// a moment with its result over the board, then shrinks away (TV and
// overview). The server only lists the games in progress, so the page keeps
// the last snapshot of a game that left the list and draws it until then.
const GAME_ENTER_MS = 450, GAME_RESULT_MS = 3500, GAME_LEAVE_MS = 400;
let gameSeen = null; // game id -> when it first showed (0: there at the first load); null until then
const endedGames = new Map(); // game id -> { bot, g, idx, at }

function trackGames(prev) {
  const now = Date.now(), seen = new Map();
  for (const b of S.bots) {
    for (const g of b.games || []) {
      seen.set(g.id, gameSeen ? gameSeen.get(g.id) ?? now : 0);
      endedGames.delete(g.id);
    }
  }
  for (const b of prev) {
    (b.games || []).forEach((g, idx) => {
      if (seen.has(g.id) || endedGames.has(g.id)) return;
      const e = { bot: b.id, g, idx, at: now };
      endedGames.set(g.id, e);
      setTimeout(renderLive, GAME_RESULT_MS);
      setTimeout(() => { if (endedGames.get(g.id) === e) endedGames.delete(g.id); renderLive(); }, GAME_RESULT_MS + GAME_LEAVE_MS);
    });
  }
  gameSeen = seen;
}

// shownGames is a bot's games on screen: those in progress and, in the place
// they had, those that have just ended (with "ended": how, once the bot's
// recent games say so, and whether the card is on its way out).
function shownGames(b) {
  const out = [...(b.games || [])];
  for (const e of endedGames.values()) {
    if (e.bot !== b.id) continue;
    const rec = (b.recent || []).find((r) => r.id === e.g.id);
    const ended = { result: rec ? rec.result : '', status: rec ? rec.status : '', leaving: Date.now() - e.at >= GAME_RESULT_MS - 50 };
    out.splice(Math.min(e.idx, out.length), 0, { ...e.g, status: 'ended', my_turn: false, live: e.g.live && { ...e.g.live, mode: '' }, ended });
  }
  return out;
}

// The classes that animate a game's card in and out.
function gameCardClass(g) {
  if (g.ended) return g.ended.leaving ? ' ended leaving' : ' ended';
  const at = gameSeen && gameSeen.get(g.id);
  return at && Date.now() - at < GAME_ENTER_MS ? ' entering' : '';
}

// The result of a game that has just ended, over its board.
const END_STATUS = { mate: 'checkmate', resign: 'resignation', outoftime: 'on time', timeout: 'opponent left', stalemate: 'stalemate', noStart: 'no first move', variantEnd: 'variant ending', cheat: 'cheat detected' };
function gameResultHTML(g) {
  if (!g.ended) return '';
  const { result, status } = g.ended;
  const label = { win: 'Won', loss: 'Lost', draw: 'Draw', aborted: 'Aborted' }[result] || 'Game over';
  const how = status && status !== result ? END_STATUS[status] || status : '';
  return `<div class="g-result ${esc(result)}" role="status"><b>${label}</b>${how ? `<span>${esc(how)}</span>` : ''}</div>`;
}

// Bots whose start request is in flight: their start button shows a spinner
// until the request returns and the bot has left the "starting" state.
const startingBots = new Set();
const isStarting = (b) => startingBots.has(b.id) || b.status === 'starting';
function startBot(b, msg) {
  startingBots.add(b.id); renderSidebar(); renderHead();
  return act(() => api('POST', `/api/bots/${b.id}/start`, {}), msg)
    .finally(() => { startingBots.delete(b.id); scheduleRefresh(); renderSidebar(); renderHead(); })
    .catch(() => {});
}

// ---------- rendering ----------
function render() {
  const app = $('#app');
  if (!S.me) { app.innerHTML = loginHTML(); bindLogin(); return; }
  closeMenu(); S.drawer = false;
  if (S.view === 'tv') {
    app.innerHTML = '<div class="tv"><div class="tvbar" id="tvbar"></div><div class="tv-grid" id="tvgrid"></div></div>';
    renderTVBar(); renderTV();
    return;
  }
  if (S.view === 'history') {
    app.innerHTML = '<div class="an"><div class="tvbar" id="hsbar"></div><div class="an-body"><div id="hsfilters"></div><div id="hsbody"></div></div></div>';
    renderHsBar(); renderHsFilters(); renderAllHistory(); loadAllHistory();
    return;
  }
  if (S.view === 'analytics') {
    app.innerHTML = '<div class="an"><div class="tvbar" id="anbar"></div><div class="an-body" id="anbody"></div></div>';
    renderAnBar(); renderAnalytics();
    return;
  }
  if (S.view === 'tournaments') {
    app.innerHTML = '<div class="an"><div class="tvbar" id="tnbar"></div><div class="an-body" id="tnbody"></div></div>';
    renderTnBar(); renderTournaments(); loadTournaments();
    return;
  }
  app.innerHTML = `
    <div class="shell">
      <div class="topbar" id="topbar"></div>
      <div class="sidebar" id="sidebar"></div>
      <div class="drawer-bg" id="drawerBg"></div>
      <div class="main"><div id="mhead"></div><div id="mbody"></div></div>
    </div>`;
  $('#drawerBg').onclick = () => setDrawer(false);
  renderTopbar(); renderSidebar(); renderHead(); renderBody();
}

// On small screens the bot list is a drawer, opened from the top bar (see
// the small screens section of app.css; on wide ones the class does nothing).
function setDrawer(open) {
  S.drawer = open;
  $('.shell')?.classList.toggle('drawer-open', open);
  const btn = $('#drawerBtn');
  if (btn) btn.setAttribute('aria-expanded', String(open));
}
document.addEventListener('keydown', (e) => { if (e.key === 'Escape' && S.drawer && !$('.modal-bg')) { setDrawer(false); $('#drawerBtn')?.focus(); } });

// Re-render live parts while keeping a focused input intact.
function renderLive() {
  if (S.me && S.view === 'tv') { renderTVBar(); renderTV(); return; }
  if (S.me && S.view === 'history') { renderHsBar(); renderAllHistory(); return; }
  if (S.me && S.view === 'analytics') { renderAnBar(); return; }
  if (S.me && S.view === 'tournaments') { renderTnBar(); return; }
  if (!S.me || !$('#sidebar')) return;
  renderTopbar(); renderSidebar(); renderHead();
  if (S.tab === 'overview' || (S.tab === 'games' && S.history)) preserveFocus(renderBody);
}

// patchHTML updates el's children to match html, reusing the elements that
// are already there. Live views re-render several times a second; replacing
// their nodes would drop :hover from the button under the pointer and replay
// its transition, so buttons flashed while hovered. Handlers bound by
// property (onclick and the like) are cleared on reused elements, since the
// render functions bind them again afterwards.
function patchHTML(el, html) {
  const t = document.createElement('template');
  t.innerHTML = html;
  patchChildren(el, t.content);
}
const HANDLER_PROPS = ['onclick', 'onsubmit', 'onchange', 'oninput', 'onkeydown', 'onpointerdown', 'onpointermove', 'onpointerleave'];
function patchChildren(dst, src) {
  const a = [...dst.childNodes], b = [...src.childNodes];
  b.forEach((s, i) => {
    const d = a[i];
    if (!d) dst.appendChild(s);
    else if (d.nodeType !== s.nodeType || d.nodeName !== s.nodeName) dst.replaceChild(s, d);
    else if (s.nodeType === 1) {
      for (const { name } of [...d.attributes]) if (!s.hasAttribute(name)) d.removeAttribute(name);
      for (const { name, value } of s.attributes) if (d.getAttribute(name) !== value) d.setAttribute(name, value);
      for (const h of HANDLER_PROPS) if (d[h]) d[h] = null;
      patchChildren(d, s);
    } else if (d.nodeValue !== s.nodeValue) d.nodeValue = s.nodeValue;
  });
  for (let i = b.length; i < a.length; i++) a[i].remove();
}

function preserveFocus(fn) {
  const a = document.activeElement;
  const key = a && a.dataset && a.dataset.keep;
  const val = key ? a.value : null;
  const sel = key && a.selectionStart != null ? [a.selectionStart, a.selectionEnd] : null;
  fn();
  if (key) {
    const n = document.querySelector(`[data-keep="${CSS.escape(key)}"]`);
    if (n) { n.value = val; n.focus(); if (sel) try { n.setSelectionRange(sel[0], sel[1]); } catch { /* */ } }
  }
}

function loginHTML() {
  return `<form class="login" id="loginForm">
    <h1><img class="logo" src="/static/favicon.svg" alt="">Shinkansen</h1>
    <p>Lichess bot control panel</p>
    <label>Username</label><input name="username" autocomplete="username" value="admin" required>
    <label>Password</label><input name="password" type="password" autocomplete="current-password" required autofocus>
    <button class="primary" type="submit">${ic('log-in')}Log in</button>
    <div class="error" id="loginErr"></div>
  </form>`;
}

function bindLogin() {
  $('#loginForm').onsubmit = async (ev) => {
    ev.preventDefault();
    const f = new FormData(ev.target);
    try {
      await api('POST', '/api/login', { username: f.get('username'), password: f.get('password') });
      await boot();
    } catch (e) { $('#loginErr').textContent = e.message; }
  };
}

// ---------- move lag ----------
// Lag is what lichess charged our clock for a move beyond the bot's own
// thinking and sending time: network and lichess delay. Samples come from
// /api/latency, newest last, across all bots.

const LAG_RECENT = 40; // moves the header summarises

function quantile(sorted, q) {
  if (!sorted.length) return null;
  const i = (sorted.length - 1) * q, lo = Math.floor(i), hi = Math.ceil(i);
  return sorted[lo] + (sorted[hi] - sorted[lo]) * (i - lo);
}
function lagStats(samples) {
  const lag = samples.map((s) => s.lag_ms).sort((a, b) => a - b);
  const send = samples.map((s) => s.send_ms).sort((a, b) => a - b);
  return { n: lag.length, median: quantile(lag, 0.5), p90: quantile(lag, 0.9), max: lag.length ? lag[lag.length - 1] : null, send: quantile(send, 0.5) };
}
function fmtMs(ms) {
  if (ms == null) return '–';
  return ms >= 1000 ? `${(ms / 1000).toFixed(ms >= 10000 ? 0 : 2)} s` : `${Math.round(ms)} ms`;
}
const botName = (id) => (S.bots.find((b) => b.id === id) || {}).name || id;

// A line of samples in a w×h box: returns the SVG body and the x of each point.
function lagPath(samples, w, h, pad, yMax) {
  const n = samples.length;
  const xs = samples.map((_, i) => (n === 1 ? w / 2 : pad.l + (i * (w - pad.l - pad.r)) / (n - 1)));
  const y = (v) => pad.t + (h - pad.t - pad.b) * (1 - Math.min(v, yMax) / yMax);
  const d = samples.map((s, i) => `${i ? 'L' : 'M'}${xs[i].toFixed(1)},${y(s.lag_ms).toFixed(1)}`).join('');
  return { d, xs, y };
}
function niceMax(v) {
  const steps = [250, 500, 1000, 1500, 2000, 3000, 5000, 10000];
  return steps.find((s) => s >= v) || Math.ceil(v / 5000) * 5000;
}

// The header sparkline shows the usual range: a spike runs off the top
// instead of flattening everything else (the detail chart has full scale).
const sparkMax = (st) => niceMax(Math.max(Math.min(st.max, st.p90 * 1.5), 1));

function latencyHeaderHTML() {
  const recent = (S.lag || []).slice(-LAG_RECENT);
  if (!recent.length) {
    return `<button class="lat" id="latBtn" title="No moves measured yet. Lag is measured from the 4th move of each game.">${ic('gauge')}<span class="lat-l">Move lag</span> <b>–</b></button>`;
  }
  const st = lagStats(recent);
  const w = 96, h = 22;
  const yMax = sparkMax(st);
  const { d, xs, y } = lagPath(recent, w, h, { l: 2, r: 4, t: 3, b: 3 }, yMax);
  const last = recent[recent.length - 1];
  return `<button class="lat" id="latBtn" aria-label="Move lag: median ${fmtMs(st.median)}, 90th percentile ${fmtMs(st.p90)} over the last ${st.n} moves. Open details.">
    ${ic('gauge')}<span class="lat-l">Move lag</span>
    <b>${fmtMs(st.median)}</b><span class="lat-sub">p90 ${fmtMs(st.p90)}</span>
    <svg class="spark" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}" aria-hidden="true">
      <path d="${d}" fill="none" class="spark-line"/>
      <line class="spark-x" x1="0" x2="0" y1="0" y2="${h}" style="display:none"/>
      <circle class="spark-now" cx="${xs[xs.length - 1].toFixed(1)}" cy="${y(last.lag_ms).toFixed(1)}" r="2.5"/>
    </svg></button>`;
}

// Crosshair + tooltip: the pointer finds the nearest sample along x.
function bindLagHover(svg, samples, xs) {
  if (!svg || !samples.length) return;
  const tip = lagTip();
  const hair = $('.spark-x', svg);
  const move = (e) => {
    const r = svg.getBoundingClientRect();
    const px = (e.clientX - r.left) * (svg.viewBox.baseVal.width / r.width);
    let i = 0;
    for (let k = 1; k < xs.length; k++) if (Math.abs(xs[k] - px) < Math.abs(xs[i] - px)) i = k;
    const s = samples[i];
    hair.setAttribute('x1', xs[i]); hair.setAttribute('x2', xs[i]); hair.style.display = '';
    tip.replaceChildren();
    const line = (txt, cls) => { const d = document.createElement('div'); d.textContent = txt; if (cls) d.className = cls; tip.appendChild(d); };
    line(`${fmtMs(s.lag_ms)} lag`, 'tip-v');
    line(`move sent in ${fmtMs(s.send_ms)}`);
    line(`${botName(s.bot)} · game ${s.game}`);
    line(new Date(s.t).toLocaleTimeString(), 'tip-t');
    tip.style.display = 'block';
    const tw = tip.offsetWidth;
    tip.style.left = `${Math.min(Math.max(8, e.clientX - tw / 2), window.innerWidth - tw - 8)}px`;
    tip.style.top = `${r.bottom + 8}px`;
  };
  const leave = () => { tip.style.display = 'none'; hair.style.display = 'none'; };
  svg.onpointermove = move;
  svg.onpointerleave = leave;
}
function lagTip() {
  let t = $('#lagTip');
  if (!t) { t = document.createElement('div'); t.id = 'lagTip'; t.className = 'lag-tip'; t.setAttribute('role', 'tooltip'); document.body.appendChild(t); }
  return t;
}

// placeTip puts a tooltip by the pointer, kept on screen: above it when
// asked (and there is room), so a finger does not cover it.
function placeTip(tip, e, above) {
  const tw = tip.offsetWidth, th = tip.offsetHeight;
  tip.style.left = `${Math.max(8, Math.min(e.clientX - tw / 2, window.innerWidth - tw - 8))}px`;
  const top = e.clientY - th - (e.pointerType === 'touch' ? 28 : 14);
  tip.style.top = `${above && top >= 8 ? top : Math.max(8, Math.min(e.clientY + 16, window.innerHeight - th - 8))}px`;
}

// bindChartTip shows a chart's tooltip under the mouse, or where it is
// tapped or dragged across. A finger leaves the chart as soon as it lifts,
// so after a touch the tooltip stays until the next tap elsewhere or scroll.
let hideTouchTip = null;
function bindChartTip(svg, show, hide) {
  svg.onpointermove = show;
  svg.onpointerdown = (e) => { if (e.pointerType === 'touch') show(e); };
  svg.onpointerleave = (e) => { if (e.pointerType === 'touch') hideTouchTip = hide; else hide(); };
}
const dropTouchTip = () => { if (hideTouchTip) { hideTouchTip(); hideTouchTip = null; } };
document.addEventListener('pointerdown', dropTouchTip, true);
document.addEventListener('scroll', dropTouchTip, true);

function bindLatencyHeader() {
  const btn = $('#latBtn'); if (!btn) return;
  const tip = $('#lagTip'); if (tip) tip.style.display = 'none';
  btn.onclick = latencyModal;
  const recent = (S.lag || []).slice(-LAG_RECENT);
  const svg = $('svg.spark', btn);
  if (svg && recent.length) {
    const st = lagStats(recent);
    bindLagHover(svg, recent, lagPath(recent, 96, 22, { l: 2, r: 4, t: 3, b: 3 }, sparkMax(st)).xs);
  }
}

// Series colours for bots (dark mode, validated against the panel surface:
// lightness, chroma, CVD and contrast checks all pass). A bot keeps its slot
// by its place in the bot list, so colours never shift with the data.
const SERIES = ['#338ced', '#e76624', '#00a888', '#d28e05', '#e24d8b', '#0aac23', '#9887ef', '#eb6263'];
const botColor = (id) => { const i = S.bots.findIndex((b) => b.id === id); return i >= 0 && i < SERIES.length ? SERIES[i] : 'var(--muted)'; };
const tickMs = (v) => (v >= 1000 ? `${+(v / 1000).toFixed(1)} s` : `${Math.round(v)} ms`);

function latencyModal() {
  const all = S.lag || [];
  const ids = [...new Set(all.map((s) => s.bot))].sort((a, b) => S.bots.findIndex((x) => x.id === a) - S.bots.findIndex((x) => x.id === b));
  const w = Math.round(Math.max(260, Math.min(560, window.innerWidth * 0.94 - 42))), h = 200, pad = { l: 44, r: 10, t: 10, b: 22 };
  const st = lagStats(all);
  let chart = '<div class="empty">No moves measured yet. Lag is measured from the 4th move of each game.</div>';
  if (all.length) {
    const t0 = Date.parse(all[0].t), t1 = Math.max(Date.parse(all[all.length - 1].t), t0 + 1);
    const x = (t) => pad.l + ((Date.parse(t) - t0) / (t1 - t0)) * (w - pad.l - pad.r);
    const yMax = niceMax(Math.max(st.max, 1));
    const y = (v) => pad.t + (h - pad.t - pad.b) * (1 - Math.min(v, yMax) / yMax);
    const lines = ids.map((id) => {
      const pts = all.filter((s) => s.bot === id);
      const d = pts.map((s, i) => `${i ? 'L' : 'M'}${x(s.t).toFixed(1)},${y(s.lag_ms).toFixed(1)}`).join('');
      // A lone sample has no line: show it as a dot.
      return pts.length > 1 ? `<path d="${d}" fill="none" class="lag-line" style="stroke:${botColor(id)}"/>`
        : `<circle cx="${x(pts[0].t)}" cy="${y(pts[0].lag_ms)}" r="4" style="fill:${botColor(id)}"/>`;
    }).join('');
    const ticks = [0, yMax / 2, yMax];
    chart = `${ids.length > 1 ? `<div class="legend">${ids.map((id) => `<span><i style="background:${botColor(id)}"></i>${esc(botName(id))}</span>`).join('')}</div>` : ''}
      <svg class="lag-chart" viewBox="0 0 ${w} ${h}" role="img" aria-label="Move lag over time for the last ${all.length} moves; the table below has the figures">
      ${ticks.map((v) => `<line class="grid" x1="${pad.l}" x2="${w - pad.r}" y1="${y(v)}" y2="${y(v)}"/><text class="axis" x="${pad.l - 6}" y="${y(v) + 4}" text-anchor="end">${tickMs(v)}</text>`).join('')}
      <text class="axis" x="${pad.l}" y="${h - 4}">${esc(new Date(t0).toLocaleTimeString())}</text>
      <text class="axis" x="${w - pad.r}" y="${h - 4}" text-anchor="end">${esc(new Date(t1).toLocaleTimeString())}</text>
      ${lines}
      <line class="spark-x" x1="0" x2="0" y1="${pad.t}" y2="${h - pad.b}" style="display:none"/>
      <rect class="hit" x="${pad.l}" y="0" width="${w - pad.l - pad.r}" height="${h}" fill="transparent"/>
    </svg>`;
    S._lagChart = { all, ids, x, t0, t1, pad, w };
  }
  const rows = ids.map((id) => { const b = lagStats(all.filter((s) => s.bot === id)); return `<tr><td><i class="key" style="background:${botColor(id)}"></i>${esc(botName(id))}</td><td>${b.n}</td><td>${fmtMs(b.median)}</td><td>${fmtMs(b.p90)}</td><td>${fmtMs(b.max)}</td><td>${fmtMs(b.send)}</td></tr>`; }).join('');
  modal(`<h2>Move lag</h2>
    <p class="subtle" style="margin:0 0 12px">Clock lichess charged for each move beyond the bot's own thinking and sending time, last ${all.length} moves across all bots. Kept since the server last started.</p>
    <div class="lat-stats">
      <div><div class="l">median</div><div class="v">${fmtMs(st.median)}</div></div>
      <div><div class="l">90th percentile</div><div class="v">${fmtMs(st.p90)}</div></div>
      <div><div class="l">worst</div><div class="v">${fmtMs(st.max)}</div></div>
      <div><div class="l">median send time</div><div class="v">${fmtMs(st.send)}</div></div>
    </div>
    ${chart}
    ${rows ? `<div class="an-scroll"><table class="lat-table"><thead><tr><th>Bot</th><th>Moves</th><th>Median</th><th>p90</th><th>Worst</th><th>Send</th></tr></thead><tbody>${rows}</tbody></table></div>` : ''}
    <div class="buttons"><button data-close>${ic('x')}Close</button></div>`, (m) => {
    $('.modal', m).classList.add('wide');
    const svg = $('svg.lag-chart', m);
    if (svg && S._lagChart) bindLagChartHover(svg, S._lagChart);
    const obs = new MutationObserver(() => { if (!document.body.contains(m)) { const t = $('#lagTip'); if (t) t.style.display = 'none'; obs.disconnect(); } });
    obs.observe(document.body, { childList: true });
  });
}

// Detail chart hover: the crosshair follows time; the tooltip lists every
// bot's move nearest that time.
function bindLagChartHover(svg, c) {
  const tip = lagTip();
  const hair = $('.spark-x', svg);
  bindChartTip(svg, (e) => {
    const r = svg.getBoundingClientRect();
    const px = (e.clientX - r.left) * (svg.viewBox.baseVal.width / r.width);
    const t = c.t0 + ((px - c.pad.l) / (c.w - c.pad.l - c.pad.r)) * (c.t1 - c.t0);
    let near = null;
    const rows = c.ids.map((id) => {
      let best = null;
      for (const s of c.all) if (s.bot === id && (!best || Math.abs(Date.parse(s.t) - t) < Math.abs(Date.parse(best.t) - t))) best = s;
      if (best && (!near || Math.abs(Date.parse(best.t) - t) < Math.abs(Date.parse(near.t) - t))) near = best;
      return [id, best];
    });
    if (!near) return;
    const hx = c.x(near.t);
    hair.setAttribute('x1', hx); hair.setAttribute('x2', hx); hair.style.display = '';
    tip.replaceChildren();
    const time = document.createElement('div'); time.className = 'tip-t'; time.textContent = new Date(near.t).toLocaleTimeString(); tip.appendChild(time);
    for (const [id, s] of rows) {
      if (!s) continue;
      const d = document.createElement('div'); d.className = 'tip-row';
      const key = document.createElement('i'); key.className = 'key'; key.style.background = botColor(id);
      const name = document.createElement('span'); name.textContent = `${botName(id)} `;
      const v = document.createElement('b'); v.textContent = fmtMs(s.lag_ms);
      const extra = document.createElement('span'); extra.textContent = ` · sent in ${fmtMs(s.send_ms)} · ${new Date(s.t).toLocaleTimeString()}`;
      d.append(key, name, v, extra); tip.appendChild(d);
    }
    tip.style.display = 'block';
    placeTip(tip, e, true);
  }, () => { tip.style.display = 'none'; hair.style.display = 'none'; });
}

// Tooltip for the version badge: which commit is running and when it was made.
function buildTitle() {
  const b = S.meta?.build;
  if (!b?.commit) return 'Build commit unknown (not built from a git checkout)';
  let t = `Built from commit ${b.commit}`;
  if (b.time) t += `, committed ${new Date(b.time).toLocaleString()}`;
  if (b.modified) t += ', with uncommitted changes';
  return t;
}

// Server-wide game slots: one per game being played.
function slotsHTML() {
  const set = S.settings;
  const limit = set?.game_limit ?? set?.max_games;
  if (!limit) return '';
  const used = set.games_in_use || 0;
  // Solo: games of paused bots, running from before, play on over the limit
  // without taking the solo bot's slot.
  const hit = set.solo ? (S.bots.find((b) => b.id === set.solo)?.games.length || 0) >= limit : used >= limit;
  const tip = set.solo ? `Solo mode: one game at a time for ${set.solo}; games running from before play on beside it` : 'Games being played across all bots, out of the server-wide limit';
  return ` <span class="${hit ? 'limit-hit' : ''}" title="${esc(tip)}">(${used}/${limit} slots${set.solo ? ', solo' : ''})</span>`;
}

// What is running, server-wide: in the top bar, or the drawer on small screens.
function countsHTML() {
  const running = S.bots.filter((b) => b.status === 'running').length;
  const games = S.bots.reduce((n, b) => n + b.games.length, 0);
  return `${running}/${S.bots.length} bots running · ${games} game${games === 1 ? '' : 's'} in progress${slotsHTML()}`;
}

function renderTopbar() {
  if (S.view === 'tv') { renderTVBar(); return; }
  if (S.view === 'history') { renderHsBar(); return; }
  if (S.view === 'analytics') { renderAnBar(); return; }
  if (S.view === 'tournaments') { renderTnBar(); return; }
  const el = $('#topbar'); if (!el) return;
  patchHTML(el, `
    <button class="icon-only drawer-btn" id="drawerBtn" aria-label="Bots" aria-controls="sidebar" aria-expanded="${S.drawer ? 'true' : 'false'}">${ic('menu')}</button>
    <div class="brand"><img class="logo" src="/static/favicon.svg" alt=""><b>Shinkansen</b><span title="${esc(buildTitle())}">v${esc(S.meta?.version)}${S.meta?.build?.commit ? ` · ${esc(S.meta.build.commit)}${S.meta.build.modified ? '+' : ''}` : ''}</span></div>
    <div class="subtle">${countsHTML()}</div>
    <div class="spacer"></div>
    ${latencyHeaderHTML()}
    <div class="conn ${S.connected ? 'ok' : 'bad'}">${S.connected ? 'live' : 'reconnecting…'}</div>
    <div class="bar-tools">
    <a class="tv-link" href="/tournaments" id="tnBtn" title="Create lichess tournaments on a schedule">${ic('calendar')}<span class="lbl">Tournaments</span></a>
    <a class="tv-link" href="/history" id="hsBtn" title="Every bot's games in one list">${ic('history')}<span class="lbl">Game history</span></a>
    <a class="tv-link" href="/analytics" id="anBtn" title="Statistics over every bot's finished games">${ic('chart')}<span class="lbl">Analytics</span></a>
    <a class="tv-link" href="/tv" id="tvBtn" title="Watch every game in progress at once">${ic('tv')}<span class="lbl">TV</span></a>
    <button class="menu-btn" id="menuBtn" aria-haspopup="menu" aria-controls="userMenu" aria-expanded="${S.menuOpen ? 'true' : 'false'}" aria-label="Account menu for ${esc(S.me?.username)}">${avatarHTML()}<span class="who">${esc(S.me?.username)}</span>${ic('chevron-down', 'chev')}</button>
    </div>`);
  $('#drawerBtn').onclick = () => setDrawer(!S.drawer);
  $('#menuBtn').onclick = () => (S.menuOpen ? closeMenu(true) : openMenu());
  bindViewLink($('#tvBtn'), 'tv');
  bindViewLink($('#hsBtn'), 'history');
  bindViewLink($('#anBtn'), 'analytics');
  bindViewLink($('#tnBtn'), 'tournaments');
  if (S.menuOpen) placeMenu();
  bindLatencyHeader();

}

function renderSidebar() {
  const el = $('#sidebar'); if (!el) return;
  const solo = S.settings?.solo || '';
  patchHTML(el, `<div class="side-info subtle">${countsHTML()}</div><div class="side-label">Bots<b>${S.bots.length}</b></div>` + S.bots.map((b) => {
    const on = b.status === 'running' || b.status === 'starting';
    const isSolo = b.id === solo;
    // The lichess account only when it differs from the bot's name.
    const acct = b.username || b.id;
    const meta = acct.toLowerCase() === String(b.name).toLowerCase() ? [] : [esc(acct)];
    meta.push(b.games.length ? `${b.games.length} playing` : esc(b.quitting ? 'finishing' : b.paused ? 'paused' : b.status));
    if (b.paused && b.games.length) meta.push('paused');
    if (isSolo) meta.unshift('<span class="solo-tag">solo</span>');
    return `
    <div class="botitem ${b.id === S.sel ? 'active' : ''}" data-id="${esc(b.id)}">
      <span class="dot ${esc(b.status)} ${b.games.length ? 'playing' : ''}"></span>
      <div class="bi-text"><div class="bi-name">${esc(b.name)}</div>
      <div class="meta">${meta.join(' · ')}</div></div>
      <div class="bi-acts">
        ${isStarting(b)
          ? `<button class="icon-only" disabled title="Starting…" aria-label="Starting ${esc(b.name)}">${spinner()}</button>`
          : on && !b.quitting
          ? `<button class="icon-only" data-bact="stop" title="Stop: take no new games, quit once the running ones finish" aria-label="Stop ${esc(b.name)}">${ic('square')}</button>`
          : `<button class="icon-only" data-bact="start" title="${b.quitting ? 'Cancel the stop: keep running and take new games' : 'Start'}" aria-label="Start ${esc(b.name)}" ${b.status === 'stopping' && !b.quitting ? 'disabled' : ''}>${ic('play')}</button>`}
        <button class="icon-only ${isSolo ? 'on' : ''}" data-bact="solo" aria-pressed="${isSolo}" aria-label="Solo ${esc(b.name)}"
          title="${isSolo ? 'Playing solo. Click to end solo: the other bots take games again, the game limit and threads go back to the settings, and the hash goes back to what it was' : 'Solo: the other bots take no new games (games in progress play on), the server plays one game at a time, and this bot gets every thread and a 1–3 GB hash, depending on free memory'}"
          ${b.status === 'stopping' && !b.quitting && !isSolo ? 'disabled' : ''}><span class="i letter" aria-hidden="true">S</span></button>
      </div>
    </div>`;
  }).join('') + `<button class="side-act" id="newBot">${ic('plus')}New bot</button>${stopAllHTML()}`);
  $$('.botitem', el).forEach((n) => n.onclick = () => { setDrawer(false); selectBot(n.dataset.id); });
  $$('[data-bact]', el).forEach((btn) => btn.onclick = (ev) => {
    ev.stopPropagation();
    const id = btn.closest('.botitem').dataset.id;
    const b = S.bots.find((x) => x.id === id); if (!b) return;
    btn.disabled = true;
    const a = btn.dataset.bact;
    const done = () => scheduleRefresh();
    if (a === 'start') startBot(b, `Starting ${b.name}…`);
    else if (a === 'stop') act(() => api('POST', `/api/bots/${id}/stop`, { force: false }), b.games.length ? `${b.name} stops after its current games` : `Stopping ${b.name}`).finally(done).catch(() => {});
    else act(() => api('POST', `/api/bots/${id}/solo`, {}), id === S.settings?.solo ? 'Solo ended; back to normal' : `${b.name} is playing solo`).finally(done).catch(() => {});
  });
  $('#newBot').onclick = () => { setDrawer(false); newBotModal(); };
  const sa = $('#stopAll'); if (sa) sa.onclick = stopAll;
}

// The sidebar's stop-all button. While any bot can still be stopped it stops
// them all gracefully (each finishes its games, as the per-bot Stop does);
// once all are only finishing their games it becomes a force stop. With a
// single bot the header's own buttons do the same, so it is not shown.
const canStop = (b) => (b.status === 'running' || b.status === 'starting') && !b.quitting;
function stopAllHTML() {
  if (S.bots.length < 2) return '';
  if (S.bots.some(canStop)) {
    return `<div class="side-foot"><button class="side-act" id="stopAll" data-force="" title="Take no new games; each bot quits once its running games finish">${ic('square')}Stop all bots</button></div>`;
  }
  if (S.bots.some((b) => b.status === 'stopping')) {
    return `<div class="side-foot"><button class="side-act danger" id="stopAll" data-force="1" title="Disconnect every bot now; games continue on lichess and resume on next start">${ic('power')}Force stop all bots</button></div>`;
  }
  return '';
}
function stopAll(ev) {
  const force = !!ev.currentTarget.dataset.force;
  const playing = S.bots.reduce((n, b) => n + b.games.length, 0);
  const msg = force
    ? `Disconnect every bot now? ${playing} running game${playing === 1 ? '' : 's'} keep going on lichess and the clocks keep ticking until you restart.`
    : `Stop all bots? They take no new games${playing ? `, and quit once their ${playing} running game${playing === 1 ? '' : 's'} finish` : ''}.`;
  if (!confirm(msg)) return;
  ev.currentTarget.disabled = true;
  act(() => api('POST', '/api/stop-all', { force }), force ? 'Disconnected all bots' : playing ? 'All bots stop after their current games' : 'Stopping all bots')
    .finally(() => scheduleRefresh()).catch(() => {});
}

function selectBot(id) {
  if (S.sel === id) return;
  if (isDirty() && !confirm('Discard unsaved changes?')) return;
  S.sel = id; localStorage.setItem('sel', id);
  S.logs = []; S.logsLoaded = false; S.draft = null; S.orig = null; S.yaml = null; S.probe = null; S.history = null; S.account = null;
  if (!S.lossAll) S.losses = null;
  renderSidebar(); renderHead(); renderBody();
}

const TABS = [
  ['overview', 'Overview', 'dashboard'], ['games', 'Game history', 'history'], ['losses', 'Loss reports', 'flag'], ['activity', 'Activity', 'activity'], ['engine', 'Engine', 'cpu'],
  ['drawresign', 'Draw & resign', 'scale'], ['challenges', 'Challenges', 'swords'], ['matchmaking', 'Matchmaking', 'shuffle'], ['settings', 'Settings', 'settings'], ['yaml', 'YAML', 'file-code'],
];

function renderHead() {
  const el = $('#mhead'); if (!el) return;
  const b = cur();
  if (!b) {
    patchHTML(el, `<div class="card"><h2>No bots yet</h2><p class="subtle">Create a bot to get started. You will need a
      <a href="https://lichess.org/account/oauth/token/create?scopes[]=bot:play&scopes[]=tournament:write&scopes[]=team:write&description=shinkansen" target="_blank" rel="noopener">lichess API token with the bot:play scope</a>
      for a BOT account (you can upgrade a fresh account from the Settings tab).</p>
      <button class="primary" id="nb2">${ic('plus')}New bot</button></div>`);
    $('#nb2').onclick = newBotModal;
    return;
  }
  const running = b.status === 'running' || b.status === 'starting';
  const stopping = b.status === 'stopping';
  patchHTML(el, `
    <div class="header">
      <h2>${esc(b.name)}</h2>
      <span class="pill ${esc(b.status)}">${esc(b.status)}${b.quitting ? ' (finishing games)' : ''}${b.paused ? ' (paused)' : ''}</span>
      ${b.paused ? `<span class="subtle" title="Plays its games in progress, takes no new ones">${esc(b.paused)}</span>` : ''}
      ${b.username ? `${playerHTML(b, b.title, b.username)}` : ''}
      <span class="subtle">engine: ${esc(b.engine)}</span>
      <div class="actions">
        <button id="cloneBtn" title="Create a new bot with the same settings">${ic('copy')}Clone</button>
        ${isStarting(b) ? `<button disabled>${spinner()}Starting…</button>` : ''}
        ${running || stopping ? `
          ${!stopping && !isStarting(b) ? `<button id="stopBtn" title="Stop accepting challenges and quit when games finish">${ic('stop')}Stop</button>` : ''}
          ${stopping && b.quitting && !isStarting(b) ? `<button id="startBtn" title="Cancel the stop: keep running and take new games">${ic('play')}Keep running</button>` : ''}
          <button class="danger" id="killBtn" title="Disconnect now; games continue on lichess and resume on next start">${ic('power')}Force stop</button>`
        : isStarting(b) ? '' : `<button class="primary" id="startBtn">${ic('play')}Start</button>`}
      </div>
    </div>
    ${b.error ? `<div class="banner err">${esc(b.error)}</div>` : ''}
    ${b.rate_limited_until ? `<div class="banner warn">Rate limited by lichess until ${esc(new Date(b.rate_limited_until).toLocaleTimeString())}</div>` : ''}
    <div class="tabs">${TABS.map(([k, l, i]) => `<button data-tab="${k}" class="${S.tab === k ? 'active' : ''}">${ic(i)}${l}</button>`).join('')}</div>`);
  // Where the tabs scroll sideways, bring the open one into view when it changes.
  const tabs = $('.tabs', el), on = $('.active', tabs);
  if (on && tabs.shownTab !== S.tab) {
    tabs.shownTab = S.tab;
    tabs.scrollLeft = on.offsetLeft - tabs.offsetLeft - (tabs.clientWidth - on.offsetWidth) / 2;
  }
  $('#cloneBtn').onclick = () => cloneModal(b);
  const sb = $('#startBtn'); if (sb) sb.onclick = () => startBot(b, 'Starting…');
  const st = $('#stopBtn'); if (st) st.onclick = () => act(() => api('POST', `/api/bots/${b.id}/stop`, { force: false }), 'Stopping after current games');
  const kb = $('#killBtn'); if (kb) kb.onclick = () => { if (confirm('Disconnect immediately? Running games keep going on lichess and the clock keeps ticking until you restart.')) act(() => api('POST', `/api/bots/${b.id}/stop`, { force: true })); };
  $$('.tabs button', el).forEach((n) => n.onclick = () => {
    if (n.dataset.tab === S.tab) return;
    if (isDirty() && !confirm('Discard unsaved changes?')) return;
    // Reload the config on every tab switch unless there are unsaved edits,
    // so forms never show values that were changed elsewhere.
    if (!isDirty()) { S.draft = null; S.orig = null; }
    S.tab = n.dataset.tab; localStorage.setItem('tab', S.tab);
    renderHead(); renderBody();
  });
}

function renderBody() {
  const el = $('#mbody'); if (!el) return;
  const b = cur();
  if (!b) { el.innerHTML = ''; return; }
  switch (S.tab) {
    case 'overview': patchHTML(el, overviewHTML(b)); bindOverview(b); relayoutGames(); break;
    case 'games': renderHistory(el, b); break;
    case 'activity': renderActivity(el, b); break;
    case 'losses': renderLosses(el, b); break;
    case 'yaml': renderYAML(el, b); break;
    default: renderConfigTab(el, b, S.tab);
  }
}

// ---------- overview ----------
function overviewHTML(b) {
  const total = b.stats.wins + b.stats.losses + b.stats.draws;
  const score = total ? Math.round(100 * (b.stats.wins + b.stats.draws / 2) / total) : 0;
  const ratings = Object.entries(b.ratings || {}).sort((x, y) => y[1] - x[1]);
  const games = shownGames(b);
  return `
    <div class="card">
      <div class="stats">
        <div class="stat"><div class="v">${b.games.length}</div><div class="l">playing now</div></div>
        <div class="stat"><div class="v" style="color:var(--green)">${b.stats.wins}</div><div class="l">wins</div></div>
        <div class="stat"><div class="v" style="color:var(--red)">${b.stats.losses}</div><div class="l">losses</div></div>
        <div class="stat"><div class="v" style="color:var(--yellow)">${b.stats.draws}</div><div class="l">draws</div></div>
        <div class="stat"><div class="v">${score}%</div><div class="l">score</div></div>
        <div class="stat"><div class="v">${b.queue.length}</div><div class="l">queued challenges</div></div>
        <div class="stat" title="${esc(challengeBreakdown(b.challenges))}"><div class="v">${b.challenges?.sent || 0}</div><div class="l">challenges sent</div></div>
        ${b.started_at ? `<div class="stat"><div class="v" style="font-size:15px" data-since="${esc(b.started_at)}">${esc(since(b.started_at))}</div><div class="l">uptime</div></div>` : ''}
      </div>
      ${ratings.length ? `<div style="margin-top:12px" class="subtle">Ratings: ${ratings.map(([k, v]) => `${esc(k)} <b style="color:var(--text)">${v}</b>`).join(' · ')}</div>` : ''}
      <div style="margin-top:8px" class="subtle">Matchmaking: ${esc(b.matchmaking || 'n/a')}</div>
      ${b.challenges?.sent ? `<div style="margin-top:4px" class="subtle">Challenges sent: ${esc(challengeBreakdown(b.challenges))}</div>` : ''}
      ${b.tournaments && b.tournaments !== 'off' ? `<div style="margin-top:4px" class="subtle">Team arenas: ${esc(b.tournaments)}</div>` : ''}
    </div>
    <h3>Games in progress</h3>
    ${games.length ? `<div class="games${gamesLayout(games.length).wide ? ' wide' : ''}" style="${gamesLayoutStyle(games.length)}">${games.map((g) => gameHTML(b, g)).join('')}</div>` : `<div class="card empty">${b.status === 'running' ? 'Waiting for challenges…' : 'Bot is not running.'}</div>`}
    <div class="grid cols2" style="margin-top:16px">
      <div class="card"><h3>Challenge queue</h3>${challengeTable(b, b.queue, 'in')}</div>
      <div class="card"><h3>Outgoing challenges <button class="small" id="chBtn" style="float:right" ${b.status !== 'running' ? 'disabled' : ''}>${ic('swords')}Challenge someone</button></h3>${challengeTable(b, b.outgoing, 'out')}</div>
    </div>
    ${upcomingHTML(b)}
    <div class="card"><h3>Recent games</h3>${historyTable(b.recent.slice(0, 10), b, b.games)}</div>`;
}

// Bots whose "N more" fold the user opened: the overview is redrawn on
// every state update, and the fold must stay as they left it.
const UP_OPEN = new Set();

// The arenas of the bot's teams that are not over, to join or leave.
function upcomingHTML(b) {
  const list = b.upcoming || [], teams = b.arena_teams || [], running = b.status === 'running';
  const off = running ? '' : 'disabled';
  const site = (b.url || 'https://lichess.org/').replace(/\/$/, '');
  const row = (a) => {
    const started = new Date(a.starts_at) <= new Date();
    const when = started ? `in progress until ${new Date(a.finishes_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}` : `starts ${fmtStart(a.starts_at)}`;
    const what = [a.clock, a.variant !== 'standard' && a.variant, a.rated ? 'rated' : 'casual', plural(a.players, 'player'), a.team && `team ${a.team}`].filter(Boolean).join(' · ');
    const button = a.joined
      ? `<button class="small danger" data-arena="${esc(a.id)}" data-arena-name="${esc(a.name)}" ${off}>${ic('x')}Leave</button>`
      : `<button class="small" data-arena-join="${esc(a.id)}" ${off}>${ic('plus')}Join</button>`;
    return `<div class="up-row">
      <div class="up-what"><a href="${esc(a.url)}" target="_blank" rel="noopener">${esc(a.name)}</a>${a.joined ? ' <span class="up-in">joined</span>' : ''}
        <div class="subtle">${esc(when)} · ${esc(what)}</div>
        ${a.note ? `<div class="subtle">Not joined automatically: ${esc(a.note)}</div>` : ''}</div>
      ${button}
    </div>`;
  };
  const empty = !running ? 'Start the bot to list its teams’ arenas.'
    : teams.length ? 'No upcoming arenas in the bot’s teams.'
      : 'The bot’s teams have not been listed yet, or it is in none. Join a team to see its arenas here.';
  const rows = list.length
    ? list.slice(0, 8).map(row).join('') + (list.length > 8 ? `<details id="upMore" ${UP_OPEN.has(b.id) ? 'open' : ''}><summary class="subtle">${list.length - 8} more</summary>${list.slice(8).map(row).join('')}</details>` : '')
    : `<div class="empty">${empty}</div>`;
  return `<div class="card"><h3>Upcoming tournaments <button class="small" id="teamBtn" style="float:right" ${off}>${ic('plus')}Join a team</button></h3>
    ${teams.length ? `<div class="subtle" style="margin-bottom:6px">Teams: ${teams.map((t) => `<a href="${esc(site)}/team/${encodeURIComponent(t)}" target="_blank" rel="noopener">${esc(t)}</a>`).join(', ')}</div>` : ''}
    ${rows}
  </div>`;
}

function teamJoinModal(b) {
  modal(`<h2>Join a team</h2>
    <div class="row"><label for="tjTeam">Team</label><input id="tjTeam" autocomplete="off" placeholder="team id or lichess.org/team/… link">
      <div class="help">The bot’s lichess account joins the team, and the team’s arenas then show under Upcoming tournaments. The API token needs the team:write scope.</div></div>
    <div class="row"><label for="tjMsg">Message to the team’s leaders (optional)</label><input id="tjMsg" autocomplete="off" maxlength="2000">
      <div class="help">For a team that reviews requests: the bot is in once a leader accepts, and its arenas appear after that.</div></div>
    <div class="row"><label for="tjPass">Team password (optional)</label><input id="tjPass" type="password" autocomplete="off">
      <div class="help">Only for a team that asks for an entry code.</div></div>
    <div class="buttons"><button data-close>${ic('x')}Cancel</button><button class="primary" id="tjGo">${ic('plus')}Join</button></div>`, (m, close) => {
    $('#tjGo', m).onclick = async (ev) => {
      const team = $('#tjTeam', m).value.trim(), btn = ev.currentTarget;
      if (!team) { toast('Name the team', 'err'); return; }
      btn.disabled = true;
      try {
        const r = await act(() => api('POST', `/api/bots/${b.id}/teams`, { team, message: $('#tjMsg', m).value, password: $('#tjPass', m).value }));
        toast(`Joined team ${r.team}, or asked to. ${r.note || 'Its arenas are listed in a moment.'}`, 'ok');
      } catch { btn.disabled = false; return; }
      close();
    };
  });
}

// challengeBreakdown says how the challenges a bot sent went, e.g.
// "42 sent (40 by matchmaking) · 12 accepted (29%) · 25 declined · 5 not answered".
function challengeBreakdown(c) {
  if (!c || !c.sent) return 'No challenges sent yet';
  const other = Math.max(0, c.sent - c.accepted - c.declined);
  const parts = [`${c.sent} sent${c.matchmaking ? ` (${c.matchmaking} by matchmaking)` : ''}`,
    `${c.accepted} accepted (${Math.round(100 * c.accepted / c.sent)}%)`, `${c.declined} declined`];
  if (other) parts.push(`${other} withdrawn, timed out or waiting`);
  return parts.join(' · ');
}

function challengeTable(b, list, dir) {
  if (!list.length) return `<div class="empty">None</div>`;
  return `<table class="chal"><tr><th>${dir === 'in' ? 'From' : 'To'}</th><th>Game</th><th></th></tr>${list.map((c) => `
    <tr><td>${dir === 'in' ? `${playerHTML(b, c.title, c.challenger)} <span class="subtle">${c.rating || ''}</span>` : fullNameHTML(b, c.opponent)}</td>
    <td>${esc(c.rated ? 'rated' : 'casual')} ${esc(c.variant)} ${esc(c.time_control)}</td>
    <td style="text-align:right">${dir === 'in'
      ? `<button class="small" data-ch="${esc(c.id)}" data-act="accept">${ic('check')}Accept</button> <button class="small danger" data-ch="${esc(c.id)}" data-act="decline">${ic('x')}Decline</button>`
      : `<button class="small danger" data-ch="${esc(c.id)}" data-act="cancel">${ic('x')}Cancel</button>`}</td></tr>`).join('')}</table>`;
}

// Finished games, with games still in progress (live = snapshot games) on top.
function historyTable(list, b, live = []) {
  if (!list.length && !live.length) return `<div class="empty">No games yet</div>`;
  return histTableHTML(live.map((g) => liveRowHTML(g, b)).join('') + list.map((r) => doneRowHTML(r, b)).join(''));
}

// The rows of a history table; withBot adds a column naming the bot, for
// tables of several bots' games.
function histTableHTML(rows, withBot) {
  return `<table class="hist${withBot ? ' allbots' : ''}"><tr><th>Result</th>${withBot ? '<th>Bot</th>' : ''}<th>Opponent</th><th>Game</th><th>Moves</th><th>Rating</th><th>When</th></tr>${rows}</table>`;
}
const histGameLink = (b, g) => `<a href="${esc(siteOf(b))}/${esc(g.id)}/${esc(g.color)}" target="_blank" rel="noopener">${esc(g.rated ? 'rated' : 'casual')} ${esc(g.variant)} ${tcLabel(g)}</a>`;
const histBotCell = (b) => `<td><a href="/" class="hist-bot" data-gobot="${esc(b.id)}" title="Open ${esc(b.name)} in the control panel"><span class="key" style="background:${botColor(b.id)}"></span>${esc(b.name)}</a></td>`;

function liveRowHTML(g, b, withBot) {
  return `
    <tr class="liverow"><td><span class="pill playing">playing</span></td>${withBot ? histBotCell(b) : ''}
    <td>${playerHTML(b, g.opponent_title, g.opponent)} <span class="subtle">${g.opponent_rating || ''}</span></td>
    <td>${histGameLink(b, g)} <span class="subtle">as ${esc(g.color)} · ${g.my_turn ? 'our move' : 'their move'}${g.eval ? ` · eval ${esc(g.eval)}` : ''}</span>${openingLine(g)}</td>
    <td>${Math.ceil((g.moves || []).length / 2)}</td><td class="subtle">${g.rated ? g.rating || '' : 'casual'}</td><td class="subtle">started <span data-since="${esc(g.started_at)}">${esc(since(g.started_at))}</span> ago</td></tr>`;
}

function doneRowHTML(r, b, withBot) {
  const report = `/api/bots/${esc(b.id)}/${r.logged ? 'gamelog' : 'losses'}/${esc(r.id)}`;
  return `
    <tr><td><span class="pill ${esc(r.result)}">${esc(r.result)}</span></td>${withBot ? histBotCell(b) : ''}
    <td>${fullNameHTML(b, r.opponent)} <span class="subtle">${r.opponent_rating || ''}</span></td>
    <td>${histGameLink(b, r)} <span class="subtle">as ${esc(r.color)} · ${esc(r.status)}</span>${r.logged || r.result === 'loss' ? ` · <a href="${report}" target="_blank" rel="noopener" title="Debug report: trace of every move, clocks, engine output and a first diagnosis">report</a> <a href="${report}?download=1" class="subtle" title="Download the report">⤓</a>` : ''}${openingLine(r)}</td>
    <td>${Math.ceil(r.moves / 2)}</td><td style="white-space:nowrap">${ratingCell(r)}</td><td class="subtle">${esc(new Date(r.ended_at).toLocaleString())}</td></tr>`;
}

// ratingCell is our rating before a finished game and what the game changed
// it by. Lichess settles the change a moment after the game: until it is
// known the cell says so.
function ratingCell(r) {
  if (!r.rated || r.result === 'aborted') return '<span class="subtle">casual</span>';
  const d = r.rating_diff;
  if (d === undefined || d === null) {
    const fresh = Date.now() - new Date(r.ended_at).getTime() < 120000;
    return `<span class="subtle" title="${fresh ? 'Waiting for lichess to settle the rating change' : 'Rating change unknown'}">${r.rating || ''} ${fresh ? '…' : ''}</span>`;
  }
  return `<span class="subtle">${r.rating || ''}</span> ${ratingDiffHTML(d)}`;
}

function ratingDiffHTML(d) {
  const cls = d > 0 ? 'up' : d < 0 ? 'down' : '';
  return `<span class="rdiff ${cls}">${d > 0 ? '+' : d < 0 ? '−' : '±'}${Math.abs(d)}</span>`;
}

// openingLine is a history row's opening name, on a line of its own.
function openingLine(g) {
  return g.opening ? `<div class="subtle opening">${esc(g.opening)}</div>` : '';
}

// tcLabel is a game's time control and speed, e.g. "3+2 blitz"; games
// recorded before the time control was kept show the speed alone.
function tcLabel(g) {
  return `${g.time_control ? esc(g.time_control) + ' ' : ''}${esc(g.speed)}`;
}

// materialHTML goes beside a player's name ('w' or 'b'): the pieces they have
// more of than the other side, and by how many points they lead. Even trades
// cancel out.
const PIECE_POINTS = { q: ['queen', 9], r: ['rook', 5], b: ['bishop', 3], n: ['knight', 3], p: ['pawn', 1] };
function materialHTML(g, side) {
  const pieces = g.fen ? g.fen.split(' ')[0] : '';
  const count = (ch) => pieces.split(ch).length - 1;
  let icons = '', lead = 0;
  const names = [];
  for (const [t, [name, pts]] of Object.entries(PIECE_POINTS)) {
    const d = (count(t.toUpperCase()) - count(t)) * (side === 'w' ? 1 : -1);
    lead += d * pts;
    if (d <= 0) continue;
    icons += `<span>${`<i class="${t}"></i>`.repeat(d)}</span>`;
    names.push(`${d} ${name}${d > 1 ? 's' : ''}`);
  }
  const title = names.length ? ` title="Up ${names.join(', ')}"` : '';
  return `<div class="material"${title}>${icons}${lead > 0 ? `<b>+${lead}</b>` : ''}</div>`;
}

// h2hHTML is the history with the opponent as lichess draws it: the last
// games, oldest first, then the score of the current match and of all games.
// Each game is one column with both results. Newest come first in the markup:
// the row fills from the right and games that do not fit wrap out of sight.
// Dots stand in for games not played yet, so the table is always full width.
const H2H_GAMES = 20;
const fmtPoints = (n) => `${n === 0.5 ? '' : Math.floor(n)}${n % 1 ? '½' : ''}`;
function h2hHTML(b, g) {
  const h = g.h2h;
  if (!h) return '';
  const base = (b.url || 'https://lichess.org/').replace(/\/$/, '');
  const mark = { win: ['1', 'w'], loss: ['0', 'l'], draw: ['½', 'd'] };
  const games = [...(h.games || [])].reverse().map((x) => {
    const [us, them] = { win: [mark.win, mark.loss], loss: [mark.loss, mark.win] }[x.result] || [mark.draw, mark.draw];
    return `<a href="${esc(base)}/${esc(x.id)}" target="_blank" rel="noopener" title="${esc({ win: 'Won', loss: 'Lost' }[x.result] || 'Drawn')}"><i class="${them[1]}">${them[0]}</i><i class="${us[1]}">${us[0]}</i></a>`;
  }).join('') + '<span><i>·</i><i>·</i></span>'.repeat(Math.max(0, H2H_GAMES - (h.games || []).length));
  const score = (s, cls, title) => {
    if (!s) return '';
    const c = (a, z) => (a > z ? 'w' : a < z ? 'lost' : 'd');
    return `<div class="h2h-score ${cls}" title="${title}"><b class="${c(s.them, s.us)}">${fmtPoints(s.them)}</b><b class="${c(s.us, s.them)}">${fmtPoints(s.us)}</b></div>`;
  };
  return `<div class="h2h" aria-label="Match history">
      <div class="h2h-games">${games}</div>
      ${score(h.match, 'match', 'Score of the current match')}
      <div class="h2h-names"><span>${playerHTML(b, g.opponent_title, g.opponent)}</span><span>${playerHTML(b, b.title, b.username)}</span></div>
      ${score(h.score, 'total', 'Score over all games')}
    </div>`;
}

function gameHTML(b, g) {
  const flip = g.color === 'black';
  // An earlier position picked from the move list, or the game as it stands.
  const at = viewedPly(g), past = at < (g.moves || []).length;
  const shown = past ? g.moves.slice(0, at) : g.moves;
  const fen = past ? fenAfter(g, at) || g.fen : g.fen;
  const last = shown && shown.length ? shown[shown.length - 1] : '';
  const board = g.fen ? boardHTML(fen, flip, last, g.id, shown) : `<div class="nofen">${esc(g.variant)} — live board unavailable for this variant<br><br>${esc((g.moves || []).slice(-12).join(' '))}</div>`;
  const myClock = g.color === 'white' ? 'w' : 'b';
  const oppClock = myClock === 'w' ? 'b' : 'w';
  const whiteToMove = sideToMove(g) === 'w';
  const clock = (side) => { if (g.correspondence) return ''; const on = (side === 'w') === whiteToMove && g.status === 'started' && g.moves.length >= 2; return `<span class="clock ${on ? 'active' : ''}" data-clock="${esc(g.id)}:${side}">${fmtClock(clockLeft(g, side, on))}</span>`; };
  const chat = (g.chat || []).slice(-30);
  return `<div class="game${gameCardClass(g)}">
    <div class="g-main">
    <div class="players"><span class="who">${playerHTML(b, g.opponent_title, g.opponent)} <span class="subtle">${g.opponent_rating || ''}</span></span>${materialHTML(g, oppClock)}${clock(oppClock)}</div>
    ${boardWrapHTML(g, board)}
    <div class="players"><span class="who">${playerHTML(b, '', b.username)} <span class="subtle">${g.rating || ''} (${esc(g.color)})</span></span>${materialHTML(g, myClock)}${clock(myClock)}</div>
    </div>
    <div class="g-side">
    <div class="info">
      <a href="${esc(g.url)}" target="_blank" rel="noopener">${esc(g.rated ? 'rated' : 'casual')} ${esc(g.variant)} ${tcLabel(g)}</a>
      <span>${g.ended ? 'game over' : g.my_turn ? 'my move' : 'their move'}</span>
      ${g.opening ? `<span class="opening" title="${esc(g.opening)}">${esc(g.opening)}</span>` : ''}
      ${g.move_source && g.move_source !== 'engine' ? `<span>last move: ${esc(g.move_source)}</span>` : ''}
      <span>move ${Math.floor((g.moves || []).length / 2) + 1}</span>
    </div>
    ${moveListHTML(g)}
    ${h2hHTML(b, g)}
    ${engineStatsHTML(g.live)}
    <div class="chat" data-chat="${esc(g.id)}">${chat.length ? chat.map((c) => `<div><span class="room">[${esc(c.room === 'spectator' ? 'spec' : 'game')}]</span> <b>${esc(c.username)}</b>: ${esc(c.text)}</div>`).join('') : '<span class="subtle">No chat</span>'}</div>
    ${g.ended ? '' : `<form class="chatform" data-game="${esc(g.id)}">
      <select name="room"><option value="player">game</option><option value="spectator">spectators</option></select>
      <input name="text" placeholder="Say something…" data-keep="chat-${esc(g.id)}" autocomplete="off"><button aria-label="Send message">${ic('send')}Send</button>
    </form>
    <div class="actions">
      ${(g.moves || []).length < 2 ? `<button class="small" data-game-act="abort" data-g="${esc(g.id)}">${ic('ban')}Abort</button>` : ''}
      <button class="small" data-game-act="reload-engine" data-g="${esc(g.id)}" title="Restart the engine with the current engine settings">${ic('refresh')}Reload engine</button>
      <button class="small danger" data-game-act="resign" data-g="${esc(g.id)}">${ic('flag')}Resign</button>
    </div>`}
    </div>
  </div>`;
}

// Overview game cards fill the space like the TV page. Cards with room for
// a 300px+ board and the engine stats, chat and buttons beside it ("wide")
// are laid out to fit the screen, biggest boards first: one game gets the
// whole pane. Otherwise the cards stack their details under the board, in
// as many columns as keep boards at 300px or more, all in one row when they
// fit, scrolling for the rest.
const GAME_PAD_X = 26; // card padding and border
const GAME_PLAYERS_Y = 102; // the two player rows, the W/D/L bar and card padding around the board
const GAME_SIDE_W = 360; // the details column beside the board
const GAME_GAP = 16;
const GAME_MIN_BOARD = 300;
function gamesLayout(n) {
  const main = $('.main');
  const cs = main && getComputedStyle(main);
  const W = main ? main.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight) : 900;
  const H = Math.max((main ? main.clientHeight : 800) - 90, 300);
  n = Math.max(n, 1);
  let best = null;
  for (let cols = 1; cols <= n; cols++) {
    const rows = Math.ceil(n / cols);
    const colW = (W - GAME_GAP * (cols - 1)) / cols;
    const rowH = (H - GAME_GAP * (rows - 1)) / rows;
    const board = Math.floor(Math.min(colW - GAME_PAD_X - GAME_SIDE_W - GAME_GAP, rowH - GAME_PLAYERS_Y));
    if (board >= GAME_MIN_BOARD && (!best || board > best.board)) best = { cols, board, wide: true };
  }
  if (best) return best;
  const fits = (cols) => (W - GAME_GAP * (cols - 1)) / cols - GAME_PAD_X >= GAME_MIN_BOARD;
  let cols = 1;
  while (cols < n && fits(cols + 1)) cols++;
  const board = Math.floor(Math.min((W - GAME_GAP * (cols - 1)) / cols - GAME_PAD_X, Math.max(H - GAME_PLAYERS_Y, GAME_MIN_BOARD)));
  return { cols, board, wide: false };
}
function gamesLayoutStyle(n) {
  const l = gamesLayout(n);
  return `--g-cols:${l.cols};--g-board:${l.board}px`;
}
function relayoutGames() {
  const el = $('.games'); const b = cur();
  const n = b ? shownGames(b).length : 0;
  if (!el || !n) return;
  const l = gamesLayout(n);
  el.classList.toggle('wide', l.wide);
  el.style.cssText = gamesLayoutStyle(n);
}
window.addEventListener('resize', relayoutGames);

// Live engine search statistics for a game card.
function fmtCount(n) {
  if (!n) return '–';
  if (n >= 1e9) return `${(n / 1e9).toFixed(2)}G`;
  if (n >= 1e6) return `${(n / 1e6).toFixed(2)}M`;
  if (n >= 1e4) return `${(n / 1e3).toFixed(1)}k`;
  return String(n);
}
// Hash table use (UCI hashfull, per mille) as a percentage with a fill bar.
function hashHTML(hashfull) {
  // The bar is always there, empty without a figure, so the cell keeps its height.
  if (!hashfull) return '–<div class="hashbar"><div style="width:0"></div></div>';
  const pct = Math.min(Math.max(hashfull / 10, 0), 100);
  return `${pct.toFixed(1)}%<div class="hashbar${pct >= 90 ? ' full' : ''}" role="meter" aria-label="hash table use" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${pct.toFixed(1)}"><div style="width:${pct}%"></div></div>`;
}

// The card keeps the same rows and cells whatever the search reports ("–"
// when there is nothing), and every row stays on one line, so it never
// changes height while a game is on.
function engineStatsHTML(st) {
  st = st || { mode: 'idle' };
  const mode = st.mode === 'thinking' ? '<span class="estat-mode on">● thinking</span>'
    : st.mode === 'pondering' ? `<span class="estat-mode pon">● pondering${st.ponder_move ? ` on ${esc(st.ponder_move)}` : ''}</span>`
      : `<span class="estat-mode">${st.depth || st.nodes ? 'idle · last search' : 'waiting for the first search'}</span>`;
  const cell = (label, v) => `<div><div class="l">${label}</div><div class="v">${v}</div></div>`;
  const syz = st.telemetry?.syzygy_pieces;
  return `<div class="estats">
    <div class="estat-head">Engine ${mode}</div>
    <div class="estat-grid">
      ${cell('eval', esc(st.eval || '–'))}
      ${cell('depth', st.depth ? `${st.depth}${st.seldepth ? `/${st.seldepth}` : ''}` : '–')}
      ${cell('nodes', fmtCount(st.nodes))}
      ${cell('speed', st.nps ? `${fmtCount(st.nps)}/s` : '–')}
      ${cell('time', st.time ? `${(st.time / 1000).toFixed(1)}s` : '–')}
      ${cell('hash', hashHTML(st.hashfull))}
      ${cell('threads', st.threads || '–')}
      ${cell('tb hits', fmtCount(st.tbhits))}
      ${cell('syzygy', syz ? `${syz}-man${st.tbhits ? ' <span class="tb-on">●</span>' : ''}` : '–')}
    </div>
    <div class="estat-pv"><span class="l">pv</span> ${st.pv && st.pv.length ? esc(st.pv.join(' ')) : '<span class="subtle">–</span>'}</div>
    ${telemetryHTML(st)}
  </div>`;
}

// Extra rows from engine telemetry (Esper's Telemetry option): the book the
// last move came from, the time manager's budget, where the search is
// spending its nodes and how deep each thread is. An engine with telemetry
// always gets all four rows.
const BOOK_SOURCES = { prep: 'own preparation', hand: 'hand-picked', book: 'book' };
function fmtSecs(ms) { return ms >= 10000 ? `${(ms / 1000).toFixed(0)}s` : `${(ms / 1000).toFixed(1)}s`; }
function telemetryHTML(st) {
  const t = st.telemetry;
  if (!t || !t.enabled) return '';
  const row = (label, body, title, cls = '') => `<div class="estat-tel${cls}"${title ? ` title="${esc(title)}"` : ''}><span class="l">${label}</span><span class="tel-body">${body}</span></div>`;
  const none = '<span class="subtle">–</span>';
  const plural = (n) => `${n} book move${n === 1 ? '' : 's'} this game`;
  const book = t.book
    ? `<span class="tel-book">${esc(t.book.book || 'book')}</span> <span class="subtle">· ${esc(BOOK_SOURCES[t.book.source] || t.book.source || '')}${t.book_moves ? ` · ${plural(t.book_moves)}` : ''}</span>`
    : t.book_moves ? `<span class="subtle">out of book · ${plural(t.book_moves)}</span>` : none;
  // Two lines: the figures, then the bar across the card. The bar is there
  // (empty) without figures too, so the row keeps its height.
  let budget = `${none}<span class="tmbar"></span>`;
  if (t.time && t.time.hard) {
    const tm = t.time, hard = tm.hard, used = Math.min(st.time || 0, hard);
    const at = (ms) => `${Math.min(ms / hard * 100, 100).toFixed(1)}%`;
    const text = tm.fixed ? `fixed ${fmtSecs(hard)}`
      : `${tm.target ? `target ${fmtSecs(tm.target)} · ` : ''}soft ${fmtSecs(tm.soft)} · hard ${fmtSecs(hard)}`;
    budget = `<span class="tel-text">${text}</span><span class="tmbar"><span class="used" style="width:${at(used)}"></span>${tm.fixed ? '' : `<i class="soft" style="left:${at(tm.soft)}"></i>`}${tm.target && !tm.fixed ? `<i class="target" style="left:${at(tm.target)}"></i>` : ''}</span>`;
  }
  const effort = t.root && t.root.length
    ? t.root.map((r) => `<span class="tel-move">${esc(r.move)} <b>${r.effort}%</b>${r.eval ? ` <span class="subtle">${esc(r.eval)}</span>` : ''}</span>`).join('')
    : none;
  const depths = t.thread_depths && t.thread_depths.length ? `<span class="tel-depths">${t.thread_depths.map((d) => esc(d)).join(' ')}</span>` : none;
  return row('book', book, 'The book the last move was played from')
    + row('budget', budget, 'Time manager: the search aims for the target (green mark), stops after soft (yellow mark) once an iteration completes, and never passes hard (the end of the bar). The bar fills with time spent.', ' two')
    + row('effort', effort, 'Share of the search spent on each root move')
    + row('depths', depths, 'Completed depth of each search thread');
}

function sideToMove(g) {
  if (g.fen) return g.fen.split(' ')[1] || 'w';
  const n = (g.moves || []).length;
  return n % 2 === 0 ? 'w' : 'b';
}

function bindOverview(b) {
  $$('[data-arena]').forEach((n) => n.onclick = () => {
    if (!confirm(`Leave ${n.dataset.arenaName}? Auto-join won't rejoin it.`)) return;
    act(() => api('POST', `/api/bots/${b.id}/arenas/${encodeURIComponent(n.dataset.arena)}/leave`, {}), 'Left arena');
  });
  $$('[data-arena-join]').forEach((n) => n.onclick = () => {
    n.disabled = true;
    act(() => api('POST', `/api/bots/${b.id}/arenas/${encodeURIComponent(n.dataset.arenaJoin)}/join`, {}), 'Joined arena').catch(() => { n.disabled = false; });
  });
  if ($('#teamBtn')) $('#teamBtn').onclick = () => teamJoinModal(b);
  if ($('#upMore')) $('#upMore').ontoggle = (ev) => { if (ev.currentTarget.open) UP_OPEN.add(b.id); else UP_OPEN.delete(b.id); };
  $$('[data-ch]').forEach((n) => n.onclick = () => act(() => api('POST', `/api/bots/${b.id}/challenges/${n.dataset.ch}/${n.dataset.act}`, {})));
  $$('[data-game-act]').forEach((n) => n.onclick = () => {
    const what = n.dataset.gameAct === 'reload-engine' ? `Reload the engine in game ${n.dataset.g}? A search in progress starts over.` : `${n.dataset.gameAct} game ${n.dataset.g}?`;
    if (!confirm(what)) return;
    act(() => api('POST', `/api/bots/${b.id}/games/${n.dataset.g}/${n.dataset.gameAct}`, {}));
  });
  $$('form.chatform').forEach((f) => f.onsubmit = async (ev) => {
    ev.preventDefault();
    const text = f.text.value.trim(); if (!text) return;
    await act(() => api('POST', `/api/bots/${b.id}/games/${f.dataset.game}/chat`, { text, room: f.room.value }));
    f.text.value = '';
  });
  $$('.chat').forEach((c) => c.scrollTop = c.scrollHeight);
  bindMoveLists();
  const cb = $('#chBtn'); if (cb) cb.onclick = () => challengeModal(b);
}

// ---------- board ----------
// Pieces are SVG in the classic outlined Staunton style, after Colin M. L.
// Burnett's set (BSD licence), on a 45×45 grid: `body` is filled with the piece's colour and outlined,
// `lines` are detail strokes drawn dark on white pieces and light on black.
const PIECE_SVG = {
  p: {
    body: 'M11.5 39.5h22c0-2.2-1.3-3.6-3.3-3.6H14.8c-2 0-3.3 1.4-3.3 3.6zM14.6 35.9c.4-5.6 3.4-9.4 5.4-11.4h5c2 2 5 5.8 5.4 11.4zM17.4 24.5c0-1.3 1-2.2 2.3-2.2h5.6c1.3 0 2.3.9 2.3 2.2zM22.5 22.3a5.6 5.6 0 1 0 0-11.2a5.6 5.6 0 1 0 0 11.2z',
    lines: '',
  },
  r: {
    body: 'M9.5 39.5h26v-3.3h-26zM12 36.2l.6-4h19.8l.6 4zM14.2 32.2l1-14h14.6l1 14zM12.4 18.2l-.4-3.2h21l-.4 3.2zM11.5 15V8.5h4.2v2.6h4.6V8.5h4.4v2.6h4.6V8.5h4.2V15z',
    lines: 'M12.6 32.2h19.8M15.2 18.2h14.6',
  },
  n: {
    body: 'M22 10c10.5 1 16.5 8 16 29H15c0-9 10-6.5 8-21M24 18c.4 2.9-5.6 7.4-8 9-3 2-2.8 4.3-5 4-1-.9 1.4-3 0-3-1 0 .2 1.2-1 2-1 0-4 1-4-4 0-2 6-12 6-12s1.9-1.9 2-3.5c-.7-1-.5-2-.5-3 1-1 3 2.5 3 2.5h2s.8-2 2.5-3c1 0 1 3 1 3',
    lines: 'M9.5 25.5a.5.5 0 1 1-1 0a.5.5 0 1 1 1 0zM15 15.5a.5 1.5 30 1 1-1-.9a.5 1.5 30 1 1 1 .9zM24.6 10.4l-.5 1.5.5.2c3.1 1 5.6 2.5 7.8 6.8s3.3 10.8 2.8 20.6l-.1.5h2.3v-.5c.5-10.1-.9-16.9-3.3-21.6-2.5-4.7-6-6.7-9.2-7.3-.5-.1-.3-.2-.3-.2z',
  },
  b: {
    body: 'M10 39.5c3.4-1 9-.2 12.5-2.2 3.5 2 9.1 1.2 12.5 2.2l-.9 1.6c-3-.9-8.2 0-11.6-1.8-3.4 1.8-8.6.9-11.6 1.8zM15.2 36.5c2.3 1.6 12.3 1.6 14.6 0 .5-1.6 0-2.3 0-2.3 0-2.6-2.5-4-2.5-4 5.5-1.6 6-11.5-4.8-15.4-10.8 3.9-10.3 13.8-4.8 15.4 0 0-2.5 1.4-2.5 4 0 0-.5.7 0 2.3zM25 10.5a2.5 2.5 0 1 1-5 0a2.5 2.5 0 1 1 5 0z',
    lines: 'M17.7 30.2h9.6M15.2 34.2h14.6M22.5 18v5M20 20.5h5',
  },
  q: {
    body: 'M9 13.5a2 2 0 1 1-4 0a2 2 0 1 1 4 0zM16.5 10.5a2 2 0 1 1-4 0a2 2 0 1 1 4 0zM24.5 9a2 2 0 1 1-4 0a2 2 0 1 1 4 0zM32.5 10.5a2 2 0 1 1-4 0a2 2 0 1 1 4 0zM40 13.5a2 2 0 1 1-4 0a2 2 0 1 1 4 0zM9 26c8.5-1.5 21-1.5 27 0l2.5-12.5L31 25l-.3-14.1-5.2 13.6-3-14.5-3 14.5-5.2-13.6L14 25 6.5 13.5zM9 26c0 2 1.5 2 2.5 4 1 1.5 1 1 .5 3.5-1.5 1-1.5 2.5-1.5 2.5-1.5 1.5.5 2.5.5 2.5 6.5 1 16.5 1 23 0 0 0 1.5-1 0-2.5 0 0 .5-1.5-1-2.5-.5-2.5-.5-2 .5-3.5 1-2 2.5-2 2.5-4-8.5-1.5-18.5-1.5-27 0z',
    lines: 'M11.5 30c3.5-1 18.5-1 22 0M12 33.5c6-1 15-1 21 0M11 38.5c6 1 17 1 23 0',
  },
  k: {
    body: 'M22.5 11.6V6M20 8h5M22.5 25s4.5-7.5 3-10.5c0 0-1-2.5-3-2.5s-3 2.5-3 2.5c-1.5 3 3 10.5 3 10.5M12.5 37c5.5 3.5 14.5 3.5 20 0v-7s9-4.5 6-10.5c-4-6.5-13.5-3.5-16 4V27v-3.5c-2.5-7.5-12-10.5-16-4-3 6 6 10.5 6 10.5z',
    lines: 'M12.5 30c5.5-3 14.5-3 20 0M12.5 33.5c5.5-3 14.5-3 20 0M12.5 37c5.5-3 14.5-3 20 0',
  },
};

// The view box fits every piece with its outline, and centres the set: a
// tighter one cut the bishop's base off and sat all pieces low.
// One data: URL per piece, e.g. PIECE_URL.wk; also set as CSS classes.
const PIECE_URL = {};
(() => {
  let css = '';
  for (const [t, d] of Object.entries(PIECE_SVG)) {
    // Flat silhouette for the material row, coloured by CSS.
    const shape = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="3.5 4.5 38 38"><path d="${d.body}" stroke="#000" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg>`;
    const mask = `url("data:image/svg+xml,${encodeURIComponent(shape)}") center / contain no-repeat`;
    css += `.material .${t}{-webkit-mask:${mask};mask:${mask}}`;
    for (const c of ['w', 'b']) {
      const fill = c === 'w' ? '#fff' : '#111', line = c === 'w' ? '#111' : '#ececec';
      // The king's cross is open strokes: fill none there.
      const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="3.5 4.5 38 38"><g stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5">`
        + `<path d="${d.body}" fill="${fill}" stroke="#111"/>`
        + (d.lines ? `<path d="${d.lines}" fill="${t === 'n' ? line : 'none'}" stroke="${line}"${t === 'n' ? ' stroke-width="1"' : ''}/>` : '')
        + '</g></svg>';
      PIECE_URL[c + t] = `url("data:image/svg+xml,${encodeURIComponent(svg)}")`;
      css += `.board .pc.${c}${t}{background-image:${PIECE_URL[c + t]}}`;
    }
  }
  const st = document.createElement('style');
  st.textContent = css;
  document.head.appendChild(st);
})();

function fenGrid(fen) {
  return fen.split(' ')[0].split('/').map((row) => {
    const r = [];
    for (const ch of row) {
      if (/\d/.test(ch)) for (let i = 0; i < +ch; i++) r.push(null); else r.push(ch);
    }
    return r;
  });
}

// key identifies the board across renders (a game id), so a change of
// position can be animated (see animateBoards); moves are the game's moves
// in UCI, which say how it changed.
const boardGame = new Map(); // key -> moves of the board last rendered
function boardHTML(fen, flip, lastMove, key, moves) {
  const grid = fenGrid(fen);
  if (key) boardGame.set(key, moves || null);
  const hl = new Set();
  if (lastMove && lastMove.length >= 4) { hl.add(lastMove.slice(0, 2)); hl.add(lastMove.slice(2, 4)); }
  let html = `<div class="board"${key ? ` data-board="${esc(key)}" data-fen="${esc(fen)}" data-flip="${flip ? 1 : 0}"` : ''}>`;
  for (let i = 0; i < 8; i++) {
    for (let j = 0; j < 8; j++) {
      const rank = flip ? i : 7 - i; const file = flip ? 7 - j : j;
      const p = grid[7 - rank] ? grid[7 - rank][file] : null;
      const sq = 'abcdefgh'[file] + (rank + 1);
      const light = (rank + file) % 2 === 1;
      const coords = (j === 7 ? `<span class="coord rank">${rank + 1}</span>` : '') + (i === 7 ? `<span class="coord file">${'abcdefgh'[file]}</span>` : '');
      const pc = p ? `<i class="pc ${p === p.toUpperCase() ? 'w' : 'b'}${p.toLowerCase()}" data-sq="${sq}"></i>` : '';
      html += `<div class="sq ${light ? 'l' : 'd'}${hl.has(sq) ? ' hl' : ''}">${coords}${pc}</div>`;
    }
  }
  return html + '</div>';
}

// ---------- move animation ----------
// Boards are re-rendered from scratch, so each render is compared with what
// the same board showed before: every piece that ended up on another square
// slides there from where it was. A render while a slide is running picks it
// up where it was. Updates come a few times a second, so one can bring
// several moves (an instant reply, two bots blitzing): the moves played
// since are replayed to see where each piece went. Without them (a takeback,
// a variant) the two positions are compared instead.
const MOVE_MS = 240;
const MAX_REPLAY = 8; // plies; more is a jump, shown as it is
const boardSeen = new Map(); // key -> { fen, flip, moves, slides: [{ to, dx, dy }], start }

const sqIdx = (s) => ({ f: s.charCodeAt(0) - 97, r: s.charCodeAt(1) - 49 });
const sqName = (f, r) => 'abcdefgh'[f] + (r + 1);

// slidesByMoves replays moves (UCI) on the position fen and returns where
// each piece that moved went, or null when a move makes no sense there.
function slidesByMoves(fen, moves) {
  const at = replayMoves(fen, moves);
  if (!at) return null;
  const out = [];
  for (const [sq, pc] of Object.entries(at)) {
    if (sq === pc.from) continue;
    const a = sqIdx(pc.from), b = sqIdx(sq);
    out.push({ to: sq, df: a.f - b.f, dr: a.r - b.r });
  }
  return out;
}

// replayMoves plays moves (UCI) on the position fen and returns what stands
// where afterwards (square -> { p: piece, from: its square in fen }), or
// null when a move makes no sense there.
function replayMoves(fen, moves) {
  const g = fenGrid(fen);
  const at = {};
  for (let r = 0; r < 8; r++) for (let f = 0; f < 8; f++) { const p = g[7 - r]?.[f]; if (p) at[sqName(f, r)] = { p, from: sqName(f, r) }; }
  for (const m of moves) {
    if (!/^[a-h][1-8][a-h][1-8][qrbnk]?$/.test(m)) return null;
    const from = m.slice(0, 2), to = m.slice(2, 4), pc = at[from];
    if (!pc) return null;
    const a = sqIdx(from), b = sqIdx(to), white = pc.p === pc.p.toUpperCase(), kind = pc.p.toLowerCase();
    const own = at[to] && (at[to].p === at[to].p.toUpperCase()) === white;
    delete at[from];
    if (kind === 'k' && (own || Math.abs(b.f - a.f) === 2)) {
      // Castling: e1g1, or the king onto its own rook (Chess960).
      const short = b.f > a.f;
      const rookFrom = own ? to : sqName(short ? 7 : 0, a.r);
      const rook = at[rookFrom];
      delete at[rookFrom];
      at[sqName(short ? 6 : 2, a.r)] = pc;
      if (rook) at[sqName(short ? 5 : 3, a.r)] = rook;
      continue;
    }
    if (kind === 'p' && a.f !== b.f && !at[to]) delete at[sqName(b.f, a.r)]; // en passant
    if (m.length === 5) pc.p = white ? m[4].toUpperCase() : m[4];
    at[to] = pc;
  }
  return at;
}

// ---------- move list ----------
// Each game card lists the game's moves. Picking one shows the position
// after it on the card's board, which then stays there while the game goes
// on; "Live" (or picking the latest move) follows the game again.
const START_FEN = 'rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1';
const pickedPly = new Map(); // game id -> moves played in the position shown; none: live
const mlShown = new Map(); // game id -> the move and move count its list was last scrolled for

// viewedPly is how many of the game's moves the card's board shows.
function viewedPly(g) {
  const n = (g.moves || []).length, p = pickedPly.get(g.id);
  return p == null || p >= n || !canPickMoves(g) ? n : Math.max(p, 0);
}
const canPickMoves = (g) => !!g.fen && (g.san || []).length === (g.moves || []).length && (g.moves || []).length > 0;

// fenAfter is the position after the first n moves (the pieces only, which
// is all a board shows), or '' when the moves cannot be followed.
function fenAfter(g, n) {
  const at = replayMoves(g.initial_fen || START_FEN, g.moves.slice(0, n));
  if (!at) return '';
  const rows = [];
  for (let r = 7; r >= 0; r--) {
    let row = '', gap = 0;
    for (let f = 0; f < 8; f++) {
      const pc = at[sqName(f, r)];
      if (!pc) { gap++; continue; }
      row += (gap || '') + pc.p; gap = 0;
    }
    rows.push(row + (gap || ''));
  }
  return rows.join('/');
}

function moveListHTML(g) {
  if (!canPickMoves(g)) return '';
  const n = g.moves.length, at = viewedPly(g), id = esc(g.id);
  // A game from a position with Black to move starts on Black's half of a row.
  const first = (g.initial_fen || START_FEN).split(' ');
  const off = first[1] === 'b' ? 1 : 0, no = (+first[5] || 1) - 1;
  // A move number stays on the line of its moves.
  let rows = '';
  for (let i = 0; i < n; i++) {
    const k = i + off, opens = k % 2 === 0 || i === 0;
    if (opens) rows += `<span class="ml-row"><span class="ml-no">${no + Math.floor(k / 2) + 1}${k % 2 ? '…' : '.'}</span>`;
    rows += `<button type="button" class="ml-mv${at === i + 1 ? ' on' : ''}" data-ply="${i + 1}" data-g="${id}">${esc(g.san[i])}</button>`;
    if (k % 2 === 1 || i === n - 1) rows += '</span>';
  }
  const nav = (ply, icon, label, off) => `<button type="button" class="ml-nav" data-ply="${ply}" data-g="${id}" title="${label}" aria-label="${label}"${off ? ' disabled' : ''}>${ic(icon)}</button>`;
  return `<div class="movelist${at < n ? ' past' : ''}" data-moves="${id}" data-at="${at}" data-n="${n}">
    <div class="ml-head"><span>${at < n ? `Showing move ${at} of ${n}` : 'Moves'}</span>
      ${at < n ? `<button type="button" class="small ml-live" data-ply="${n}" data-g="${id}">${ic('play')}Live</button>` : ''}
      <span class="ml-navs">${nav(0, 'skip-back', 'Start position', at === 0)}${nav(at - 1, 'chevron-left', 'Previous move', at === 0)}${nav(at + 1, 'chevron-right', 'Next move', at >= n)}${nav(n, 'skip-forward', 'Latest move', at >= n)}</span></div>
    <div class="ml-moves" tabindex="0" aria-label="Moves; arrow keys step through them">${rows}</div>
  </div>`;
}

// pickMove shows the position after ply moves of game id; the latest (or
// beyond) is the live game again.
function pickMove(id, ply) {
  const g = (cur()?.games || []).find((x) => x.id === id) || [...endedGames.values()].map((e) => e.g).find((x) => x.id === id);
  const n = g ? (g.moves || []).length : 0;
  if (ply >= n) pickedPly.delete(id); else pickedPly.set(id, Math.max(ply, 0));
  renderBody();
}

function bindMoveLists() {
  $$('.movelist [data-ply]').forEach((b) => b.onclick = () => pickMove(b.dataset.g, +b.dataset.ply));
  $$('.movelist').forEach((ml) => {
    const box = $('.ml-moves', ml), at = +ml.dataset.at, n = +ml.dataset.n, id = ml.dataset.moves;
    box.onkeydown = (ev) => {
      const to = { ArrowLeft: at - 1, ArrowRight: at + 1, ArrowUp: 0, ArrowDown: n, Home: 0, End: n }[ev.key];
      if (to == null) return;
      ev.preventDefault();
      pickMove(id, to);
    };
    // Keep the move shown in sight (the latest one while live), whenever it
    // changes: between changes the list can be scrolled freely.
    const key = `${at}/${n}`;
    // (_placed: a list element made anew starts at the top, whatever the map says.)
    if (mlShown.get(id) === key && box._placed) return;
    mlShown.set(id, key);
    box._placed = true;
    const on = $('.ml-mv.on', box);
    if (!on) { box.scrollTop = 0; return; }
    const br = box.getBoundingClientRect(), r = on.getBoundingClientRect();
    const top = r.top - br.top + box.scrollTop, bottom = top + r.height;
    if (top < box.scrollTop + 4) box.scrollTop = top - 4;
    else if (bottom > box.scrollTop + box.clientHeight - 4) box.scrollTop = bottom - box.clientHeight + 4;
  });
}

// slidesByDiff guesses the moves from the two positions alone.
function slidesByDiff(prevFen, fen) {
  const a = fenGrid(prevFen), b = fenGrid(fen);
  const gone = [], came = [];
  for (let r = 0; r < 8; r++) {
    for (let f = 0; f < 8; f++) {
      const p = a[r]?.[f] || null, q = b[r]?.[f] || null;
      if (p === q) continue;
      const sq = { f, r: 7 - r };
      if (p) gone.push({ ...sq, p });
      if (q) came.push({ ...sq, p: q });
    }
  }
  if (!came.length || came.length > 4) return [];
  const out = [];
  for (const c of came) {
    const same = (g) => g.p === c.p;
    // A promoted piece comes from a pawn of its colour.
    const pawn = (g) => g.p === (c.p === c.p.toUpperCase() ? 'P' : 'p');
    const from = gone.filter(same).concat(gone.filter(pawn))
      .sort((x, y) => Math.hypot(x.f - c.f, x.r - c.r) - Math.hypot(y.f - c.f, y.r - c.r))[0];
    if (!from) continue;
    gone.splice(gone.indexOf(from), 1);
    out.push({ to: sqName(c.f, c.r), df: from.f - c.f, dr: from.r - c.r });
  }
  return out;
}

function boardSlides(prev, fen, moves) {
  const pm = prev.moves;
  if (pm && moves && moves.length > pm.length && moves.length - pm.length <= MAX_REPLAY && pm.every((m, i) => moves[i] === m)) {
    const s = slidesByMoves(prev.fen, moves.slice(pm.length));
    if (s) return s;
  }
  return slidesByDiff(prev.fen, fen);
}

function animateBoards(root) {
  const now = performance.now();
  for (const el of root.querySelectorAll('.board[data-board]')) {
    const key = el.dataset.board, fen = el.dataset.fen, flip = el.dataset.flip === '1';
    const moves = boardGame.get(key) || null;
    let s = boardSeen.get(key);
    if (s && (s.fen !== fen || s.flip !== flip)) {
      const sl = s.flip === flip ? boardSlides(s, fen, moves) : [];
      s = { fen, flip, moves, start: now, slides: sl.map((m) => ({ to: m.to, dx: flip ? -m.df : m.df, dy: flip ? m.dr : -m.dr })) };
    } else if (!s) {
      s = { fen, flip, moves, start: now, slides: [] };
    } else {
      s.moves = moves;
    }
    boardSeen.set(key, s);
    const elapsed = now - s.start;
    if (elapsed >= MOVE_MS || el.dataset.animated) continue;
    el.dataset.animated = '1';
    for (const sl of s.slides) {
      const pc = el.querySelector(`.pc[data-sq="${sl.to}"]`);
      if (!pc || !pc.animate) continue;
      const a = pc.animate([{ transform: `translate(${sl.dx * 100}%, ${sl.dy * 100}%)` }, { transform: 'none' }],
        { duration: MOVE_MS, easing: 'cubic-bezier(.25,.6,.3,1)' });
      a.currentTime = elapsed;
      pc.classList.add('moving');
      a.onfinish = () => pc.classList.remove('moving');
    }
  }
}
let boardFrame = 0;
new MutationObserver(() => {
  if (boardFrame) return;
  boardFrame = requestAnimationFrame(() => { boardFrame = 0; animateBoards(document); });
}).observe(document.documentElement, { childList: true, subtree: true });

function fmtClock(ms) {
  if (ms == null) return '';
  ms = Math.max(0, ms);
  const s = Math.floor(ms / 1000);
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60;
  if (h) return `${h}:${String(m).padStart(2, '0')}:${String(sec).padStart(2, '0')}`;
  if (s < 10) return `${m}:${String(sec).padStart(2, '0')}.${Math.floor((ms % 1000) / 100)}`;
  return `${m}:${String(sec).padStart(2, '0')}`;
}

// Uptime and other "time since" values tick every second.
setInterval(() => { $$('[data-since]').forEach((el) => { el.textContent = since(el.dataset.since); }); }, 1000);

// A running clock: the time lichess last reported, less what the side to
// move has used since (the report's age when fetched, plus the time since
// the fetch). Counting from the fetch alone would snap the clock back on
// every refresh, and the engine stats refresh several times a second.
function clockLeft(g, side, active) {
  const t = side === 'w' ? g.wtime : g.btime;
  if (!active || t == null) return t;
  return t - (g.clock_age || 0) - (Date.now() - S.fetchedAt);
}

setInterval(() => {
  $$('.clock.active').forEach((el) => {
    const [id, side] = el.dataset.clock.split(':');
    for (const b of S.bots) {
      const g = b.games.find((x) => x.id === id);
      if (g) el.textContent = fmtClock(clockLeft(g, side, true));
    }
  });
}, 100);

function since(t) {
  const s = Math.floor((Date.now() - new Date(t)) / 1000);
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
  return `${Math.floor(s / 86400)}d ${Math.floor((s % 86400) / 3600)}h`;
}

// ---------- player card ----------
// Hovering over a player's name (playerHTML) shows their profile, as on
// lichess. The mouse can move onto the card to use its links; touch just
// follows the name's link.
const CARD_PERFS = [['bullet', 'Bullet'], ['blitz', 'Blitz'], ['rapid', 'Rapid'], ['classical', 'Classical'], ['correspondence', 'Correspondence', 'send'], ['chess960', 'Chess960', 'dice']];
const CARD_VARIANTS = { ultraBullet: 'UltraBullet', crazyhouse: 'Crazyhouse', antichess: 'Antichess', atomic: 'Atomic', horde: 'Horde', kingOfTheHill: 'King of the Hill', racingKings: 'Racing Kings', threeCheck: 'Three-check' };
const playerSeen = new Map(); // bot id/name -> { at, p: promise of the profile }
const card = { el: null, key: '', timer: 0 };

function loadPlayer(bot, name) {
  const key = `${bot}/${name.toLowerCase()}`;
  const hit = playerSeen.get(key);
  if (hit && Date.now() - hit.at < 60000) return hit.p;
  const p = api('GET', `/api/bots/${encodeURIComponent(bot)}/player/${encodeURIComponent(name)}`);
  if (playerSeen.size > 200) playerSeen.clear();
  playerSeen.set(key, { at: Date.now(), p });
  p.catch(() => playerSeen.delete(key)); // try again next time
  return p;
}

function agoLong(ms) {
  const d = Math.floor((Date.now() - ms) / 86400000);
  const [n, unit] = d >= 365 ? [Math.floor(d / 365), 'year'] : d >= 30 ? [Math.floor(d / 30), 'month'] : d >= 7 ? [Math.floor(d / 7), 'week'] : [d, 'day'];
  return n ? `${n} ${unit}${n > 1 ? 's' : ''} ago` : 'today';
}

function playerCardHTML(site, name, p, err) {
  const url = `${site}/@/${name}`;
  const link = (href, icon, label, text = '') => `<a href="${esc(href)}" target="_blank" rel="noopener" title="${label}" aria-label="${label}">${ic(icon)}${text}</a>`;
  const head = `<div class="pc-head"><i class="pc-dot${p?.online ? ' on' : ''}" title="${p ? (p.online ? 'Online' : 'Offline') : ''}"></i>${titleHTML(p?.title)}<b>${esc(p?.username || name)}</b></div>`;
  const actions = `<div class="pc-actions">${link(p?.playing || `${url}/tv`, 'tv', p?.playing ? 'Watch the current game' : 'Watch games')}${link(`${site}/inbox/${name}`, 'message', 'Message')}${link(`${site}/?user=${name}#friend`, 'swords', 'Challenge')}${link(url, 'user', 'Profile', 'Profile')}</div>`;
  if (!p) return `${head}<div class="pc-note">${err ? esc(err) : `${spinner()}Loading…`}</div>${actions}`;
  if (p.disabled) return `${head}<div class="pc-note">This account is closed</div>`;
  const perfs = p.perfs || {};
  const played = (k) => perfs[k]?.games > 0;
  const rating = (k) => (played(k) ? `${perfs[k].rating}${perfs[k].prov ? '?' : ''}` : '–');
  const title = (k, label) => `${label}${played(k) ? `: ${perfs[k].games.toLocaleString()} games` : ': not played'}`;
  const main = CARD_PERFS.map(([k, label, icon]) => `<span class="${played(k) ? '' : 'none'}" title="${esc(title(k, label))}">${ic(icon || k)}${rating(k)}</span>`).join('');
  const others = Object.entries(CARD_VARIANTS).filter(([k]) => played(k)).map(([k, label]) => `<span title="${esc(title(k, label))}">${label} <b>${rating(k)}</b></span>`).join('');
  const hours = Math.round((p.playTime?.total || 0) / 3600);
  const row = (k, v) => `<div><span>${k}</span><span>${v}</span></div>`;
  return `${head}
    <div class="pc-perfs">${main}</div>${others ? `<div class="pc-variants">${others}</div>` : ''}
    ${p.tosViolation ? '<div class="pc-note bad">Marked for violating the terms of service</div>' : ''}
    ${actions}
    <div class="pc-rows">${row('Games played', `${(p.count?.all || 0).toLocaleString()} (${(p.count?.rated || 0).toLocaleString()} rated)`)}
      ${row('Time spent playing', `${hours.toLocaleString()} hour${hours === 1 ? '' : 's'}`)}
      ${p.createdAt ? row('Joined', agoLong(p.createdAt)) : ''}</div>`;
}

function hidePlayerCard() {
  clearTimeout(card.timer);
  card.key = '';
  if (card.el) card.el.hidden = true;
}

function showPlayerCard(a) {
  const { player: name, pbot } = a.dataset;
  const key = `${pbot}/${name}`;
  if (card.key === key) return;
  card.key = key;
  if (!card.el) {
    card.el = document.createElement('div');
    card.el.className = 'player-card';
    document.body.appendChild(card.el);
  }
  const at = a.getBoundingClientRect(); // the panel may redraw the name later
  const site = siteOf(S.bots.find((b) => b.id === pbot));
  const draw = (p, err) => {
    if (card.key !== key) return; // left, or over another name by now
    const el = card.el;
    el.innerHTML = playerCardHTML(site, name, p, err);
    el.hidden = false;
    const w = el.offsetWidth, h = el.offsetHeight, gap = 6;
    const below = at.bottom + gap + h <= innerHeight - 8 || at.top - gap - h < 8;
    el.style.left = `${Math.max(8, Math.min(at.left, innerWidth - w - 8))}px`;
    el.style.top = `${Math.max(8, below ? Math.min(at.bottom + gap, innerHeight - h - 8) : at.top - gap - h)}px`;
  };
  draw();
  loadPlayer(pbot, name).then((p) => draw(p), (e) => draw(null, e.message));
}

document.addEventListener('pointerover', (ev) => {
  if (ev.pointerType === 'touch' || !ev.target.closest) return;
  const a = ev.target.closest('[data-player]');
  if (!a && !card.key && !card.timer) return;
  clearTimeout(card.timer);
  card.timer = 0;
  if (a) card.timer = setTimeout(() => { card.timer = 0; if (a.isConnected) showPlayerCard(a); }, 250);
  else if (!ev.target.closest('.player-card')) card.timer = setTimeout(() => { card.timer = 0; hidePlayerCard(); }, 200);
});
document.documentElement.addEventListener('pointerleave', hidePlayerCard);
document.addEventListener('focusin', (ev) => {
  const a = ev.target.closest('[data-player]');
  if (a && a.matches(':focus-visible')) showPlayerCard(a);
  else if (!ev.target.closest('.player-card')) hidePlayerCard();
});
document.addEventListener('keydown', (ev) => { if (ev.key === 'Escape') hidePlayerCard(); });
document.addEventListener('scroll', (ev) => { if (card.key && !ev.target.closest?.('.chat')) hidePlayerCard(); }, true);

// ---------- history ----------
async function loadHistory() {
  const b = cur(); if (!b) return;
  try { S.history = await api('GET', `/api/bots/${b.id}/history`); } catch { S.history = []; }
  if (S.tab === 'games') renderBody();
}

function renderHistory(el, b) {
  if (!S.history) { el.innerHTML = '<div class="empty">Loading…</div>'; loadHistory(); return; }
  const h = S.history;
  const live = b.games || [];
  const by = {};
  const row = (k) => (by[k] = by[k] || { playing: 0, win: 0, loss: 0, draw: 0, aborted: 0, diff: 0, rated: 0 });
  for (const g of live) row(g.speed).playing++;
  for (const r of h) {
    const x = row(r.speed);
    x[r.result] = (x[r.result] || 0) + 1;
    if (r.rating_diff != null) { x.diff += r.rating_diff; x.rated++; }
  }
  el.innerHTML = `<div class="card"><h3>By time control</h3>${Object.keys(by).length ? `<div class="an-scroll"><table><tr><th>Speed</th><th>Playing</th><th>Wins</th><th>Losses</th><th>Draws</th><th>Aborted</th><th title="Net rating change over the rated games whose change is known">Rating</th></tr>
      ${Object.entries(by).map(([k, v]) => `<tr><td>${esc(k)}</td><td>${v.playing}</td><td>${v.win}</td><td>${v.loss}</td><td>${v.draw}</td><td>${v.aborted}</td><td>${v.rated ? `${ratingDiffHTML(v.diff)} <span class="subtle">over ${v.rated}</span>` : '<span class="subtle">—</span>'}</td></tr>`).join('')}</table></div>` : '<div class="empty">No games yet</div>'}</div>
    <div class="card"><div class="toolbar"><h3 style="margin:0">All games (${h.length}${live.length ? ` + ${live.length} in progress` : ''})</h3><span style="flex:1"></span>
      <a class="btn small" href="/api/bots/${esc(b.id)}/games.pgn" title="Download every logged game as one PGN, with evals and clocks (games are logged while Settings → Log every game is on)">${ic('download')}Export PGN</a></div>${historyTable(h, b, live)}</div>`;
}

// ---------- loss reports ----------
// Every lost game has a JSON report on the server (see LossReport in
// internal/bot/lossreport.go). This tab lists them and hands them to an
// agent: copied with a prompt, compact or in full, or as a prompt that
// points at the file for an agent that can read the server's disk.

const LOSS_PROMPT = `Below is a loss report from shinkansen, my Lichess bot: the bot recorded everything about a game it lost. Work out why it lost.
Start with "about" (what every field means) and "diagnosis" (an automatic first reading), check "notes" and "runs" for gaps in the trace, then go through "plies": clocks and where the time went, evals and how each search developed, the engine's telemetry (book moves, time manager), and what lichess's own clocks say in "lichess_export".
If you can run a chess engine, re-analyse the key positions from their "fen".
Tell me the root cause (bad chess, time management, lag or infrastructure, the engine's book, the engine's settings, or a shinkansen bug), the evidence for it (plies and numbers), and what to change.`;

const LOSS_PROMPT_MANY = `Below are several loss reports from shinkansen, my Lichess bot: for each game it lost, the bot recorded everything about it. Work out why each was lost and, above all, what they have in common.
In each report, start with "about" (what every field means) and "diagnosis", check "notes" and "runs" for gaps in the trace, then go through "plies" (clocks, time use, evals, engine telemetry) and "lichess_export".
Tell me the recurring causes (bad chess, time management, lag or infrastructure, the engine's book, the engine's settings, or a shinkansen bug) with evidence, and what to change first.`;

const LOSS_PROMPT_SUMMARIES = `Below are the summaries of my Lichess bot's lost games, as shinkansen recorded them (one per game: how it ended, against whom, and an automatic diagnosis). Look for patterns: what kinds of losses recur (time, lag, eval collapses, specific openings or opponents, time controls), how often, and which games are worth a closer look. The full report of any game can be fetched afterwards.`;

const GAME_PROMPT = `Below is a game report from shinkansen, my Lichess bot: the bot recorded everything about a game it played ("result" says how it ended, from the bot's side). Review how the bot played it.
Start with "about" (what every field means) and "diagnosis" (an automatic first reading), check "notes" and "runs" for gaps in the trace, then go through "plies": clocks and where the time went, evals and how each search developed, the engine's telemetry (book moves, time manager), and what lichess's own clocks say in "lichess_export".
If you can run a chess engine, re-analyse the key positions from their "fen".
Tell me what went well and what did not (the chess, time management, lag or infrastructure, the engine's book, the engine's settings, or a shinkansen bug), the evidence for it (plies and numbers), and what to change.`;

const GAME_PROMPT_MANY = `Below are several game reports from shinkansen, my Lichess bot: for each game it played, the bot recorded everything about it ("result" says how each ended, from the bot's side). Review how the bot played them and, above all, what they have in common.
In each report, start with "about" (what every field means) and "diagnosis", check "notes" and "runs" for gaps in the trace, then go through "plies" (clocks, time use, evals, engine telemetry) and "lichess_export".
Tell me the recurring strengths and problems (the chess, time management, lag or infrastructure, the engine's book, the engine's settings, or a shinkansen bug) with evidence, and what to change first.`;

const GAME_PROMPT_SUMMARIES = `Below are the summaries of my Lichess bot's games, as shinkansen recorded them (one per game: the result, how it ended, against whom, and an automatic diagnosis). Look for patterns: how results vary with time control, opponent, color and opening, what recurs (time trouble, lag, eval collapses), how often, and which games are worth a closer look. The full report of any game can be fetched afterwards.`;

// A report is a loss report (lost or incomplete) or, from the game log, a
// report of any game: the prompts and the tag around it follow.
const isLossRep = (r) => r.result === 'loss' || r.result === 'incomplete';
const repTag = (r) => isLossRep(r) ? 'loss_report' : 'game_report';
const lossKey = (r) => `${r.bot}/${r.file}`;
const lossURL = (r, q = '') => `/api/bots/${encodeURIComponent(r.bot)}/${r.src || 'losses'}/${encodeURIComponent(r.game_id)}?file=${encodeURIComponent(r.file)}${q ? '&' + q : ''}`;
const fmtBytes = (n) => n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`;
// About four characters a token for JSON.
const fmtTokens = (n) => `~${n >= 4000 ? Math.round(n / 4000) + 'k' : Math.round(n / 4)} tokens`;

async function loadLosses() {
  const b = cur(); if (!b && !S.lossAll) return;
  try {
    const src = S.lossGames ? 'gamelog' : 'losses';
    const r = await api('GET', S.lossAll ? `/api/${src}` : `/api/bots/${b.id}/${src}`);
    S.losses = (r.reports || []).map((x) => ({ ...x, src })); S.lossDir = r.dir;
  } catch (e) { S.losses = []; toast(e.message, 'err'); }
  S.lossSel = new Set([...(S.lossSel || [])].filter((k) => S.losses.some((r) => lossKey(r) === k)));
  if (S.tab === 'losses') renderBody();
}

function renderLosses(el, b) {
  if (!S.losses) { el.innerHTML = '<div class="empty">Loading…</div>'; loadLosses(); return; }
  S.lossSel = S.lossSel || new Set();
  const list = S.losses;
  const nSel = S.lossSel.size;
  const rows = list.map((r) => {
    const k = lossKey(r);
    const incomplete = r.result === 'incomplete';
    return `<div class="lossrep" data-k="${esc(k)}">
      <div class="loss-head">
        <input type="checkbox" class="loss-sel" ${S.lossSel.has(k) ? 'checked' : ''} title="Select for copying several reports at once">
        <span class="pill ${incomplete ? 'aborted' : esc(r.result || 'loss')}">${esc(r.result || 'loss')}</span>
        <b>${esc(r.termination || r.status)}</b>
        <span>vs ${fullNameHTML(S.bots.find((x) => x.id === r.bot) || cur(), r.opponent)} <span class="subtle">${r.opponent_rating || ''}</span></span>
        <span class="subtle">${r.time_control ? esc(r.time_control) + ' ' : ''}${esc(r.speed)} ${esc(r.variant)} · as ${esc(r.color)} · ${Math.ceil(r.plies / 2)} moves${S.lossAll ? ` · ${esc(r.bot)}` : ''}</span>
        <span class="subtle loss-when">${esc(new Date(r.ended_at).toLocaleString())}</span>
      </div>
      <ul class="loss-sum">${(r.summary || []).slice(1).map((l) => `<li>${esc(l)}</li>`).join('') || '<li class="subtle">no further diagnosis</li>'}</ul>
      <div class="loss-actions">
        <button class="small primary" data-la="copy" title="Copy a prompt and the whole report, to paste into an agent">${ic('copy')}Copy for agent</button>
        <button class="small" data-la="compact" title="Copy a prompt and a trimmed report: no raw telemetry lines, engine options, chat or debug log, and only the last iterations of each search">${ic('copy')}Copy compact</button>
        <button class="small" data-la="path" title="Copy a prompt naming the report's file on the server, for an agent that can read files there (Claude Code)">${ic('copy')}Copy file prompt</button>
        <a class="btn small" href="${esc(lossURL(r))}" target="_blank" rel="noopener">${ic('eye')}View</a>
        <a class="btn small" href="${esc(lossURL(r, 'download=1'))}">${ic('download')}Download</a>
        <a class="small" href="${esc((b?.url || 'https://lichess.org/').replace(/\/$/, ''))}/${esc(r.game_id)}/${esc(r.color)}" target="_blank" rel="noopener">game ↗</a>
        <span class="subtle">${r.bytes ? `${fmtBytes(r.bytes)} · ${fmtTokens(r.bytes)}` : ''}</span>
      </div>
    </div>`;
  }).join('');
  el.innerHTML = `
    <div class="card">
      <div class="toolbar">
        <label><input type="checkbox" id="lossAll" ${S.lossAll ? 'checked' : ''}> All bots</label>
        <label title="Show the game log: a report of every finished game, not only the lost ones (games are logged while Settings → Log every game is on)"><input type="checkbox" id="lossGames" ${S.lossGames ? 'checked' : ''}> All games</label>
        <span class="subtle">${list.length} report${list.length === 1 ? '' : 's'}${S.lossDir ? ` in <code>${esc(S.lossDir)}</code>` : ''}</span>
        <span style="flex:1"></span>
        <button class="small" id="lossSelAll">${nSel && nSel === list.length ? 'Select none' : 'Select all'}</button>
        <button class="small" id="lossCopySel" ${nSel ? '' : 'disabled'} title="Copy a prompt and the selected reports, compact, to paste into an agent">${ic('copy')}Copy ${nSel || ''} selected</button>
        <button class="small" id="lossCopySum" ${list.length ? '' : 'disabled'} title="Copy the summaries${nSel ? ' of the selected reports' : ''} with a prompt to look for patterns">${ic('copy')}Copy summaries</button>
        ${S.lossGames ? `<a class="btn small" href="${S.lossAll || !b ? '/api/games.pgn' : `/api/bots/${esc(b.id)}/games.pgn`}" title="Download every logged game${S.lossAll ? ' of every bot' : ''} as one PGN, with evals and clocks">${ic('download')}Export PGN</a>` : ''}
        <button class="small" id="lossReload">${ic('refresh')}Reload</button>
      </div>
      <p class="subtle" style="margin:8px 0 0">${S.lossGames
    ? 'Every finished game is recorded while <b>Settings → Log every game</b> is on: each move\'s clocks, where the time went, the engine\'s search and telemetry, the game\'s log and lichess\'s own record. These reports are compact (no engine output or raw telemetry, the last iterations of each search); a lost game\'s loss report has everything. Copy a report and paste it into an agent (Claude, ChatGPT…) to review the game, give an agent that runs on this server the file prompt, or export them all as a PGN.'
    : 'Every lost game is recorded in full: each move\'s clocks, where the time went, the engine\'s search and telemetry, the game\'s log and lichess\'s own record. Copy a report and paste it into an agent (Claude, ChatGPT…) to find out why the game was lost, or give an agent that runs on this server the file prompt.'}</p>
    </div>
    ${list.length ? rows : `<div class="card"><div class="empty">${S.lossGames ? 'No games logged yet' : 'No lost games recorded yet'}</div></div>`}`;
  const byKey = (k) => list.find((r) => lossKey(r) === k);
  $('#lossAll').onchange = (e) => { S.lossAll = e.target.checked; S.losses = null; S.lossSel = new Set(); renderBody(); };
  $('#lossGames').onchange = (e) => { S.lossGames = e.target.checked; S.losses = null; S.lossSel = new Set(); renderBody(); };
  $('#lossReload').onclick = () => { S.losses = null; renderBody(); };
  $('#lossSelAll').onclick = () => { S.lossSel = nSel === list.length ? new Set() : new Set(list.map(lossKey)); renderBody(); };
  $$('.loss-sel', el).forEach((n) => n.onchange = () => {
    const k = n.closest('.lossrep').dataset.k;
    if (n.checked) S.lossSel.add(k); else S.lossSel.delete(k);
    renderBody();
  });
  $$('[data-la]', el).forEach((n) => n.onclick = async () => {
    const r = byKey(n.closest('.lossrep').dataset.k); if (!r) return;
    const a = n.dataset.la;
    if (a === 'path') {
      copyText(`${isLossRep(r) ? LOSS_PROMPT.replace('Below is a loss report', 'The file named below is a loss report') : GAME_PROMPT.replace('Below is a game report', 'The file named below is a game report')}\n\nReport file (JSON) on the shinkansen server: ${r.path}\n`, 'File prompt copied');
      return;
    }
    n.disabled = true;
    try {
      const rep = await fetchText(lossURL(r, a === 'compact' ? 'compact=1' : ''));
      await copyText(`${isLossRep(r) ? LOSS_PROMPT : GAME_PROMPT}\n\n<${repTag(r)} game="${r.game_id}" bot="${r.bot}">\n${rep}\n</${repTag(r)}>\n`, a === 'compact' ? 'Compact report copied' : 'Report copied');
    } catch (e) { toast(e.message, 'err'); } finally { n.disabled = false; }
  });
  $('#lossCopySel').onclick = async (ev) => {
    const sel = list.filter((r) => S.lossSel.has(lossKey(r)));
    ev.target.disabled = true;
    try {
      const reps = await Promise.all(sel.map((r) => fetchText(lossURL(r, 'compact=1'))));
      const body = sel.map((r, i) => `<${repTag(r)} game="${r.game_id}" bot="${r.bot}">\n${reps[i]}\n</${repTag(r)}>`).join('\n\n');
      await copyText(`${sel.every(isLossRep) ? LOSS_PROMPT_MANY : GAME_PROMPT_MANY}\n\n${body}\n`, `${sel.length} compact report${sel.length === 1 ? '' : 's'} copied`);
    } catch (e) { toast(e.message, 'err'); } finally { ev.target.disabled = false; }
  };
  $('#lossCopySum').onclick = () => {
    const sel = nSel ? list.filter((r) => S.lossSel.has(lossKey(r))) : list;
    const lines = sel.map((r) => JSON.stringify({ bot: r.bot, game: r.game_id, ended_at: r.ended_at, opponent: r.opponent, opponent_rating: r.opponent_rating, color: r.color, time_control: r.time_control, speed: r.speed, variant: r.variant, plies: r.plies, result: r.result, status: r.status, diagnosis: r.summary, file: r.path }));
    const tag = sel.every(isLossRep) ? 'loss_summaries' : 'game_summaries';
    copyText(`${sel.every(isLossRep) ? LOSS_PROMPT_SUMMARIES : GAME_PROMPT_SUMMARIES}\n\n<${tag}>\n${lines.join('\n')}\n</${tag}>\n`, `${sel.length} summar${sel.length === 1 ? 'y' : 'ies'} copied`);
  };
}

async function fetchText(path) {
  const r = await fetch(path, { credentials: 'same-origin' });
  if (r.status === 401) { S.me = null; render(); throw new Error('Not logged in'); }
  if (!r.ok) throw new Error(`HTTP ${r.status}`);
  return r.text();
}

// copyText puts text on the clipboard. The clipboard API needs HTTPS or
// localhost; elsewhere fall back to execCommand, and failing that show the
// text to copy by hand.
async function copyText(text, okMsg) {
  try { await navigator.clipboard.writeText(text); toast(`${okMsg} (${fmtTokens(text.length)})`, 'ok'); return; } catch { /* fall back */ }
  const ta = document.createElement('textarea');
  ta.value = text; ta.setAttribute('readonly', ''); ta.style.cssText = 'position:fixed;top:0;left:0;opacity:0';
  document.body.appendChild(ta); ta.select();
  let ok = false; try { ok = document.execCommand('copy'); } catch { /* ignore */ }
  ta.remove();
  if (ok) { toast(`${okMsg} (${fmtTokens(text.length)})`, 'ok'); return; }
  modal(`<h2>Copy</h2><p class="subtle">The browser did not allow copying here (the panel is not on HTTPS or localhost). Select all and copy it by hand.</p>
    <textarea class="mono" id="copyTa" rows="16" readonly></textarea>
    <div class="buttons"><button data-close>${ic('x')}Close</button></div>`, (m) => {
    m.querySelector('.modal')?.classList.add('wide');
    const t = $('#copyTa', m); t.value = text; t.focus(); t.select();
  });
}

// ---------- activity ----------
async function renderActivity(el, b) {
  el.innerHTML = `
    <div class="toolbar">
      <label>Level <select id="lvl">${['debug', 'info', 'warn', 'error'].map((l) => `<option ${S.logFilter.level === l ? 'selected' : ''}>${l}</option>`).join('')}</select></label>
      <input type="search" id="lq" placeholder="Filter…" value="${esc(S.logFilter.q)}">
      <label><input type="checkbox" id="follow" ${S.logFilter.follow ? 'checked' : ''}> Follow</label>
      <span class="subtle" id="logCount"></span>
    </div>
    <div class="log" id="log"></div>`;
  $('#lvl').onchange = (e) => { S.logFilter.level = e.target.value; fillLog(); };
  $('#lq').oninput = (e) => { S.logFilter.q = e.target.value; fillLog(); };
  $('#follow').onchange = (e) => { S.logFilter.follow = e.target.checked; };
  if (!S.logsLoaded) {
    try {
      const hist = await api('GET', `/api/bots/${b.id}/logs`);
      if (S.sel !== b.id) return;
      // Merge with live entries that arrived while the history was loading.
      const key = (e) => `${e.time}|${e.game_id || ''}|${e.message}`;
      const merged = Array.isArray(hist) ? hist : [];
      const seen = new Set(merged.map(key));
      S.logs = merged.concat(S.logs.filter((e) => !seen.has(key(e))));
      S.logsLoaded = true;
    } catch (e) {
      const box = $('#log');
      if (box) box.innerHTML = `<div class="banner err">Could not load the activity log: ${esc(e.message)}</div>`;
      return;
    }
  }
  fillLog();
}

const LEVELS = { debug: 0, info: 1, warn: 2, error: 3 };
function logVisible(e) {
  if ((LEVELS[e.level] ?? 1) < LEVELS[S.logFilter.level]) return false;
  const q = S.logFilter.q.toLowerCase();
  return !q || e.message.toLowerCase().includes(q) || (e.game_id || '').toLowerCase().includes(q);
}
function logRowHTML(e) {
  const t = new Date(e.time);
  return `<div class="row ${esc(e.level)}"><span class="t">${t.toLocaleTimeString()}</span>${e.game_id ? `<span class="g">${esc(e.game_id)}</span>` : ''}${linkify(e.message)}</div>`;
}
function fillLog() {
  const el = $('#log'); if (!el) return;
  const rows = S.logs.filter(logVisible);
  el.innerHTML = rows.map(logRowHTML).join('') || '<div class="subtle">No activity yet.</div>';
  $('#logCount').textContent = `${rows.length} entries`;
  if (S.logFilter.follow) el.scrollTop = el.scrollHeight;
}
function appendLogRow(e) {
  const el = $('#log'); if (!el || !logVisible(e)) return;
  if (el.firstElementChild && el.firstElementChild.classList.contains('subtle')) el.innerHTML = '';
  el.insertAdjacentHTML('beforeend', logRowHTML(e));
  const n = $('#logCount'); if (n) n.textContent = `${el.querySelectorAll('.row').length} entries`;
  if (S.logFilter.follow) el.scrollTop = el.scrollHeight;
}

// ---------- config forms ----------
// Field: [path, label, type, options, help]
const VARIANTS = () => S.meta?.variants || [];
const SPEEDS = () => S.meta?.speeds || [];
const SCHEMA = {
  drawresign: [
    { title: 'Resigning', open: true, fields: [
      ['engine.draw_or_resign.resign_enabled', 'Resign lost positions', 'bool'],
      ['engine.draw_or_resign.resign_score', 'Resign at or below (centipawns)', 'int', null, 'From the bot\'s side: −1000 means ten pawns down.'],
      ['engine.draw_or_resign.resign_moves', 'For this many moves in a row', 'int', null, 'The eval must stay at or below the threshold for this many of the bot\'s moves.'],
      ['engine.draw_or_resign.resign_for_egtb_minus_two', 'Resign when the tablebase says lost', 'bool', null, 'Needs an online or local tablebase (Engine tab → Online move sources).'],
    ] },
    { title: 'Draws', open: true, fields: [
      ['engine.draw_or_resign.offer_draw_enabled', 'Offer and accept draws', 'bool', null, 'When off, the bot never offers a draw and declines every draw offer.'],
      ['engine.draw_or_resign.offer_draw_score', 'Eval within ± (centipawns)', 'int', null, '0 means only exactly-equal positions.'],
      ['engine.draw_or_resign.offer_draw_moves', 'For this many moves in a row', 'int'],
      ['engine.draw_or_resign.offer_draw_pieces', 'With at most this many pieces on the board', 'int', null, 'Counts all pieces, kings and pawns included (32 at the start).'],
      ['engine.draw_or_resign.offer_draw_for_egtb_zero', 'Offer a draw when the tablebase says drawn', 'bool'],
    ] },
  ],
  engine: [
    { title: 'Engine', open: true, fields: [
      ['engine.protocol', 'Protocol', 'select', ['uci', 'xboard', 'homemade']],
      ['engine.dir', 'Directory', 'text', null, 'Folder holding the engine binary (relative to the working directory of shinkansen, or absolute).'],
      ['engine.name', 'Engine binary / homemade name', 'text', null, () => `Homemade engines: ${(S.meta?.homemade || []).join(', ')}`],
      ['engine.working_dir', 'Engine working directory', 'text', null, 'Defaults to the engine directory.'],
      ['engine.silence_stderr', 'Hide engine stderr in the activity log', 'bool'],
      ['engine.engine_options', 'Command-line options', 'kv', null, 'One per line: key = value → passed as --key=value'],
      ['engine.homemade_options', 'Homemade engine options', 'kv', null, 'e.g. depth = 3 for MaterialSearch'],
    ] },
    { title: 'Raw option values (advanced)', fields: [
      ['engine.uci_options', 'UCI options', 'kv', null, 'One per line: Name = value. Normally edited with the Engine options panel above; only values that differ from the engine default are kept.'],
      ['engine.xboard_options', 'XBoard options', 'kv', null, 'memory, cores, egtpath or engine-specific option=value'],
    ] },
    { title: 'Search limits (override clock-based thinking)', fields: [
      ['engine.uci_go_commands.movetime', 'UCI movetime (ms)', 'int'],
      ['engine.uci_go_commands.depth', 'UCI depth', 'int'],
      ['engine.uci_go_commands.nodes', 'UCI nodes', 'int'],
      ['engine.xboard_go_commands.movetime', 'XBoard movetime (ms)', 'int'],
      ['engine.xboard_go_commands.depth', 'XBoard depth', 'int'],
      ['engine.xboard_go_commands.nodes', 'XBoard nps', 'int'],
    ] },
    { title: 'Opening book (Polyglot)', fields: [
      ['engine.polyglot.enabled', 'Use opening books', 'bool'],
      ['engine.polyglot.book', 'Books', 'bookmap', null, 'One per line: variant = /path/to/book.bin (several lines per variant are tried in order)'],
      ['engine.polyglot.selection', 'Move selection', 'select', ['weighted_random', 'uniform_random', 'best_move']],
      ['engine.polyglot.min_weight', 'Minimum weight', 'int'],
      ['engine.polyglot.max_depth', 'Max book depth (moves)', 'int'],
    ] },
    { title: 'Online move sources', fields: [
      ['engine.online_moves.max_out_of_book_moves', 'Stop after N misses in a row', 'int'],
      ['engine.online_moves.max_retries', 'Retries per request', 'int'],
      ['engine.online_moves.max_depth', 'Max move number for opening sources', 'int'],
      ['engine.online_moves.chessdb_book.enabled', 'ChessDB', 'bool'],
      ['engine.online_moves.chessdb_book.move_quality', 'ChessDB quality', 'select', ['best', 'good', 'all']],
      ['engine.online_moves.chessdb_book.min_depth', 'ChessDB min depth', 'int'],
      ['engine.online_moves.chessdb_book.min_time', 'ChessDB min clock (s)', 'int'],
      ['engine.online_moves.lichess_cloud_analysis.enabled', 'Lichess cloud eval', 'bool'],
      ['engine.online_moves.lichess_cloud_analysis.move_quality', 'Cloud quality', 'select', ['best', 'good']],
      ['engine.online_moves.lichess_cloud_analysis.max_score_difference', 'Cloud max cp diff (good)', 'int'],
      ['engine.online_moves.lichess_cloud_analysis.min_depth', 'Cloud min depth', 'int'],
      ['engine.online_moves.lichess_cloud_analysis.min_knodes', 'Cloud min knodes', 'int'],
      ['engine.online_moves.lichess_cloud_analysis.min_time', 'Cloud min clock (s)', 'int'],
      ['engine.online_moves.lichess_opening_explorer.enabled', 'Lichess opening explorer', 'bool'],
      ['engine.online_moves.lichess_opening_explorer.source', 'Explorer source', 'select', ['masters', 'lichess', 'player']],
      ['engine.online_moves.lichess_opening_explorer.player_name', 'Explorer player', 'text'],
      ['engine.online_moves.lichess_opening_explorer.sort', 'Explorer sort', 'select', ['winrate', 'games_played']],
      ['engine.online_moves.lichess_opening_explorer.min_games', 'Explorer min games', 'int'],
      ['engine.online_moves.lichess_opening_explorer.min_time', 'Explorer min clock (s)', 'int'],
      ['engine.online_moves.online_egtb.enabled', 'Online endgame tablebase', 'bool'],
      ['engine.online_moves.online_egtb.source', 'Tablebase source', 'select', ['lichess', 'chessdb']],
      ['engine.online_moves.online_egtb.move_quality', 'Tablebase quality', 'select', ['best', 'suggest'], 'suggest: engine picks among equally winning moves'],
      ['engine.online_moves.online_egtb.max_pieces', 'Tablebase max pieces', 'int'],
      ['engine.online_moves.online_egtb.min_time', 'Tablebase min clock (s)', 'int'],
    ] },
  ],
  challenges: [
    { title: 'Accepting challenges', open: true, fields: [
      ['challenge.concurrency', 'Max simultaneous games', 'int'],
      ['challenge.sort_by', 'Queue order', 'select', ['best', 'first'], 'best = highest-rated challenger first'],
      ['challenge.preference', 'Prefer', 'select', ['none', 'human', 'bot']],
      ['challenge.accept_bot', 'Accept challenges from bots', 'bool'],
      ['challenge.only_bot', 'Only accept bots', 'bool'],
      ['challenge.variants', 'Variants', 'checks', VARIANTS],
      ['challenge.time_controls', 'Time controls', 'checks', SPEEDS],
      ['challenge.modes', 'Modes', 'checks', ['casual', 'rated']],
      ['challenge.min_base', 'Min base time (s)', 'int'],
      ['challenge.max_base', 'Max base time (s)', 'int'],
      ['challenge.min_increment', 'Min increment (s)', 'int'],
      ['challenge.max_increment', 'Max increment (s)', 'int'],
      ['challenge.min_days', 'Min days (correspondence)', 'int'],
      ['challenge.max_days', 'Max days (correspondence)', 'int'],
      ['challenge.bullet_requires_increment', 'Bullet requires increment', 'bool'],
      ['challenge.min_rating', 'Min opponent rating', 'int', null, '0 = no limit'],
      ['challenge.max_rating', 'Max opponent rating', 'int', null, '0 = no limit'],
      ['challenge.rating_difference', 'Max rating difference', 'int', null, 'From the bot\'s own rating in that time control/variant. 0 = no limit'],
      ['challenge.max_simultaneous_games_per_user', 'Max games per opponent', 'int'],
      ['challenge.recent_bot_challenge_age', 'Recent bot challenge window (s)', 'int'],
      ['challenge.max_recent_bot_challenges', 'Max bot challenges in window', 'int'],
      ['challenge.block_list', 'Block list', 'lines', null, 'Usernames, one per line'],
      ['challenge.allow_list', 'Allow list', 'lines', null, 'If set, only these users may challenge'],
    ] },
  ],
  matchmaking: [
    { title: 'Matchmaking', open: true, fields: [
      ['matchmaking.allow_matchmaking', 'Challenge other bots when idle', 'bool'],
      ['matchmaking.allow_during_games', 'Also while games are running', 'bool'],
      ['matchmaking.challenge_timeout', 'Idle minutes before challenging', 'int'],
      ['matchmaking.challenge_variant', 'Variant', 'select', () => ['random', ...VARIANTS().filter((v) => v !== 'fromPosition')]],
      ['matchmaking.random_variants', 'Random picks from', 'checks', () => VARIANTS().filter((v) => v !== 'fromPosition'), 'Used when Variant is random. None checked = any accepted variant'],
      ['matchmaking.challenge_initial_time', 'Initial times (s)', 'intcsv', null, 'Comma separated, picked at random'],
      ['matchmaking.challenge_increment', 'Increments (s)', 'intcsv'],
      ['matchmaking.challenge_days', 'Correspondence days', 'intcsv'],
      ['matchmaking.challenge_mode', 'Mode', 'select', ['random', 'casual', 'rated']],
      ['matchmaking.opponent_min_rating', 'Opponent min rating', 'int'],
      ['matchmaking.opponent_max_rating', 'Opponent max rating', 'int'],
      ['matchmaking.opponent_rating_difference', 'Max rating difference (0 = off)', 'int'],
      ['matchmaking.rating_preference', 'Rating preference', 'select', ['none', 'high', 'low']],
      ['matchmaking.opponent_allow_tos_violation', 'Allow opponents with TOS violations', 'bool'],
      ['matchmaking.challenge_filter', 'After a decline', 'select', ['none', 'coarse', 'fine'], 'coarse: skip that bot; fine: skip that bot for that game type'],
      ['matchmaking.block_list', 'Block list', 'lines'],
      ['matchmaking.include_challenge_block_list', 'Also use the challenge block list', 'bool'],
    ] },
    { title: 'Team tournaments', open: true, fields: [
      ['tournaments.auto_join', 'Join team arenas automatically', 'bool', null, 'Lichess only lets bots into arenas whose creator allowed bots. The API token needs the tournament:write scope. With this off, arenas can still be joined by hand under Upcoming tournaments on the Overview.'],
      ['tournaments.teams', 'Only these teams', 'lines', null, 'Leave empty to join arenas of every team the bot is a member of (looked up on lichess). To limit it, list team ids or links, one per line (lichess.org/team/<id>).'],
      ['tournaments.join_empty_teams', 'Be the first to join in these teams', 'lines', null, 'Team ids or links, one per line, e.g. active-bot-arena. In other teams an arena is joined only once it has at least one player.'],
      ['tournaments.variants', 'Only these variants', 'checks', () => VARIANTS().filter((v) => v !== 'fromPosition'), 'None checked = any variant. With the challenge option below on, an arena must also be a variant from the Challenges tab'],
      ['tournaments.join_within', 'Join arenas starting within (min)', 'int', null, 'Arenas further ahead are joined on a later check. 0 = no limit'],
      ['tournaments.join_started', 'Also join arenas already in progress', 'bool'],
      ['tournaments.match_challenge_settings', 'Only arenas this bot would accept as a challenge', 'bool', null, 'Same variants, speeds, modes and base/increment limits as the Challenges tab'],
      ['tournaments.withdraw_on_stop', 'Withdraw from arenas when the bot stops', 'bool', null, 'So lichess does not pair the bot while it is away'],
      ['tournaments.check_period', 'Check for new arenas every (s)', 'int', null, 'At least 60'],
    ] },
  ],
  settings: [
    { title: 'General', open: true, fields: [
      ['name', 'Display name', 'text'],
      ['auto_start', 'Start automatically when shinkansen launches', 'bool'],
      ['url', 'Lichess URL', 'text'],
      ['abort_time', 'Abort if opponent doesn\'t move (s)', 'int'],
      ['move_overhead', 'Move overhead (ms)', 'int'],
      ['rate_limiting_delay', 'Delay after each move (ms)', 'int'],
      ['move_pacing', 'Space moves once lichess throttles this server (ms, 0 = no waiting)', 'int'],
      ['fake_think_time', 'Fake think time for instant moves', 'bool'],
      ['max_takebacks_accepted', 'Takebacks to accept per game', 'int'],
      ['quit_after_all_games_finish', 'Stop waits for games to finish', 'bool'],
      ['pgn_directory', 'Save PGNs to directory', 'text', null, 'Leave empty to not save'],
      ['pgn_file_grouping', 'PGN files', 'select', ['game', 'opponent', 'all']],
      ['log_games', 'Log every game', 'bool', null, 'Keeps a report of each finished game, won, drawn or lost (what a loss report holds, in its compact form: every move\'s clocks, search and telemetry, the game\'s log without engine output), and a PGN of them all to export. See Loss reports → All games'],
    ] },
    { title: 'Greetings', fields: [
      ['greeting.hello', 'Hello (to opponent)', 'lines', null, 'One message per line; several are sent one after the other, in this order. Placeholders: {me}, {opponent}. Empty: says nothing'],
      ['greeting.goodbye', 'Goodbye (to opponent)', 'lines'],
      ['greeting.hello_spectators', 'Hello (spectators)', 'lines'],
      ['greeting.goodbye_spectators', 'Goodbye (spectators)', 'lines'],
    ] },
    { title: 'Correspondence', fields: [
      ['correspondence.move_time', 'Think time per move (s)', 'int'],
      ['correspondence.checkin_period', 'Check games every (s)', 'int'],
      ['correspondence.disconnect_time', 'Disconnect when waiting (s)', 'int'],
      ['correspondence.ponder', 'Ponder in correspondence', 'bool'],
    ] },
  ],
};

const getPath = (o, p) => p.split('.').reduce((a, k) => (a == null ? a : a[k]), o);
function setPath(o, p, v) {
  const ks = p.split('.'); let a = o;
  for (const k of ks.slice(0, -1)) { if (a[k] == null || typeof a[k] !== 'object') a[k] = {}; a = a[k]; }
  a[ks[ks.length - 1]] = v;
}
const isDirty = () => S.draft && S.orig && JSON.stringify(S.draft) !== S.orig;
window.addEventListener('beforeunload', (e) => { if (isDirty()) { e.preventDefault(); e.returnValue = ''; } });

function parseScalar(v) {
  const t = v.trim();
  if (t === 'true') return true; if (t === 'false') return false;
  if (t !== '' && !isNaN(Number(t))) return Number(t);
  return t;
}

function fieldHTML(f) {
  const [path, label, type, optsRaw, helpRaw] = f;
  const v = getPath(S.draft, path);
  const opts = typeof optsRaw === 'function' ? optsRaw() : optsRaw;
  const help = typeof helpRaw === 'function' ? helpRaw() : helpRaw;
  const id = 'f_' + path.replace(/\./g, '_');
  const helpH = help ? `<div class="help">${esc(help)}</div>` : '';
  switch (type) {
    case 'bool':
      return `<div class="field check"><input type="checkbox" id="${id}" data-path="${path}" data-type="bool" ${v ? 'checked' : ''}><div><label class="lbl" for="${id}">${esc(label)}</label>${helpH}</div></div>`;
    case 'select':
      return `<div class="field"><label class="lbl" for="${id}">${esc(label)}</label><select id="${id}" data-path="${path}" data-type="text">${(opts || []).map((o) => `<option ${o === v ? 'selected' : ''}>${esc(o)}</option>`).join('')}</select>${helpH}</div>`;
    case 'int':
      return `<div class="field"><label class="lbl" for="${id}">${esc(label)}</label><input id="${id}" type="number" data-path="${path}" data-type="int" value="${esc(v ?? 0)}">${helpH}</div>`;
    case 'checks':
      return `<div class="field wide"><label class="lbl">${esc(label)}</label><div class="checks">${(opts || []).map((o) => `<label><input type="checkbox" data-path="${path}" data-type="checks" value="${esc(o)}" ${(v || []).includes(o) ? 'checked' : ''}>${esc(o)}</label>`).join('')}</div>${helpH}</div>`;
    case 'lines':
      return `<div class="field"><label class="lbl" for="${id}">${esc(label)}</label><textarea id="${id}" rows="3" data-path="${path}" data-type="lines">${esc((v || []).join('\n'))}</textarea>${helpH}</div>`;
    case 'intcsv':
      return `<div class="field"><label class="lbl" for="${id}">${esc(label)}</label><input id="${id}" data-path="${path}" data-type="intcsv" value="${esc((v || []).join(', '))}">${helpH}</div>`;
    case 'kv':
      return `<div class="field wide"><label class="lbl" for="${id}">${esc(label)}</label><textarea class="mono" id="${id}" rows="${Math.max(2, Object.keys(v || {}).length + 1)}" data-path="${path}" data-type="kv">${esc(Object.entries(v || {}).map(([k, x]) => `${k} = ${x === null ? '' : x}`).join('\n'))}</textarea>${helpH}</div>`;
    case 'bookmap': {
      const lines = []; for (const [k, arr] of Object.entries(v || {})) for (const p of arr || []) lines.push(`${k} = ${p}`);
      return `<div class="field wide"><label class="lbl" for="${id}">${esc(label)}</label><textarea class="mono" id="${id}" rows="3" data-path="${path}" data-type="bookmap">${esc(lines.join('\n'))}</textarea>${helpH}</div>`;
    }
    default:
      return `<div class="field"><label class="lbl" for="${id}">${esc(label)}</label><input id="${id}" data-path="${path}" data-type="text" value="${esc(v ?? '')}">${helpH}</div>`;
  }
}

function readField(el) {
  const p = el.dataset.path;
  switch (el.dataset.type) {
    case 'bool': setPath(S.draft, p, el.checked); break;
    case 'int': setPath(S.draft, p, parseInt(el.value || '0', 10) || 0); break;
    case 'checks': setPath(S.draft, p, $$(`input[data-path="${p}"]:checked`).map((x) => x.value)); break;
    case 'lines': setPath(S.draft, p, el.value.split('\n').map((s) => s.trim()).filter(Boolean)); break;
    case 'intcsv': setPath(S.draft, p, el.value.split(/[,\s]+/).filter(Boolean).map(Number).filter((n) => !isNaN(n))); break;
    case 'kv': {
      const m = {};
      for (const line of el.value.split('\n')) {
        const i = line.indexOf('='); const k = (i < 0 ? line : line.slice(0, i)).trim(); if (!k) continue;
        m[k] = i < 0 ? null : parseScalar(line.slice(i + 1));
      }
      setPath(S.draft, p, m);
      if (p === 'engine.uci_options' || p === 'engine.xboard_options') drawEngineOptions();
      break;
    }
    case 'bookmap': {
      const m = {};
      for (const line of el.value.split('\n')) {
        const i = line.indexOf('='); if (i < 0) continue;
        const k = line.slice(0, i).trim(), path = line.slice(i + 1).trim(); if (!k || !path) continue;
        (m[k] = m[k] || []).push(path);
      }
      setPath(S.draft, p, m); break;
    }
    default: setPath(S.draft, p, el.value);
  }
  updateSavebar();
}

async function loadConfig(b) {
  const r = await api('GET', `/api/bots/${b.id}/config`);
  S.draft = r.config; S.orig = JSON.stringify(r.config); S.tokenHint = r.token_hint; S.yaml = r.yaml;
}

async function renderConfigTab(el, b, tab) {
  if (!S.draft) {
    el.innerHTML = '<div class="empty">Loading…</div>';
    try { await loadConfig(b); } catch (e) { el.innerHTML = `<div class="banner err">${esc(e.message)}</div>`; return; }
    if (S.tab !== tab || cur()?.id !== b.id) return;
  }
  const sections = SCHEMA[tab] || [];
  let extra = '';
  if (tab === 'engine') extra = probeHTML();
  if (tab === 'challenges') extra = `<div class="card"><h3>Send a challenge</h3><p class="subtle">Challenge a specific player or bot right now.</p><button id="chBtn2" ${b.status !== 'running' ? 'disabled' : ''}>${ic('swords')}Challenge someone</button>${b.status !== 'running' ? ' <span class="subtle">(start the bot first)</span>' : ''}</div>`;
  if (tab === 'settings') extra = settingsExtraHTML(b);
  el.innerHTML = `${tab === 'settings' ? extra : ''}${tab === 'engine' ? engineBinaryHTML() + engineOptionsHTML() : ''}
    ${sections.map((s) => `<details class="section" ${s.open ? 'open' : ''}><summary>${esc(s.title)}</summary><div class="body"><div class="form">${s.fields.map(fieldHTML).join('')}</div></div></details>`).join('')}
    ${tab !== 'settings' ? extra : dangerHTML()}
    <div class="savebar"><button class="primary" id="saveBtn">${ic('save')}Save changes</button><button id="revertBtn">${ic('undo')}Revert</button><span id="dirty"></span>
      <span class="subtle" style="margin-left:auto">${b.status === 'running' ? 'Changes apply immediately; engine changes take effect from the next game.' : ''}</span></div>`;
  $$('[data-path]', el).forEach((n) => { n.oninput = () => readField(n); n.onchange = () => readField(n); });
  $('#saveBtn').onclick = () => saveConfig(b);
  $('#revertBtn').onclick = () => { S.draft = JSON.parse(S.orig); renderBody(); };
  updateSavebar();
  if (tab === 'engine') {
    bindProbe(b); bindEngineBinary(b); ensureEngineOptions();
    // Changing which engine runs re-renders the page, so the binary card
    // and options panel follow along.
    ['engine.protocol', 'engine.dir', 'engine.name', 'engine.engine_options'].forEach((p) => {
      const n = $(`[data-path="${p}"]`, el);
      if (n) n.addEventListener('change', () => { readField(n); renderBody(); });
    });
  }
  if (tab === 'settings') bindSettingsExtra(b);
  const c2 = $('#chBtn2'); if (c2) c2.onclick = () => challengeModal(b);
}

function updateSavebar() {
  const d = $('#dirty'); if (!d) return;
  d.innerHTML = isDirty() ? '<span class="dirty">● unsaved changes</span>' : '<span class="subtle">saved</span>';
}

async function saveConfig(b) {
  await act(async () => {
    await api('PUT', `/api/bots/${b.id}/config`, S.draft);
    await loadConfig(b);
    await refreshBots();
  }, 'Saved');
  renderSidebar(); renderHead(); renderBody();
}

// engine test search
function probeHTML() {
  const p = S.probe;
  let body = '<p class="subtle">Start the engine with the settings on this page (unsaved changes included) and search the start position for half a second.</p>';
  if (p && p.error) body = `<div class="banner err">${esc(p.error)}</div>`;
  else if (p) {
    body = `<p><b>${esc(p.name)}</b> <span class="subtle">(${esc(p.protocol)}, ${esc(p.path)})</span><br>
      ${p.test_error ? `<span style="color:var(--red)">Test search failed: ${esc(p.test_error)}</span>` : `Best move from the start position: <b>${esc(p.test_move)}</b>${p.test_info?.score ? `, eval ${esc(fmtScore(p.test_info.score))}` : ''}${p.test_info?.depth ? `, depth ${p.test_info.depth}` : ''}`}</p>
      ${(p.log || []).length ? `<details><summary class="subtle">Engine log (${p.log.length})</summary><pre>${esc(p.log.join('\n'))}</pre></details>` : ''}`;
  }
  return `<div class="card"><h3>Test engine <button class="small" id="probeBtn" style="float:right">${ic('flask')}Run test search</button></h3>${body}</div>`;
}

// Escape text and turn http(s) URLs into links that open in a new tab.
function linkify(text) {
  return esc(text).replace(/https?:\/\/[^\s<>"']+/g, (u) => `<a href="${u}" target="_blank" rel="noopener noreferrer">${u}</a>`);
}

function fmtScore(s) { return s.is_mate ? `#${s.mate}` : (s.cp / 100).toFixed(2); }

function bindProbe(b) {
  $('#probeBtn').onclick = async () => {
    $('#probeBtn').disabled = true; $('#probeBtn').innerHTML = `${spinner()}Starting engine…`;
    try { S.probe = await api('POST', `/api/bots/${b.id}/engine/probe`, { engine: S.draft.engine }); }
    catch (e) { S.probe = { error: e.message }; }
    renderBody();
  };
}

// ---------- engine options editor ----------
// Options are read from the engine itself and shown as typed controls.
// Only values that differ from the engine's default are stored.
const optKey = () => (S.draft.engine.protocol === 'xboard' ? 'xboard_options' : 'uci_options');
const eoptsSig = () => {
  const e = S.draft.engine;
  return [e.protocol, enginePath(), JSON.stringify(e.engine_options || {})].join('|');
};
function findOptKey(m, name) { return Object.keys(m || {}).find((k) => k.toLowerCase() === name.toLowerCase()); }
const isManaged = (name) => (S.eopts?.data?.managed || []).some((n) => n.toLowerCase() === name.toLowerCase());

async function loadEngineOptions() {
  const sig = eoptsSig();
  S.eopts = { sig, loading: true };
  drawEngineOptions();
  try {
    const data = await api('POST', '/api/engine/options', { engine: S.draft.engine });
    if (S.eopts?.sig === sig) S.eopts = { sig, data };
  } catch (e) {
    if (S.eopts?.sig === sig) S.eopts = { sig, error: e.message };
  }
  drawEngineOptions();
}

function engineOptionsHTML() {
  if (S.draft.engine.protocol === 'homemade') return '';
  return '<div class="card" id="eoptsCard"></div>';
}

function optValueStr(v) { return v === true ? 'true' : v === false ? 'false' : String(v ?? ''); }

function optControl(o, cur, id) {
  const v = optValueStr(cur);
  switch (o.type) {
    case 'check':
      return `<label class="switch"><input type="checkbox" id="${id}" data-eopt="${esc(o.name)}" ${v === 'true' ? 'checked' : ''}><span></span></label>`;
    case 'spin': {
      const min = Number(o.min), max = Number(o.max);
      const slider = isFinite(min) && isFinite(max) && max > min && max - min <= 1024;
      return `<div class="spin">${slider ? `<input type="range" min="${esc(o.min)}" max="${esc(o.max)}" value="${esc(v)}" data-eopt-range="${esc(o.name)}">` : ''}
        <input type="number" id="${id}" data-eopt="${esc(o.name)}" value="${esc(v)}" ${o.min !== '' ? `min="${esc(o.min)}"` : ''} ${o.max !== '' ? `max="${esc(o.max)}"` : ''}></div>`;
    }
    case 'combo':
      return `<select id="${id}" data-eopt="${esc(o.name)}">${(o.vars || []).map((x) => `<option ${x === v ? 'selected' : ''}>${esc(x)}</option>`).join('')}</select>`;
    default: {
      const input = `<input id="${id}" data-eopt="${esc(o.name)}" value="${esc(v)}" placeholder="${esc(o.default || '(empty)')}" spellcheck="false">`;
      const kind = pathOptKind(o);
      if (!kind) return input;
      return `<div class="pathopt">${input}<button class="small" data-eopt-browse="${esc(o.name)}" data-kind="${kind}" title="Browse the server for a ${kind === 'dir' ? 'folder' : 'file'}">${ic('folder-open')}Browse…</button></div>`;
    }
  }
}

// String options named like EvalFile or SyzygyDir hold a path on the server.
function pathOptKind(o) {
  if (o.type !== 'string') return null;
  if (/File$/.test(o.name)) return 'file';
  if (/Dir$/.test(o.name)) return 'dir';
  return null;
}

// The folder the engine runs in; relative option paths resolve against it.
function engineWorkDir() {
  const e = S.draft.engine;
  if (e.working_dir) return e.working_dir;
  const p = enginePath(); const cut = p.lastIndexOf('/');
  return cut > 0 ? p.slice(0, cut) : '';
}

function browseOptPath(name, kind, cur) {
  let start = cur && cur !== '<empty>' ? cur : '';
  const base = engineWorkDir();
  if (start && !start.startsWith('/') && !start.startsWith('~') && base) start = `${base.replace(/\/+$/, '')}/${start}`;
  if (!start) start = base;
  filePicker(start, (path, close) => {
    close(); setEngineOpt(name, path); drawEngineOptions();
  }, kind === 'dir'
    ? { title: `Choose folder for ${name}`, goLabel: 'Use this folder', dirs: true }
    : { title: `Choose file for ${name}`, goLabel: 'Use this file' });
}

function drawEngineOptions() {
  const card = $('#eoptsCard'); if (!card) return;
  const st = S.eopts || {};
  const e = S.draft.engine;
  const head = (extra = '') => `<h3>Engine options ${extra}</h3>`;
  if (st.loading) { card.innerHTML = `${head()}<div class="empty">Reading options from the engine…</div>`; return; }
  if (st.error) {
    card.innerHTML = `${head(`<button class="small" id="eoptsRetry" style="float:right">${ic('rotate-cw')}Retry</button>`)}<div class="banner err">${esc(st.error)}</div>
      <p class="subtle">Choose a working engine binary above to see and edit its options.</p>`;
    $('#eoptsRetry').onclick = loadEngineOptions;
    return;
  }
  if (!st.data) { card.innerHTML = head(); return; }
  const d = st.data;
  const set = e[optKey()] || {};
  const filter = (S.eoptsFilter || '').toLowerCase();
  const onlyChanged = !!S.eoptsChanged;
  const opts = d.options.filter((o) => o.type !== 'button' && o.name.toLowerCase() !== 'ponder' && !isManaged(o.name));
  const engineHasPonder = d.options.some((o) => o.name.toLowerCase() === 'ponder');
  const rows = [];
  // Ponder is driven by engine.ponder, which also controls "go ponder".
  const ponderOK = d.protocol === 'uci';
  if (!filter || 'ponder'.includes(filter)) {
    if (!onlyChanged || !e.ponder) rows.push(`<div class="eopt ${e.ponder ? '' : 'changed'}">
      <label class="nm" for="eoptPonder">Ponder<div class="help">${ponderOK ? `Think on the opponent's time${engineHasPonder ? '' : ' (engine doesn\'t list a Ponder option but will still be asked to ponder)'}` : 'Pondering is only supported for UCI engines'}</div></label>
      <div class="ctl"><label class="switch"><input type="checkbox" id="eoptPonder" ${e.ponder && ponderOK ? 'checked' : ''} ${ponderOK ? '' : 'disabled'}><span></span></label></div>
      <div class="dflt subtle">default: on</div><div></div></div>`);
  }
  opts.forEach((o, i) => {
    if (filter && !o.name.toLowerCase().includes(filter)) return;
    const k = findOptKey(set, o.name);
    const changed = k !== undefined && optValueStr(set[k]) !== o.default;
    if (onlyChanged && !changed) return;
    const cur = k !== undefined ? set[k] : o.default;
    const range = o.type === 'spin' ? `${o.min}–${o.max}` : '';
    rows.push(`<div class="eopt ${changed ? 'changed' : ''}">
      <label class="nm" for="eo${i}">${esc(o.name)}${range ? `<div class="help">${esc(range)}</div>` : ''}</label>
      <div class="ctl">${optControl(o, cur, `eo${i}`)}</div>
      <div class="dflt subtle" title="Engine default">default: ${esc(o.type === 'check' ? (o.default === 'true' ? 'on' : 'off') : (o.default || '(empty)'))}</div>
      <div>${changed ? `<button class="small link" data-eopt-reset="${esc(o.name)}" title="Reset to the engine default">${ic('rotate-ccw')}reset</button>` : ''}</div>
    </div>`);
  });
  const known = new Set(d.options.map((o) => o.name.toLowerCase()));
  const unknown = Object.keys(set).filter((k) => !known.has(k.toLowerCase()) && !(d.protocol === 'xboard' && ['memory', 'cores', 'egtpath'].includes(k)));
  const managed = d.options.filter((o) => isManaged(o.name)).map((o) => o.name);
  const nChanged = opts.filter((o) => { const k = findOptKey(set, o.name); return k !== undefined && optValueStr(set[k]) !== o.default; }).length;
  card.innerHTML = `${head(`<span class="subtle" style="text-transform:none;letter-spacing:0;font-weight:400">· ${esc(d.name)} · ${opts.length + 1} options · ${nChanged} changed</span>`)}
    <div class="toolbar"><input type="search" id="eoptsFilter" placeholder="Filter options…" value="${esc(S.eoptsFilter || '')}" data-keep="eopts-filter">
      <label><input type="checkbox" id="eoptsChanged" ${onlyChanged ? 'checked' : ''}> Only changed</label>
      <button class="small" id="eoptsReload" style="margin-left:auto" title="Read the options from the engine again">${ic('refresh')}Reload from engine</button></div>
    ${unknown.length ? `<div class="banner warn">Not supported by ${esc(d.name)} and ignored: ${unknown.map((k) => `<b>${esc(k)}</b> <button class="small link" data-eopt-drop="${esc(k)}">${ic('x')}remove</button>`).join(', ')}</div>` : ''}
    <div class="eopts">${rows.join('') || '<div class="empty">No options match.</div>'}</div>
    ${managed.length ? `<p class="subtle" style="margin-top:10px">Set automatically for each game: ${managed.map(esc).join(', ')}.</p>` : ''}`;
  bindEngineOptions();
}

function setEngineOpt(name, raw) {
  const d = S.eopts.data; const o = d.options.find((x) => x.name === name); if (!o) return;
  const key = optKey();
  const m = S.draft.engine[key] = S.draft.engine[key] || {};
  const k = findOptKey(m, name); if (k !== undefined) delete m[k];
  if (optValueStr(raw) !== o.default) {
    m[name] = o.type === 'check' ? raw === true || raw === 'true' : o.type === 'spin' ? Number(raw) : String(raw);
  }
  syncRawOptions();
  updateSavebar();
}

function syncRawOptions() {
  const key = optKey();
  const ta = $(`textarea[data-path="engine.${key}"]`);
  if (ta) ta.value = Object.entries(S.draft.engine[key] || {}).map(([k, x]) => `${k} = ${x}`).join('\n');
}

function bindEngineOptions() {
  const card = $('#eoptsCard');
  const f = $('#eoptsFilter', card);
  f.oninput = () => { S.eoptsFilter = f.value; preserveFocus(drawEngineOptions); };
  $('#eoptsChanged', card).onchange = (ev) => { S.eoptsChanged = ev.target.checked; drawEngineOptions(); };
  $('#eoptsReload', card).onclick = loadEngineOptions;
  const pon = $('#eoptPonder', card);
  if (pon) pon.onchange = () => { S.draft.engine.ponder = pon.checked; updateSavebar(); drawEngineOptions(); };
  $$('[data-eopt]', card).forEach((n) => {
    const commit = () => { setEngineOpt(n.dataset.eopt, n.type === 'checkbox' ? n.checked : n.value); drawEngineOptions(); };
    n.onchange = commit;
    if (n.type === 'number') n.oninput = () => { const r = $(`[data-eopt-range="${CSS.escape(n.dataset.eopt)}"]`, card); if (r) r.value = n.value; };
  });
  $$('[data-eopt-range]', card).forEach((r) => {
    const num = $(`input[type=number][data-eopt="${CSS.escape(r.dataset.eoptRange)}"]`, card);
    r.oninput = () => { num.value = r.value; };
    r.onchange = () => { setEngineOpt(r.dataset.eoptRange, r.value); drawEngineOptions(); };
  });
  $$('[data-eopt-browse]', card).forEach((n) => n.onclick = () => {
    const inp = $(`[data-eopt="${CSS.escape(n.dataset.eoptBrowse)}"]`, card);
    browseOptPath(n.dataset.eoptBrowse, n.dataset.kind, inp ? inp.value.trim() : '');
  });
  $$('[data-eopt-reset]', card).forEach((n) => n.onclick = () => {
    const o = S.eopts.data.options.find((x) => x.name === n.dataset.eoptReset);
    setEngineOpt(o.name, o.default); drawEngineOptions();
  });
  $$('[data-eopt-drop]', card).forEach((n) => n.onclick = () => {
    delete S.draft.engine[optKey()][n.dataset.eoptDrop];
    syncRawOptions(); updateSavebar(); drawEngineOptions();
  });
}

function ensureEngineOptions() {
  if (S.draft.engine.protocol === 'homemade') return;
  if (!S.eopts || S.eopts.sig !== eoptsSig()) loadEngineOptions(); else drawEngineOptions();
}

// engine binary picker
function enginePath() {
  const e = S.draft.engine;
  if (!e.name) return '';
  if (e.name.startsWith('/') || !e.dir) return e.name;
  return e.dir.replace(/\/+$/, '') + '/' + e.name;
}

function engineBinaryHTML() {
  const e = S.draft.engine;
  const homemade = e.protocol === 'homemade';
  return `<div class="card enginepick">
    <div>
      <h3>Engine binary</h3>
      ${homemade ? `<div>Built-in engine <b>${esc(e.name)}</b> <span class="subtle">(homemade)</span></div>`
        : `<div class="mono">${esc(enginePath()) || '<span class="subtle">none selected</span>'}</div>
           <div class="subtle" style="margin-top:4px">${esc(e.protocol)}${e.working_dir ? ` · runs in ${esc(e.working_dir)}` : ''}</div>`}
    </div>
    <button class="primary" id="pickEngine">${ic('folder-open')}Choose engine binary…</button>
  </div>`;
}

function bindEngineBinary(b) {
  $('#pickEngine').onclick = () => filePicker(enginePath() || '', async (path, close) => {
    let d;
    try { d = await api('POST', '/api/engine/detect', { path }); } catch (e) { toast(e.message, 'err'); return; }
    close();
    const e = S.draft.engine;
    e.dir = d.dir; e.name = d.name; e.protocol = d.protocol; e.working_dir = '';
    toast(`Detected ${d.id || d.name} (${d.protocol}). Save to keep it.`, 'ok');
    S.probe = null;
    renderBody(); // the options panel notices the new binary and reloads
  });
}

function fmtSize(n) {
  if (n < 1024) return `${n} B`;
  if (n < 1048576) return `${(n / 1024).toFixed(0)} KB`;
  return `${(n / 1048576).toFixed(1)} MB`;
}

// filePicker browses the server's filesystem (not the browser's machine).
// With opts.dirs it picks a folder: the one being shown, or a highlighted one.
function filePicker(start, onPick, opts = {}) {
  const dirs = !!opts.dirs;
  const title = opts.title || 'Choose engine binary';
  const goLabel = opts.goLabel || 'Use this engine';
  const busyLabel = opts.goLabel ? 'Checking…' : 'Checking engine…';
  const state = { path: start, hidden: false, selected: null, data: null };
  modal(`<h2>${esc(title)}</h2>
    <p class="subtle" style="margin-top:-8px">Browsing the machine running shinkansen. ${dirs ? 'Double-click a folder, or use its arrow, to open it; the open folder is used unless you select one.' : opts.title ? '' : 'Executables are highlighted in green.'}</p>
    <div class="fp-places" id="fpPlaces"></div>
    <div class="fp-bar"><button class="small icon-only" id="fpUp" title="Parent folder" aria-label="Parent folder">${ic('parent-dir')}</button><input id="fpPath" class="mono" autocapitalize="off" autocorrect="off" enterkeyhint="go" spellcheck="false" placeholder="/path/to/folder — press Enter"></div>
    <div class="fp-list${dirs ? ' dirs' : ''}" id="fpList"><div class="empty" style="padding:10px">Loading…</div></div>
    <label class="subtle" style="display:flex;gap:6px;align-items:center;margin-top:8px"><input type="checkbox" id="fpHidden"> Show hidden files</label>
    <div class="buttons"><span class="subtle mono" id="fpSel" style="margin-right:auto;align-self:center"></span>
      <button data-close>${ic('x')}Cancel</button><button class="primary" id="fpGo" disabled>${ic('check')}${esc(goLabel)}</button></div>`, (m, close) => {
    m.querySelector('.modal').classList.add('wide');
    const join = (dir, name) => `${dir === '/' ? '' : dir}/${name}`;
    const load = async (path) => {
      try {
        const d = await api('GET', `/api/fs?path=${encodeURIComponent(path)}${state.hidden ? '&hidden=1' : ''}`);
        // A file path opens its folder with the file preselected.
        const req = d.requested || '';
        const cut = req.lastIndexOf('/');
        const reqDir = cut <= 0 ? '/' : req.slice(0, cut), base = req.slice(cut + 1);
        state.selected = dirs ? null
          : reqDir === d.path && d.entries.some((e) => !e.dir && e.name === base) ? join(d.path, base) : null;
        state.data = d; state.path = d.path;
        draw();
      } catch (e) {
        // Never leave the picker stuck on "Loading…": show the error, and
        // fall back to the server's working directory if nothing is shown yet.
        if (!state.data && path !== '') { await load(''); toast(e.message, 'err'); return; }
        $('#fpList', m).innerHTML = `<div class="banner err" style="margin:10px">${esc(e.message)}</div>`;
      }
    };
    const draw = () => {
      const d = state.data;
      $('#fpPath', m).value = d.path;
      $('#fpUp', m).disabled = !d.parent;
      $('#fpPlaces', m).innerHTML = (d.places || []).map((p) => `<button class="small" data-place="${esc(p.path)}">${ic(p.label === 'Home' ? 'home' : p.path === '/' ? 'server' : 'folder')}${esc(p.label)}</button>`).join('');
      $$('[data-place]', m).forEach((n) => n.onclick = () => load(n.dataset.place));
      $('#fpList', m).innerHTML = d.entries.length ? d.entries.map((e, i) => `
        <div class="fp-row ${e.dir ? 'dir' : e.exec ? 'exec' : 'file'} ${state.selected === join(d.path, e.name) ? 'sel' : ''}" data-i="${i}">
          <span class="ic">${ic(e.dir ? 'folder' : e.exec ? 'terminal' : 'file')}</span><span class="nm">${esc(e.name)}</span>${e.dir && dirs ? `<button class="small icon-only" data-open title="Open folder" aria-label="Open ${esc(e.name)}">${ic('chevron-right')}</button>` : `<span class="subtle">${e.dir ? '' : fmtSize(e.size)}</span>`}</div>`).join('')
        : '<div class="empty" style="padding:10px">Empty folder</div>';
      $$('.fp-row', m).forEach((row) => {
        const e = d.entries[+row.dataset.i];
        const full = join(d.path, e.name);
        if (dirs) {
          // Click selects a folder, double-click opens it; files are only shown for context.
          row.onclick = () => { if (e.dir) { state.selected = state.selected === full ? null : full; draw(); } };
          row.ondblclick = () => { if (e.dir) load(full); };
          const open = $('[data-open]', row);
          if (open) open.onclick = (ev) => { ev.stopPropagation(); load(full); };
        } else {
          row.onclick = () => { if (e.dir) load(full); else { state.selected = full; draw(); } };
          row.ondblclick = () => { if (!e.dir) { state.selected = full; go(); } };
        }
      });
      const sel = $('.fp-row.sel', m); if (sel) sel.scrollIntoView({ block: 'nearest' });
      const pick = picked();
      $('#fpSel', m).textContent = pick ? (dirs ? pick : pick.split('/').pop()) : '';
      $('#fpGo', m).disabled = !pick;
    };
    const picked = () => state.selected || (dirs && state.data ? state.data.path : null);
    const go = async () => {
      const pick = picked();
      if (!pick) return;
      const btn = $('#fpGo', m); btn.disabled = true; btn.innerHTML = `${spinner()}${esc(busyLabel)}`;
      await onPick(pick, close);
      btn.disabled = false; btn.innerHTML = `${ic('check')}${esc(goLabel)}`;
    };
    $('#fpUp', m).onclick = () => state.data && state.data.parent && load(state.data.parent);
    $('#fpPath', m).onkeydown = (ev) => { if (ev.key === 'Enter') { ev.preventDefault(); load($('#fpPath', m).value.trim()); } };
    $('#fpHidden', m).onchange = (ev) => { state.hidden = ev.target.checked; load(state.path); };
    $('#fpGo', m).onclick = go;
    load(start);
  });
}

// settings extras: token + account
function settingsExtraHTML(b) {
  const acct = S.account;
  return `<div class="card"><h3>Lichess account</h3>
    <div class="form">
      <div class="field wide"><label class="lbl">API token ${S.tokenHint ? `<span class="subtle">(current: ${esc(S.tokenHint)})</span>` : '<span style="color:var(--yellow)">(none set)</span>'}</label>
        <div style="display:flex;gap:8px"><input id="tokenIn" type="password" placeholder="lip_…" autocomplete="off"><button id="tokenBtn">${ic('shield-check')}Save & verify</button></div>
        <div class="help">Create one at <a href="${esc((b.url || 'https://lichess.org/').replace(/\/$/, ''))}/account/oauth/token/create?scopes[]=bot:play&scopes[]=tournament:write&scopes[]=team:write&description=shinkansen" target="_blank" rel="noopener">lichess.org/account/oauth/token</a> with the <code>bot:play</code> scope, plus <code>tournament:write</code> if the bot should join team arenas. Stored in the data directory with owner-only permissions.</div></div>
    </div>
    <div style="margin-top:12px"><button id="acctBtn" class="small">${ic('user-check')}Check account</button> <span id="acctOut">${acct ? accountSummary(acct) : ''}</span></div>
  </div>`;
}

function accountSummary(a) {
  if (a.error) return `<span style="color:var(--red)">${esc(a.error)}</span>`;
  return `<b>${playerHTML(cur(), a.title, a.username)}</b> ${a.title === 'BOT' ? '<span class="pill running">BOT account</span>' : `<span class="pill error">not a BOT account</span> <button class="small danger" id="upgradeBtn">${ic('bot')}Upgrade to BOT…</button>`}`;
}

function dangerHTML() {
  return `<details class="section"><summary style="color:var(--red)">Danger zone</summary><div class="body">
    <p class="subtle">Deleting removes this bot's configuration and game history from shinkansen. It does not affect the lichess account.</p>
    <button class="danger solid" id="delBtn">${ic('trash')}Delete bot</button></div></details>`;
}

function bindSettingsExtra(b) {
  $('#tokenBtn').onclick = async () => {
    const token = $('#tokenIn').value.trim(); if (!token) return;
    const r = await act(() => api('PUT', `/api/bots/${b.id}/token`, { token }));
    S.account = r.verified ? { username: r.username, title: r.title } : { error: r.error || 'token rejected' };
    toast(r.verified ? `Token belongs to ${r.username}` : `Saved, but verification failed: ${r.error}`, r.verified ? 'ok' : 'err');
    const dirty = isDirty(), keep = S.draft;
    await loadConfig(b);
    if (dirty) S.draft = keep; // a stale token mask in the draft is ignored by the server
    renderBody();
  };
  $('#acctBtn').onclick = async () => {
    try { S.account = await api('GET', `/api/bots/${b.id}/account`); } catch (e) { S.account = { error: e.message }; }
    $('#acctOut').innerHTML = accountSummary(S.account); bindUpgrade(b);
  };
  bindUpgrade(b);
  $('#delBtn').onclick = async () => {
    if (!confirm(`Delete bot "${b.name}" and its history? This cannot be undone.`)) return;
    await act(() => api('DELETE', `/api/bots/${b.id}`), 'Deleted');
    S.draft = null; S.orig = null; S.sel = null; await refreshBots(); render();
  };
}

function bindUpgrade(b) {
  const u = $('#upgradeBtn'); if (!u) return;
  u.onclick = () => modal(`<h2>Upgrade to BOT account</h2>
    <p>This is <b>permanent</b>: <b>${esc(S.account.username)}</b> will become a BOT account and can no longer play as a human. Lichess only allows this for accounts that have not played any games.</p>
    <div class="row"><label>Type the account name to confirm</label><input id="upConfirm" autocomplete="off"></div>
    <div class="buttons"><button data-close>${ic('x')}Cancel</button><button class="danger solid" id="upGo">${ic('bot')}Upgrade permanently</button></div>`, (m, close) => {
    $('#upGo', m).onclick = async () => {
      await act(() => api('POST', `/api/bots/${b.id}/upgrade`, { confirm: $('#upConfirm', m).value }), 'Account upgraded to BOT');
      close(); S.account = await api('GET', `/api/bots/${b.id}/account`); renderBody();
    };
  });
}

// ---------- YAML ----------
async function renderYAML(el, b) {
  el.innerHTML = '<div class="empty">Loading…</div>';
  let r; try { r = await api('GET', `/api/bots/${b.id}/config`); } catch (e) { el.innerHTML = `<div class="banner err">${esc(e.message)}</div>`; return; }
  el.innerHTML = `<div class="card"><h3>Raw configuration</h3>
    <p class="subtle">Same layout as lichess-bot's <code>config.yml</code> — you can paste an existing lichess-bot config here. The token is masked; leave it as-is to keep the stored one.</p>
    <textarea class="mono" id="yamlTa" rows="32" spellcheck="false">${esc(r.yaml)}</textarea>
    <div class="savebar"><button class="primary" id="yamlSave">${ic('save')}Save YAML</button><button id="yamlReload">${ic('refresh')}Reload</button></div></div>`;
  $('#yamlSave').onclick = async () => { await act(() => api('PUT', `/api/bots/${b.id}/yaml`, { yaml: $('#yamlTa').value }), 'Saved'); S.draft = null; await refreshBots(); renderSidebar(); renderHead(); };
  $('#yamlReload').onclick = () => renderYAML(el, b);
}

// ---------- modals ----------
function modal(html, bind) {
  const bg = document.createElement('div');
  bg.className = 'modal-bg';
  bg.innerHTML = `<div class="modal">${html}</div>`;
  document.body.appendChild(bg);
  const close = () => bg.remove();
  bg.addEventListener('mousedown', (e) => { if (e.target === bg) close(); });
  $$('[data-close]', bg).forEach((n) => n.onclick = close);
  const first = $('input, textarea, select', bg); if (first && !isTouch()) first.focus();
  bind && bind(bg, close);
}

function newBotModal() {
  modal(`<h2>New bot</h2>
    <div class="row"><label>Name</label><input id="nbName" placeholder="e.g. Stockfish 1 thread"></div>
    <div class="row"><label>Lichess API token (bot:play scope) — optional, can be added later</label><input id="nbToken" type="password" autocomplete="off" placeholder="lip_…"></div>
    <details><summary class="subtle">Import a lichess-bot config.yml instead</summary><div class="row" style="margin-top:8px"><textarea class="mono" id="nbYaml" rows="10" placeholder="token: ...&#10;engine:&#10;  dir: ./engines/&#10;  name: stockfish"></textarea></div></details>
    <div class="buttons"><button data-close>${ic('x')}Cancel</button><button class="primary" id="nbGo">${ic('plus')}Create bot</button></div>`, (m, close) => {
    $('#nbGo', m).onclick = async () => {
      const r = await act(() => api('POST', '/api/bots', { name: $('#nbName', m).value.trim(), token: $('#nbToken', m).value.trim(), yaml: $('#nbYaml', m).value }), 'Bot created');
      close(); await refreshBots(); S.sel = r.id; S.tab = 'engine'; S.draft = null; localStorage.setItem('sel', r.id); render();
    };
  });
}

function cloneModal(b) {
  modal(`<h2>Clone ${esc(b.name)}</h2>
    <p class="subtle" style="margin:-6px 0 14px">Creates a new bot with the same saved settings: engine, opening books, challenge filters, matchmaking, greetings and so on. Game history is not copied.</p>
    ${isDirty() ? '<div class="banner warn">This bot has unsaved changes. The clone gets the last saved settings.</div>' : ''}
    <div class="row"><label for="clName">Name</label><input id="clName" value="${esc(`${b.name} (copy)`)}"></div>
    <div class="row"><label for="clToken">Lichess API token for the new bot — optional, can be added later</label><input id="clToken" type="password" autocomplete="off" placeholder="lip_…">
      <div class="help">The original's token is not copied: each bot needs its own lichess BOT account.</div></div>
    <div class="buttons"><button data-close>${ic('x')}Cancel</button><button class="primary" id="clGo">${ic('copy')}Clone bot</button></div>`, (m, close) => {
    const name = $('#clName', m); name.select();
    $('#clGo', m).onclick = async () => {
      const token = $('#clToken', m).value.trim();
      const r = await act(() => api('POST', `/api/bots/${b.id}/clone`, { name: name.value.trim(), token }), 'Bot cloned');
      close();
      await refreshBots();
      // Without a token the next step is adding one, on the Settings tab.
      S.sel = r.id; S.tab = token ? 'overview' : 'settings';
      S.draft = null; S.orig = null; S.yaml = null; S.probe = null; S.history = null; S.account = null; S.logs = []; S.logsLoaded = false;
      localStorage.setItem('sel', r.id); localStorage.setItem('tab', S.tab);
      render();
    };
  });
}

function challengeModal(b) {
  const variants = VARIANTS().filter((v) => v !== 'fromPosition');
  modal(`<h2>Challenge a player</h2>
    <div class="row"><label>Username</label><input id="cU" placeholder="maia1"></div>
    <div class="row"><label>Variant</label><select id="cV">${variants.map((v) => `<option>${esc(v)}</option>`).join('')}</select></div>
    <div class="row" style="display:grid;grid-template-columns:1fr 1fr 1fr;gap:8px">
      <div><label>Minutes</label><input id="cB" type="number" value="3" min="0" step="0.25"></div>
      <div><label>Increment (s)</label><input id="cI" type="number" value="2" min="0"></div>
      <div><label>or days/move</label><input id="cD" type="number" value="0" min="0"></div>
    </div>
    <div class="row" style="display:grid;grid-template-columns:1fr 1fr;gap:8px">
      <div><label>Color</label><select id="cC"><option>random</option><option>white</option><option>black</option></select></div>
      <div><label>Mode</label><select id="cR"><option value="false">casual</option><option value="true">rated</option></select></div>
    </div>
    <div class="buttons"><button data-close>${ic('x')}Cancel</button><button class="primary" id="cGo">${ic('send')}Send challenge</button></div>`, (m, close) => {
    $('#cGo', m).onclick = async () => {
      await act(() => api('POST', `/api/bots/${b.id}/challenges`, {
        username: $('#cU', m).value.trim(), variant: $('#cV', m).value, color: $('#cC', m).value,
        rated: $('#cR', m).value === 'true', base: Math.round(parseFloat($('#cB', m).value || '0') * 60),
        increment: parseInt($('#cI', m).value || '0', 10), days: parseInt($('#cD', m).value || '0', 10),
      }), 'Challenge sent');
      close();
    };
  });
}

// ---------- account menu ----------
// The menu lives outside the top bar, which is redrawn on every update, so
// it stays open (and keeps focus) while the bar refreshes behind it.
const MENU_ITEMS = [
  ['Move lag', 'gauge', () => latencyModal(), 'small-only'], // in the top bar on wide screens
  ['Server settings', 'server', () => settingsModal()],
  [() => (notifyOn() ? 'Game notifications: on' : 'Game notifications: off'), () => (notifyOn() ? 'bell' : 'bell-off'), () => toggleNotify()],
  [() => (soundOn() ? 'Game sounds: on' : 'Game sounds: off'), () => (soundOn() ? 'volume' : 'volume-x'), () => toggleSound()],
  ['Theme', 'palette', () => themeModal()],
  ['Change password', 'key', () => passwordModal()],
  null, // separator
  ['Log out', 'log-out', async () => { await api('POST', '/api/logout', {}); S.me = null; if (es) es.close(); render(); }],
];

// ---------- game notifications ----------
// A system notification when any bot starts a game, from the browser's
// Notification API: a per-browser choice (kept in localStorage), shown while
// a panel tab is open. Each game's notification is tagged with its id, so
// several open tabs make one notification, not one each.
const notifySupported = () => 'Notification' in window && window.isSecureContext;
const notifyOn = () => notifySupported() && Notification.permission === 'granted' && localStorage.getItem('notifyGames') === '1';
let knownGames = null; // game ids seen so far; null until the first load

async function toggleNotify() {
  if (notifyOn()) { localStorage.removeItem('notifyGames'); toast('Game notifications off'); return; }
  if (!notifySupported()) {
    toast(window.isSecureContext ? 'This browser does not support notifications' : 'Notifications need the panel to be opened over https', 'err');
    return;
  }
  let perm = Notification.permission;
  if (perm === 'default') perm = await Notification.requestPermission();
  if (perm !== 'granted') { toast('Notifications are blocked for this site: allow them in the browser\'s site settings', 'err'); return; }
  localStorage.setItem('notifyGames', '1');
  toast('You will be notified when a game starts', 'ok');
}

// notifyNewGames compares the games in progress with those seen before and
// announces the new ones. Games already running when the page loads (or
// reconnects after a restart: same ids) are not announced. A new game is
// listed before its details arrive from lichess (no color yet): it is left
// out of the known games until they do, and announced then.
function notifyNewGames() {
  const now = new Set();
  const fresh = [];
  for (const b of S.bots) {
    for (const g of b.games || []) {
      const isNew = knownGames && !knownGames.has(g.id);
      if (isNew && !g.color) continue;
      now.add(g.id);
      if (isNew) fresh.push([b, g]);
    }
  }
  knownGames = now;
  if (!notifyOn()) return;
  for (const [b, g] of fresh) {
    const opp = `${g.opponent_title ? g.opponent_title + ' ' : ''}${g.opponent}${g.opponent_rating ? ` (${g.opponent_rating})` : ''}`;
    const kind = [g.rated ? 'rated' : 'casual', g.variant !== 'standard' ? g.variant : '', g.time_control, g.speed].filter(Boolean).join(' ');
    try {
      const n = new Notification(`${b.name}: game started`, {
        body: `vs ${opp}\n${kind} · playing ${g.color}`,
        tag: `game-${g.id}`, icon: '/static/favicon.svg',
      });
      n.onclick = () => {
        window.focus(); n.close();
        S.sel = b.id; localStorage.setItem('sel', b.id);
        if (S.view === 'panel') { S.tab = 'overview'; localStorage.setItem('tab', 'overview'); render(); }
      };
    } catch { /* e.g. Android Chrome allows only service-worker notifications */ }
  }
}

// ---------- game sounds ----------
// A game starting, moves, captures, and the end of a game, by result. Moves,
// captures and the start are recordings (static/sounds, from Lichess); the
// end-of-game chimes are made with the Web Audio API. A
// per-browser choice kept in localStorage, off by default. Browsers keep
// audio muted until the page has been clicked, so the context is created on
// the toggle and resumed on the first click after a reload.
const soundOn = () => localStorage.getItem('sounds') === '1';
let audioCtx = null;
let knownMoves = null; // game id -> { n: plies, p: pieces on the board }; null until the first load
let lastMoveSound = 0;

function audio() {
  if (!audioCtx) {
    const AC = window.AudioContext || window.webkitAudioContext;
    if (!AC) return null;
    audioCtx = new AC();
  }
  if (audioCtx.state === 'suspended') audioCtx.resume().catch(() => {});
  for (const name of SAMPLES) sample(audioCtx, name);
  return audioCtx;
}
document.addEventListener('pointerdown', () => { if (soundOn()) audio(); });
document.addEventListener('keydown', () => { if (soundOn()) audio(); });

function toggleSound() {
  if (soundOn()) { localStorage.removeItem('sounds'); toast('Game sounds off'); renderTVBar(); return; }
  if (!audio()) { toast('This browser does not support audio', 'err'); return; }
  localStorage.setItem('sounds', '1');
  toast('Game sounds on', 'ok');
  renderTVBar();
  playSound('start');
}

// Recorded sounds, by file name in static/sounds. Each is fetched and decoded
// once, the first time sound is on, so the first move doesn't wait for it.
const SAMPLES = ['Move', 'Capture', 'GenericNotify'];
const sampleBufs = new Map(); // name -> Promise of an AudioBuffer (null if it failed)
function sample(ctx, name) {
  if (!sampleBufs.has(name)) {
    sampleBufs.set(name, fetch(`/static/sounds/${name}.mp3`)
      .then((r) => (r.ok ? r.arrayBuffer() : Promise.reject(new Error(r.statusText))))
      // The callback form too: older Safari has no promise from decodeAudioData.
      .then((b) => new Promise((ok, bad) => { const p = ctx.decodeAudioData(b, ok, bad); if (p) p.then(ok, bad); }))
      .catch(() => { sampleBufs.delete(name); return null; }));
  }
  return sampleBufs.get(name);
}

// play starts a recording as soon as it is decoded, unless that took so long
// the sound would come late. rate nudges the pitch.
function play(ctx, name, { vol = 0.9, rate = 1 } = {}) {
  const asked = Date.now();
  sample(ctx, name).then((buf) => {
    if (!buf || Date.now() - asked > 1500) return;
    const src = ctx.createBufferSource(), g = ctx.createGain();
    src.buffer = buf;
    src.playbackRate.value = rate;
    g.gain.value = vol;
    src.connect(g).connect(ctx.destination);
    src.start();
  });
}

// chime is one struck note, like a soft bell: the note and a few overtones,
// the higher ones quieter and gone sooner.
function chime(ctx, freq, at, dur, vol = 0.11) {
  const t = ctx.currentTime + at;
  [[1, 1], [2, 0.3], [3, 0.1], [4.2, 0.04]].forEach(([mult, gain], i) => {
    const o = ctx.createOscillator(), g = ctx.createGain(), d = dur / (1 + i * 0.7);
    o.frequency.value = freq * mult;
    g.gain.setValueAtTime(0.0001, t);
    g.gain.linearRampToValueAtTime(vol * gain, t + 0.004);
    g.gain.exponentialRampToValueAtTime(0.0001, t + d);
    o.connect(g).connect(ctx.destination);
    o.start(t); o.stop(t + d + 0.02);
  });
}

// No two moves sound quite the same.
const vary = (x) => x * (0.97 + Math.random() * 0.06);

const SOUNDS = {
  start: (c) => { play(c, 'GenericNotify'); },
  move: (c) => { play(c, 'Move', { rate: vary(1) }); },
  capture: (c) => { play(c, 'Capture', { rate: vary(1) }); },
  win: (c) => { chime(c, 523, 0, 0.5); chime(c, 659, 0.13, 0.5); chime(c, 784, 0.26, 0.6); chime(c, 1047, 0.39, 1.1); },
  loss: (c) => { chime(c, 440, 0, 0.6); chime(c, 349, 0.2, 0.7); chime(c, 294, 0.4, 1.2); },
  draw: (c) => { chime(c, 587, 0, 0.6); chime(c, 587, 0.22, 1); },
  aborted: (c) => { chime(c, 392, 0, 0.5, 0.07); },
};

function playSound(name) {
  if (!soundOn() || !SOUNDS[name]) return;
  const ctx = audio();
  if (!ctx || ctx.state !== 'running') return;
  try { SOUNDS[name](ctx); } catch { /* ignore */ }
}

const pieceCount = (fen) => (fen ? (fen.split(' ')[0].match(/[a-z]/gi) || []).length : 0);

// soundGameUpdates compares the games in progress with the last refresh:
// a start sound for new games, a move or capture sound for games that
// moved on (one sound per refresh, however many games moved). Games already
// running when the page loads are not announced.
function soundGameUpdates() {
  const now = new Map();
  let started = false, moved = false, captured = false;
  for (const b of S.bots) {
    for (const g of b.games || []) {
      const cur = { n: (g.moves || []).length, p: pieceCount(g.fen) };
      now.set(g.id, cur);
      if (!knownMoves) continue;
      const prev = knownMoves.get(g.id);
      if (!prev) { started = true; continue; }
      if (cur.n > prev.n) { moved = true; if (g.fen && cur.p < prev.p) captured = true; }
    }
  }
  knownMoves = now;
  if (started) playSound('start');
  else if (moved && Date.now() - lastMoveSound > 80) { lastMoveSound = Date.now(); playSound(captured ? 'capture' : 'move'); }
}

// Round badge with the account's first letter.
const avatarHTML = () => `<span class="avatar" aria-hidden="true">${esc((S.me?.username || '?').slice(0, 1).toUpperCase())}</span>`;

const menuItems = (m) => $$('[role=menuitem]', m).filter((n) => n.offsetParent); // the ones shown

function openMenu() {
  closeMenu();
  S.menuOpen = true;
  const m = document.createElement('div');
  m.id = 'userMenu'; m.className = 'menu'; m.setAttribute('role', 'menu');
  m.setAttribute('aria-label', 'Account');
  const head = document.createElement('div');
  head.className = 'menu-head'; head.setAttribute('role', 'none');
  head.innerHTML = `${avatarHTML()}<div><div class="sub">Signed in as</div><div class="who">${esc(S.me?.username)}</div></div>`;
  m.appendChild(head);
  MENU_ITEMS.forEach((item) => {
    if (!item) { const sep = document.createElement('div'); sep.className = 'menu-sep'; sep.setAttribute('role', 'separator'); m.appendChild(sep); return; }
    const [label, icon, fn, cls] = item.map((x, i) => (i < 2 && typeof x === 'function' ? x() : x));
    const it = document.createElement('button');
    it.type = 'button'; it.setAttribute('role', 'menuitem'); it.tabIndex = -1;
    if (cls) it.className = cls;
    it.innerHTML = `${ic(icon)}<span>${esc(label)}</span>`;
    it.onclick = () => { closeMenu(true); fn(); };
    m.appendChild(it);
  });
  m.addEventListener('keydown', (e) => {
    const items = menuItems(m);
    const i = items.indexOf(document.activeElement);
    const go = (k) => { e.preventDefault(); items[(k + items.length) % items.length].focus(); };
    if (e.key === 'ArrowDown') go(i + 1);
    else if (e.key === 'ArrowUp') go(i - 1);
    else if (e.key === 'Home') go(0);
    else if (e.key === 'End') go(items.length - 1);
    else if (e.key === 'Escape') { e.preventDefault(); closeMenu(true); }
    else if (e.key === 'Tab') closeMenu();
  });
  document.body.appendChild(m);
  placeMenu();
  const btn = $('#menuBtn'); if (btn) btn.setAttribute('aria-expanded', 'true');
  menuItems(m)[0].focus();
  setTimeout(() => document.addEventListener('pointerdown', menuOutside), 0);
}

window.addEventListener('resize', () => placeMenu());

function placeMenu() {
  const m = $('#userMenu'), btn = $('#menuBtn');
  if (!m || !btn) return;
  const r = btn.getBoundingClientRect();
  m.style.top = `${r.bottom + 6}px`;
  m.style.right = `${Math.max(8, window.innerWidth - r.right)}px`;
}

function menuOutside(e) {
  const m = $('#userMenu');
  if (m && !m.contains(e.target) && !e.target.closest('#menuBtn')) closeMenu();
}

function closeMenu(refocus = false) {
  S.menuOpen = false;
  const m = $('#userMenu'); if (m) m.remove();
  document.removeEventListener('pointerdown', menuOutside);
  const btn = $('#menuBtn');
  if (btn) { btn.setAttribute('aria-expanded', 'false'); if (refocus) btn.focus(); }
}

function settingsModal() {
  const cur = S.settings?.max_games || 0;
  modal(`<h2>Server settings</h2>
    <div class="row"><label for="setMax">Max games at once, all bots together</label>
      <input id="setMax" type="number" min="0" step="1" value="${cur}">
      <div class="help">Keeps the machine from being overloaded: no bot accepts a challenge, sends a matchmaking challenge or picks up a correspondence game while this many are in use. 0 means no limit. Each bot's own concurrency setting still applies. Games already running are never stopped, and challenges you send or accept by hand, and arena (tournament) games, are allowed through: they can take the server past the limit, and count toward it.</div></div>
    <div class="row"><label><input id="setShare" type="checkbox" ${S.settings?.share_threads ? 'checked' : ''}> Share engine threads between games</label>
      <div class="help">Splits the machine's threads between all games being played, across every bot: one game searches with all of them, two games get half each, three a third each, and so on (never less than one). The split is redone whenever a game starts or ends, and engines are told mid-game. While this is on it replaces each engine's own Threads option. Applies to UCI engines with a Threads option.</div></div>
    <div class="row"><label for="setThreads">Threads to share</label>
      <input id="setThreads" type="number" min="0" step="1" value="${S.settings?.threads || 0}">
      <div class="help">0 uses every CPU core (this machine has ${S.settings?.cpu_cores || '?'}). Set a lower number to leave cores free.</div></div>
    <div class="row"><label><input id="setOneFast" type="checkbox" ${S.settings?.many_fast_games ? '' : 'checked'}> One fast game at a time, all bots together</label>
      <div class="help">Fast games have a minute or less a side and no increment. Once moves come fast, lichess takes only one request every 300 ms from this whole server, so two such games run each other's clocks down. While one is being played, bots offer and accept only slower games. Arena games and challenges you send or accept by hand are allowed through.</div></div>
    <div class="buttons"><button data-close>${ic('x')}Cancel</button><button class="primary" id="setGo">${ic('save')}Save</button></div>`, (m, close) => {
    $('#setGo', m).onclick = async () => {
      const n = Number($('#setMax', m).value), th = Number($('#setThreads', m).value);
      if (!Number.isInteger(n) || n < 0 || !Number.isInteger(th) || th < 0) { toast('Enter a whole number, 0 or more', 'err'); return; }
      const res = await act(() => api('PUT', '/api/settings', { max_games: n, share_threads: $('#setShare', m).checked, threads: th, many_fast_games: !$('#setOneFast', m).checked }), 'Settings saved');
      if (res) { S.settings = res; renderTopbar(); close(); }
    };
  });
}

function passwordModal() {
  modal(`<h2>Change password</h2>
    <div class="row"><label>Current password</label><input id="pwC" type="password" autocomplete="current-password"></div>
    <div class="row"><label>New password (min. 8 characters)</label><input id="pwN" type="password" autocomplete="new-password"></div>
    <div class="row"><label>Repeat new password</label><input id="pwR" type="password" autocomplete="new-password"></div>
    <div class="buttons"><button data-close>${ic('x')}Cancel</button><button class="primary" id="pwGo">${ic('key')}Change password</button></div>`, (m, close) => {
    $('#pwGo', m).onclick = async () => {
      if ($('#pwN', m).value !== $('#pwR', m).value) { toast('Passwords do not match', 'err'); return; }
      await act(() => api('POST', '/api/password', { current: $('#pwC', m).value, new: $('#pwN', m).value }), 'Password changed');
      close();
    };
  });
}

// ---------- TV: every game in progress, across all bots ----------
function setView(view, botId) {
  S.view = view;
  if (botId) {
    S.sel = botId; localStorage.setItem('sel', botId);
    S.tab = 'overview'; localStorage.setItem('tab', 'overview');
  }
  const path = pathOf(view);
  if (location.pathname !== path) history.pushState(null, '', path);
  render();
}

// Plain clicks switch views in place; modified clicks open a new tab as usual.
function bindViewLink(a, view) {
  if (a) a.onclick = (ev) => { if (ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.button) return; ev.preventDefault(); setView(view); };
}

window.addEventListener('popstate', () => {
  const v = viewOf(location.pathname);
  if (v !== S.view) { S.view = v; render(); }
});

document.addEventListener('keydown', (e) => {
  if (['history', 'analytics', 'tournaments'].includes(S.view) && S.me && !$('.modal-bg') && e.key === 'Escape' && !e.target.closest?.('input, select')) { setView('panel'); return; }
  if (S.view !== 'tv' || !S.me || $('.modal-bg')) return;
  if (e.key === 'Escape' && !document.fullscreenElement) setView('panel');
  else if ((e.key === 'f' || e.key === 'F') && !e.metaKey && !e.ctrlKey && !e.altKey) toggleFullscreen();
  else if ((e.key === 's' || e.key === 'S') && !e.metaKey && !e.ctrlKey && !e.altKey) toggleSound();
});

function toggleFullscreen() {
  if (document.fullscreenElement) document.exitFullscreen?.();
  else document.documentElement.requestFullscreen?.().catch(() => {});
}
document.addEventListener('fullscreenchange', () => { if (S.view === 'tv') renderTVBar(); });

function tvGames() {
  const out = [];
  for (const b of S.bots) for (const g of shownGames(b)) out.push({ b, g });
  // Oldest game first, so tiles keep their place as games come and go.
  return out.sort((x, y) => new Date(x.g.started_at) - new Date(y.g.started_at) || x.g.id.localeCompare(y.g.id));
}

function renderTVBar() {
  const el = $('#tvbar'); if (!el) return;
  const games = tvGames();
  const n = games.length;
  const playing = new Set(games.map((x) => x.b.id)).size;
  patchHTML(el, `
    <div class="brand"><img class="logo" src="/static/favicon.svg" alt=""><b>Shinkansen</b><span>TV</span></div>
    <div class="subtle">${n} game${n === 1 ? '' : 's'} in progress${n ? ` · ${playing} bot${playing === 1 ? '' : 's'} playing` : ''}</div>
    <div class="spacer"></div>
    ${latencyHeaderHTML()}
    <div class="conn ${S.connected ? 'ok' : 'bad'}">${S.connected ? 'live' : 'reconnecting…'}</div>
    <div class="bar-tools">
    <button class="icon-only" id="sndBtn" title="Game sounds: ${soundOn() ? 'on' : 'off'} (S)" aria-label="Game sounds ${soundOn() ? 'on' : 'off'}" aria-pressed="${soundOn()}">${ic(soundOn() ? 'volume' : 'volume-x')}</button>
    <button class="icon-only" id="themeBtn" title="Theme" aria-label="Theme">${ic('palette')}</button>
    ${document.fullscreenEnabled ? `<button id="fsBtn" title="Full screen (F)">${document.fullscreenElement ? `${ic('minimize')}<span class="lbl">Exit full screen</span>` : `${ic('maximize')}<span class="lbl">Full screen</span>`}</button>` : ''}
    <a class="tv-link" href="/" id="panelBtn" title="Back to the control panel (Esc)">${ic('dashboard')}<span class="lbl">Control panel</span></a>
    </div>`);
  const fs = $('#fsBtn'); if (fs) fs.onclick = toggleFullscreen; // iPhones have no full screen
  $('#sndBtn').onclick = toggleSound;
  $('#themeBtn').onclick = themeModal;
  bindViewLink($('#panelBtn'), 'panel');
  bindLatencyHeader();
}

// White's share of the eval bar, 0..1. The engine reports scores for the side
// it searches for, which is always the bot (also while pondering).
function evalFraction(st, color) {
  const e = st && st.eval;
  if (!e) return null;
  let cp;
  if (e[0] === '#') cp = e.includes('-') ? -10000 : 10000;
  else { cp = parseFloat(e) * 100; if (!Number.isFinite(cp)) return null; }
  if (color === 'black') cp = -cp;
  return 1 / (1 + Math.exp(-cp / 250));
}

// The eval bar beside the board, white's share filling from white's side.
function evalBarHTML(g) {
  const st = g.live, frac = evalFraction(st, g.color);
  if (frac == null) return '<div class="eval-bar empty"></div>';
  return `<div class="eval-bar${g.color === 'black' ? ' flip' : ''}" title="eval ${esc(st.eval)} (bot's view)"><div style="height:${(frac * 100).toFixed(1)}%"></div></div>`;
}

// The engine's win/draw/loss estimate under the board, from the bot's side
// (the bottom of the board): only for engines with UCI_ShowWDL, and empty
// until their first score.
function wdlBarHTML(g) {
  const st = g.live;
  if (!st || !st.show_wdl) return '';
  const w = st.wdl;
  const sum = w ? w[0] + w[1] + w[2] : 0;
  if (!sum) return '<div class="wdl-bar empty" title="win/draw/loss: waiting for the engine"></div>';
  const pct = w.map((x) => x * 100 / sum);
  const fmt = (x) => `${Math.round(x)}%`;
  return `<div class="wdl-bar" role="img" aria-label="win ${fmt(pct[0])}, draw ${fmt(pct[1])}, loss ${fmt(pct[2])}" title="win ${fmt(pct[0])} · draw ${fmt(pct[1])} · loss ${fmt(pct[2])} (bot's view)">`
    + `<div class="w" style="width:${pct[0].toFixed(1)}%"></div><div class="d" style="width:${pct[1].toFixed(1)}%"></div><div class="l" style="width:${pct[2].toFixed(1)}%"></div></div>`;
}

// A board with the eval bar beside it and the W/D/L bar under it.
function boardWrapHTML(g, board) {
  return `<div class="boardwrap">${board}${evalBarHTML(g)}${wdlBarHTML(g)}${gameResultHTML(g)}</div>`;
}

function tvTileHTML(b, g) {
  const flip = g.color === 'black';
  const moves = g.moves || [];
  const last = moves.length ? moves[moves.length - 1] : '';
  const board = g.fen ? boardHTML(g.fen, flip, last, `tv:${g.id}`, moves)
    : `<div class="board tv-nofen"><div>${esc(g.variant)}<br><span>${esc(moves.slice(-8).join(' '))}</span></div></div>`;
  const myClock = g.color === 'white' ? 'w' : 'b';
  const oppClock = myClock === 'w' ? 'b' : 'w';
  const whiteToMove = sideToMove(g) === 'w';
  const clock = (side) => { if (g.correspondence) return ''; const on = (side === 'w') === whiteToMove && g.status === 'started' && moves.length >= 2; return `<span class="clock ${on ? 'active' : ''}" data-clock="${esc(g.id)}:${side}">${fmtClock(clockLeft(g, side, on))}</span>`; };
  const st = g.live;
  const mode = st?.mode === 'thinking' ? '<span class="estat-mode on" title="thinking">●</span>'
    : st?.mode === 'pondering' ? '<span class="estat-mode pon" title="pondering">●</span>' : '';
  return `<div class="tv-tile${g.my_turn ? ' my-turn' : ''}${gameCardClass(g)}" data-bot="${esc(b.id)}" title="Open ${esc(b.name)} in the control panel">
    <div class="players"><span class="who">${playerHTML(b, g.opponent_title, g.opponent)} <span class="subtle">${g.opponent_rating || ''}</span></span>${materialHTML(g, oppClock)}${clock(oppClock)}</div>
    ${boardWrapHTML(g, board)}
    <div class="players"><span class="who">${playerHTML(b.username ? b : null, '', b.username || b.name)} <span class="subtle">${g.rating || ''}</span>${mode}</span>${materialHTML(g, myClock)}${clock(myClock)}</div>
    <div class="info">
      <a href="${esc(g.url)}" target="_blank" rel="noopener">${tcLabel(g)} · ${esc(g.variant)}${g.rated ? '' : ' · casual'}</a>
      <span>move ${Math.floor(moves.length / 2) + 1}</span>
      ${g.opening ? `<span class="opening" title="${esc(g.opening)}">${esc(g.opening)}</span>` : ''}
      ${st?.eval ? `<span class="mono">${esc(st.eval)}${st.depth ? ` · d${st.depth}` : ''}</span>` : ''}
    </div>
  </div>`;
}

const TV_MIN_SMALL = 240;
// Choose the column count that gives the biggest boards with every game on
// screen at once.
function tvLayout(el, n) {
  if (!n) return;
  const cs = getComputedStyle(el);
  const W = el.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight);
  const H = el.clientHeight - parseFloat(cs.paddingTop) - parseFloat(cs.paddingBottom);
  // Space a tile needs around its board, measured from a rendered tile.
  const t = el.querySelector('.tv-tile'), bd = t && t.querySelector('.board');
  const padX = t ? t.offsetWidth - bd.offsetWidth : 40, extraY = t ? t.offsetHeight - bd.offsetHeight : 110;
  const gap = 14;
  let best = { cols: 1, size: 0 };
  for (let cols = 1; cols <= n; cols++) {
    const rows = Math.ceil(n / cols);
    const byW = (W - gap * (cols - 1)) / cols - padX;
    const byH = (H - gap * (rows - 1)) / rows - extraY;
    const size = Math.floor(Math.min(byW, byH));
    if (size > best.size) best = { cols, size };
  }
  // On a small screen boards that all fit are too small to follow: show them
  // at a readable size, as many side by side as fit, and scroll.
  if (best.size < TV_MIN_SMALL && (W < 760 || H < 420)) {
    best.size = Math.floor(Math.min(W - padX, Math.max(H - extraY, TV_MIN_SMALL)));
    best.cols = Math.min(n, Math.max(1, Math.floor((W + gap) / (best.size + padX + gap))));
  }
  el.style.setProperty('--tv-cols', best.cols);
  el.style.setProperty('--tv-board', `${Math.max(best.size, 160)}px`); // below this, scroll instead
}

function renderTV() {
  const el = $('#tvgrid'); if (!el) return;
  const games = tvGames();
  if (!games.length) {
    const running = S.bots.filter((b) => b.status === 'running').length;
    el.innerHTML = `<div class="tv-empty"><div class="big">No games in progress</div>
      <div class="subtle">${running}/${S.bots.length} bot${S.bots.length === 1 ? '' : 's'} running. Games appear here as soon as they start.</div></div>`;
    return;
  }
  patchHTML(el, games.map(({ b, g }) => tvTileHTML(b, g)).join(''));
  tvLayout(el, games.length);
  $$('.tv-tile', el).forEach((t) => t.onclick = (ev) => { if (!ev.target.closest('a')) setView('panel', t.dataset.bot); });
}

window.addEventListener('resize', () => { const el = $('#tvgrid'); if (S.view === 'tv' && el) tvLayout(el, tvGames().length); });

// ---------- game history: every bot's games in one list ----------
// The server merges, filters and pages the finished games (bot.History, GET
// /api/history); games in progress come from the bots' snapshots and go on
// top of the first page.
const HS_FILTERS = ['bot', 'result', 'speed', 'days', 'rated', 'color'];
const HS_PAGE = 100;
const HS = {
  f: (() => { try { return JSON.parse(localStorage.getItem('hsFilters')) || {}; } catch { return {}; } })(),
  q: '', offset: 0, data: null, err: '', seq: 0, timer: 0,
};

function renderHsBar() {
  const el = $('#hsbar'); if (!el) return;
  patchHTML(el, `
    <div class="brand"><img class="logo" src="/static/favicon.svg" alt=""><b>Shinkansen</b><span>Game history</span></div>
    <div class="subtle">${HS.data ? plural(HS.data.total, 'game') : ''}</div>
    <div class="spacer"></div>
    <div class="conn ${S.connected ? 'ok' : 'bad'}">${S.connected ? 'live' : 'reconnecting…'}</div>
    <a class="tv-link" href="/" id="hsPanelBtn" title="Back to the control panel (Esc)">${ic('dashboard')}<span class="lbl">Control panel</span></a>`);
  bindViewLink($('#hsPanelBtn'), 'panel');
}

async function loadAllHistory() {
  const seq = ++HS.seq;
  const q = new URLSearchParams({ limit: HS_PAGE, offset: HS.offset });
  for (const k of HS_FILTERS) if (HS.f[k]) q.set(k, HS.f[k]);
  if (HS.q.trim()) q.set('q', HS.q.trim());
  try {
    const d = await api('GET', `/api/history?${q}`);
    if (seq !== HS.seq) return; // a later request is on its way
    HS.data = d; HS.offset = d.offset; HS.err = '';
  } catch (e) {
    if (seq !== HS.seq) return;
    HS.err = e.message;
  }
  if (S.view === 'history' && S.me) { renderHsBar(); renderHsFilters(); renderAllHistory(); }
}

// hsChanged loads the first page again after a filter changed.
function hsChanged() {
  clearTimeout(HS.timer);
  localStorage.setItem('hsFilters', JSON.stringify(HS.f));
  HS.offset = 0;
  renderHsFilters();
  loadAllHistory();
}

function renderHsFilters() {
  const el = $('#hsfilters'); if (!el) return;
  // A deleted bot cannot be picked any more: do not keep filtering by it.
  if (HS.f.bot && !S.bots.some((b) => b.id === HS.f.bot)) HS.f.bot = '';
  const speeds = [...new Set([...(HS.data?.speed_list || []), ...(HS.f.speed ? [HS.f.speed] : [])])].sort();
  const sel = (k, label, opts) => `<label>${label}<select data-f="${k}">${opts.map(([v, l]) => `<option value="${esc(v)}">${esc(l)}</option>`).join('')}</select></label>`;
  patchHTML(el, `<div class="an-filters" role="group" aria-label="Filters">
    ${sel('bot', 'Bot', [['', 'All bots'], ...S.bots.map((b) => [b.id, b.name])])}
    ${sel('result', 'Result', [['', 'All'], ['win', 'Wins'], ['loss', 'Losses'], ['draw', 'Draws'], ['aborted', 'Aborted']])}
    ${sel('speed', 'Time control', [['', 'All'], ...speeds.map((s) => [s, s])])}
    ${sel('days', 'Period', [['', 'All time'], ['1', 'Last 24 hours'], ['7', 'Last 7 days'], ['30', 'Last 30 days'], ['90', 'Last 90 days'], ['365', 'Last year']])}
    ${sel('rated', 'Rated', [['', 'Rated and casual'], ['rated', 'Rated only'], ['casual', 'Casual only']])}
    ${sel('color', 'Color', [['', 'Both'], ['white', 'As white'], ['black', 'As black']])}
    <label class="hs-q">Search<input type="search" id="hsQ" placeholder="Opponent, opening or game ID"></label>
    ${hsFiltered() ? `<button class="small link" id="hsReset">${ic('x')}Clear filters</button>` : ''}
  </div>`);
  $$('select[data-f]', el).forEach((s) => {
    s.value = HS.f[s.dataset.f] || '';
    s.onchange = () => { HS.f[s.dataset.f] = s.value; hsChanged(); };
  });
  const inp = $('#hsQ');
  if (inp.value !== HS.q) inp.value = HS.q;
  inp.oninput = () => { HS.q = inp.value; clearTimeout(HS.timer); HS.timer = setTimeout(hsChanged, 250); };
  const reset = $('#hsReset');
  if (reset) reset.onclick = () => { HS.f = {}; HS.q = ''; hsChanged(); };
}
const hsFiltered = () => !!HS.q.trim() || HS_FILTERS.some((k) => HS.f[k]);

// hsLive is the games in progress the filters let through, newest first. One
// that is in the finished list already has just ended.
function hsLive(done) {
  const f = HS.f, q = HS.q.trim().toLowerCase();
  if (f.result || HS.offset) return [];
  const ended = new Set(done.map((r) => r.id));
  return tvGames().reverse().filter(({ b, g }) => !ended.has(g.id)
    && (!f.bot || b.id === f.bot) && (!f.speed || g.speed === f.speed) && (!f.color || g.color === f.color)
    && (!f.rated || (f.rated === 'rated') === !!g.rated)
    && (!q || [`${g.opponent_title ? g.opponent_title + ' ' : ''}${g.opponent}`, g.opening, g.id].some((t) => String(t || '').toLowerCase().includes(q))));
}

function renderAllHistory() {
  const el = $('#hsbody'); if (!el) return;
  const d = HS.data;
  const err = HS.err ? `<div class="banner err">${esc(HS.err)}</div>` : '';
  if (!d) { el.innerHTML = err || '<div class="empty">Loading…</div>'; return; }
  const live = hsLive(d.games);
  const t = d.totals;
  const botOf = (id) => S.bots.find((b) => b.id === id) || { id, name: id };
  const rows = live.map(({ b, g }) => liveRowHTML(g, b, true)).join('') + d.games.map((r) => doneRowHTML(r, botOf(r.bot), true)).join('');
  const pgnBot = HS.f.bot;
  const last = d.offset + d.games.length;
  patchHTML(el, `${err}
    <div class="card"><div class="toolbar">
      <h3 style="margin:0">${plural(d.total, 'game')}${live.length ? ` + ${live.length} in progress` : ''}</h3>
      ${d.total ? `<span class="hs-counts"><span class="c-win">${anCount(t.win, 'win')}</span><span class="c-draw">${anCount(t.draw, 'draw')}</span><span class="c-loss">${anCount(t.loss, 'loss')}</span>${d.aborted ? `<span class="subtle">${d.aborted.toLocaleString()} aborted</span>` : ''}</span>` : ''}
      <span style="flex:1"></span>
      <a class="btn small" href="${pgnBot ? `/api/bots/${esc(pgnBot)}/games.pgn` : '/api/games.pgn'}" title="Download every logged game of ${pgnBot ? esc(botName(pgnBot)) : 'every bot'} as one PGN, with evals and clocks; the other filters do not apply (games are logged while Settings → Log every game is on)">${ic('download')}Export PGN</a></div>
      ${rows ? histTableHTML(rows, true) : `<div class="empty">${hsFiltered() ? 'No games match these filters.' : 'No games yet'}</div>`}
      ${d.total > HS_PAGE ? `<div class="hs-pager"><button class="small" id="hsNewer" ${d.offset ? '' : 'disabled'}>Newer</button>
        <span class="subtle">${(d.offset + 1).toLocaleString()}–${last.toLocaleString()} of ${d.total.toLocaleString()}</span>
        <button class="small" id="hsOlder" ${last < d.total ? '' : 'disabled'}>Older</button></div>` : ''}</div>`);
  const go = async (offset) => { HS.offset = Math.max(0, offset); await loadAllHistory(); $('.an-body')?.scrollTo(0, 0); };
  if ($('#hsNewer')) {
    $('#hsNewer').onclick = () => go(d.offset - HS_PAGE);
    $('#hsOlder').onclick = () => go(d.offset + HS_PAGE);
  }
  $$('[data-gobot]', el).forEach((a) => a.onclick = (ev) => {
    if (ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.button) return;
    ev.preventDefault(); selectBot(a.dataset.gobot); setView('panel');
  });
}

// ---------- analytics: statistics over every bot's finished games ----------
// The server counts (bot.Analyze, GET /api/analytics); this view filters,
// sorts and draws. Aborted games count towards the total only: percentages
// are over decided games (wins, draws and losses).
const AN_FILTERS = ['bot', 'speed', 'days', 'rated', 'color'];
const AN = {
  f: (() => { try { return JSON.parse(localStorage.getItem('anFilters')) || {}; } catch { return {}; } })(),
  data: null, loading: false, err: '', seq: 0,
  open: localStorage.getItem('anOpen') || 'family', // family | line
  q: { openings: '', opponents: '' },
  sort: { openings: 'n', opponents: 'n', bots: 'n', speeds: 'n' },
  more: {},
  ratingSpeed: '',
};
const WDL_COLORS = { win: 'var(--green)', draw: 'var(--yellow)', loss: 'var(--red)' };
const nOf = (w) => w.win + w.draw + w.loss;
const scoreOf = (w) => (nOf(w) ? (w.win + w.draw / 2) / nOf(w) : null);
const pct = (v, d = 0) => (v == null ? '—' : `${(v * 100).toFixed(d)}%`);
const share = (k, w) => (nOf(w) ? w[k] / nOf(w) : null);
const plural = (n, w) => `${n.toLocaleString()} ${w}${n === 1 ? '' : 's'}`;
// anCount is "1 win", "3 losses" and the like.
const anCount = (n, k) => `${n.toLocaleString()} ${n === 1 ? k : k === 'loss' ? 'losses' : k + 's'}`;
// niceStep rounds up to 1, 2 or 5 times a power of ten (axis maxima and steps).
function niceStep(v) {
  if (v <= 1) return 1;
  const p = 10 ** Math.floor(Math.log10(v));
  return [1, 2, 5, 10].map((m) => m * p).find((x) => x >= v);
}

function renderAnBar() {
  const el = $('#anbar'); if (!el) return;
  const d = AN.data;
  patchHTML(el, `
    <div class="brand"><img class="logo" src="/static/favicon.svg" alt=""><b>Shinkansen</b><span>Analytics</span></div>
    <div class="subtle">${d ? `${plural(d.games, 'game')}${d.first ? ` · ${esc(new Date(d.first).toLocaleDateString())} – ${esc(new Date(d.last).toLocaleDateString())}` : ''}` : ''}</div>
    <div class="spacer"></div>
    <div class="conn ${S.connected ? 'ok' : 'bad'}">${S.connected ? 'live' : 'reconnecting…'}</div>
    <div class="bar-tools">
    <button id="anRefresh" title="Count again, with the games finished since">${AN.loading ? spinner() : ic('refresh')}<span class="lbl">Refresh</span></button>
    <a class="tv-link" href="/" id="anPanelBtn" title="Back to the control panel (Esc)">${ic('dashboard')}<span class="lbl">Control panel</span></a>
    </div>`);
  $('#anRefresh').onclick = () => loadAnalytics();
  bindViewLink($('#anPanelBtn'), 'panel');
}

async function loadAnalytics() {
  const seq = ++AN.seq;
  AN.loading = true; renderAnBar();
  const q = new URLSearchParams();
  for (const k of AN_FILTERS) if (AN.f[k]) q.set(k, AN.f[k]);
  try {
    const d = await api('GET', `/api/analytics${q.toString() ? '?' + q : ''}`);
    if (seq !== AN.seq) return;
    AN.data = d; AN.err = '';
  } catch (e) {
    if (seq !== AN.seq) return;
    AN.err = e.message;
  }
  AN.loading = false;
  if (S.view === 'analytics') { renderAnBar(); renderAnalytics(); }
}

function renderAnalytics() {
  const el = $('#anbody'); if (!el) return;
  if (!AN.data && !AN.err) { el.innerHTML = '<div class="empty">Loading…</div>'; if (!AN.loading) loadAnalytics(); return; }
  const tip = $('#lagTip'); if (tip) tip.style.display = 'none';
  const d = AN.data;
  AN.drawnW = anChartW();
  el.innerHTML = `${anFiltersHTML(d)}
    ${AN.err ? `<div class="banner err">${esc(AN.err)}</div>` : ''}
    ${!d ? '' : !d.games ? '<div class="card"><div class="empty">No finished games match these filters.</div></div>' : `
    ${anKPIsHTML(d)}
    ${anFactsHTML(d)}
    <div class="grid cols2">
      <div class="card"><h3>Results</h3>${anResultsHTML(d)}</div>
      <div class="card"><h3>Streaks</h3>${anStreaksHTML(d.streaks)}</div>
    </div>
    ${d.records.length ? `<div class="card"><h3>Records</h3>${anRecordsHTML(d)}</div>` : ''}
    <div class="card"><h3>Openings ${anOpenToggle()}</h3>${anSearch('openings', 'Filter openings')}${anOpenings(d)}</div>
    <div class="card"><h3>Games per ${anActivityUnit(d.days)}</h3>${anActivityHTML(d.days)}</div>
    ${d.ratings.length ? `<div class="card"><h3>Rating</h3>${anRatingHTML(d)}</div>` : ''}
    <div class="card"><h3>When games are played <span class="subtle h3-sub">by the hour they ended, in your time zone</span></h3>${anPunchHTML(d)}</div>
    ${d.bots.length > 1 ? `<div class="card"><h3>By bot</h3>${anTable('bots', d.bots, { name: (g) => `<span class="key" style="background:${botColor(g.key)}"></span>${esc(botName(g.key))}`, label: 'Bot' })}</div>` : ''}
    <div class="grid cols2">
      <div class="card"><h3>By time control</h3>${anTable('speeds', d.speeds, { label: 'Speed', compact: true })}</div>
      <div class="card"><h3>By opponent rating</h3>${anTable('bands', d.bands, { label: 'Opponent rating', compact: true, fixed: true })}</div>
    </div>
    ${d.matchups.length || d.after.length ? `<div class="grid cols2">
      ${d.matchups.length ? `<div class="card"><h3>By rating gap</h3>${anTable('matchups', d.matchups, { label: 'Against', compact: true, fixed: true })}${anExpectedNote(d.expected)}</div>` : ''}
      ${d.after.length ? `<div class="card"><h3>Momentum</h3>${anTable('after', d.after, { label: 'Game played', compact: true, fixed: true })}<div class="subtle an-note">How each bot did in the game right after a win, a draw or a loss of its own.</div></div>` : ''}
    </div>` : ''}
    <div class="card"><h3>Opponents <span class="subtle h3-sub">${plural(d.opponent_count, 'opponent')}${d.opponent_count > d.opponents.length ? `, the ${d.opponents.length} most played shown` : ''}</span></h3>${anSearch('opponents', 'Filter opponents')}${anOpponents(d)}</div>
    <div class="grid cols2">
      <div class="card"><h3>How games ended</h3>${anTable('endings', d.endings, { label: 'Ending', compact: true, name: (g) => esc(anEnding(g.key)) })}</div>
      <div class="card"><h3>Game length</h3>${anTable('lengths', d.lengths, { label: 'Length', compact: true, fixed: true })}${anLengthNote(d.move_stats)}</div>
    </div>
    <div class="grid cols2">
      <div class="card"><h3>By opponent title</h3>${anTable('titles', d.titles, { label: 'Opponent', compact: true, name: (g) => esc(AN_TITLES[g.key] || g.key) })}</div>
      ${d.eco.length ? `<div class="card"><h3>By ECO volume</h3>${anTable('eco', d.eco, { label: 'Volume', compact: true, fixed: true, name: (g) => `<b>${esc(g.key)}</b> ${esc(AN_ECO[g.key]?.[0] || '')}<div class="subtle an-sub">${esc(AN_ECO[g.key]?.[1] || '')}</div>` })}</div>` : ''}
    </div>
    ${d.controls.length ? `<div class="card"><h3>By exact time control</h3>${anTable('controls', d.controls, { label: 'Time control', compact: true })}</div>` : ''}
    ${d.variants.length > 1 ? `<div class="card"><h3>By variant</h3>${anTable('variants', d.variants, { label: 'Variant', compact: true })}</div>` : ''}`}`;
  bindAnalytics(el, d);
}

function anFiltersHTML(d) {
  const opt = (v, label, cur) => `<option value="${esc(v)}" ${String(cur || '') === v ? 'selected' : ''}>${esc(label)}</option>`;
  const speeds = new Set([...(d?.speed_list || []), ...(AN.f.speed ? [AN.f.speed] : [])]);
  return `<div class="an-filters" role="group" aria-label="Filters">
    <label>Bot<select data-f="bot">${opt('', 'All bots', AN.f.bot)}${S.bots.map((b) => opt(b.id, b.name, AN.f.bot)).join('')}</select></label>
    <label>Time control<select data-f="speed">${opt('', 'All', AN.f.speed)}${[...speeds].sort().map((s) => opt(s, s, AN.f.speed)).join('')}</select></label>
    <label>Period<select data-f="days">${[['', 'All time'], ['1', 'Last 24 hours'], ['7', 'Last 7 days'], ['30', 'Last 30 days'], ['90', 'Last 90 days'], ['365', 'Last year']].map(([v, l]) => opt(v, l, AN.f.days)).join('')}</select></label>
    <label>Rated<select data-f="rated">${opt('', 'Rated and casual', AN.f.rated)}${opt('rated', 'Rated only', AN.f.rated)}${opt('casual', 'Casual only', AN.f.rated)}</select></label>
    <label>Color<select data-f="color">${opt('', 'Both', AN.f.color)}${opt('white', 'As white', AN.f.color)}${opt('black', 'As black', AN.f.color)}</select></label>
    ${AN_FILTERS.some((k) => AN.f[k]) ? `<button class="small link" id="anReset">${ic('x')}Clear filters</button>` : ''}
  </div>`;
}

function anKPIsHTML(d) {
  const t = d.totals; const n = nOf(t);
  const stat = (v, l, tip = '') => `<div class="stat" ${tip ? `title="${esc(tip)}"` : ''}><div class="v">${v}</div><div class="l">${l}</div></div>`;
  return `<div class="stats an-kpis">
    ${stat(d.games.toLocaleString(), `games${d.aborted ? ` · ${d.aborted} aborted` : ''}`, 'Every finished game, aborted ones included')}
    ${stat(pct(scoreOf(t), 1), 'score', 'Points won out of points played: a win is 1, a draw ½')}
    ${stat(`<span class="c-win">${pct(share('win', t))}</span>`, `wins · ${t.win.toLocaleString()}`)}
    ${stat(`<span class="c-draw">${pct(share('draw', t))}</span>`, `draws · ${t.draw.toLocaleString()}`)}
    ${stat(`<span class="c-loss">${pct(share('loss', t))}</span>`, `losses · ${t.loss.toLocaleString()}`)}
    ${stat(t.perf || '—', 'performance', 'Rating these results are worth: average opponent + 400 × (wins − losses) / games')}
    ${stat(t.avg_opp || '—', 'avg. opponent')}
    ${stat(t.rated ? ratingDiffHTML(t.rating_diff) : '—', `rating change${t.rated ? ` · ${t.rated} games` : ''}`, 'Net rating change over the rated games whose change lichess has settled; summed over every bot and time control counted')}
    ${stat(d.avg_moves || '—', 'avg. moves', `Moves per decided game (${n.toLocaleString()} games)`)}
  </div>`;
}

// wdlBar is a stacked win/draw/loss bar, a 2px gap between segments.
function wdlBar(w, cls = '') {
  const n = nOf(w);
  if (!n) return `<div class="wdl ${cls} empty"></div>`;
  const seg = (k) => (w[k] ? `<i class="s-${k}" style="flex:${w[k]}" title="${anCount(w[k], k)} (${pct(w[k] / n, 1)})"></i>` : '');
  return `<div class="wdl ${cls}" role="img" aria-label="${w.win} wins, ${w.draw} draws, ${w.loss} losses">${seg('win')}${seg('draw')}${seg('loss')}</div>`;
}

function anResultsHTML(d) {
  const row = (label, w) => `<tr><th scope="row">${label}</th><td class="num">${nOf(w).toLocaleString()}</td><td class="wdl-cell">${wdlBar(w, 'big')}</td>
    <td class="num c-win">${pct(share('win', w))}</td><td class="num c-draw">${pct(share('draw', w))}</td><td class="num c-loss">${pct(share('loss', w))}</td><td class="num"><b>${pct(scoreOf(w), 1)}</b></td><td class="num">${w.perf || '—'}</td></tr>`;
  return `<div class="legend an-legend"><span><i style="background:${WDL_COLORS.win}"></i>Win</span><span><i style="background:${WDL_COLORS.draw}"></i>Draw</span><span><i style="background:${WDL_COLORS.loss}"></i>Loss</span></div>
    <div class="an-scroll"><table class="an-table"><tr><th></th><th class="num">Games</th><th></th><th class="num">Win</th><th class="num">Draw</th><th class="num">Loss</th><th class="num">Score</th><th class="num" title="Performance rating">Perf.</th></tr>
    ${row('All', d.totals)}${AN.f.color !== 'black' ? row('As white', d.white) : ''}${AN.f.color !== 'white' ? row('As black', d.black) : ''}</table></div>`;
}

function anStreaksHTML(s) {
  const cur = s.current_result ? `<span class="c-${esc(s.current_result)}">${anCount(s.current, s.current_result)}</span>` : '—';
  return `<div class="stats">
    <div class="stat"><div class="v">${cur}</div><div class="l">current run</div></div>
    <div class="stat"><div class="v c-win">${s.longest_win}</div><div class="l">longest winning streak</div></div>
    <div class="stat"><div class="v">${s.longest_unbeaten}</div><div class="l">longest unbeaten run</div></div>
    <div class="stat"><div class="v c-loss">${s.longest_loss}</div><div class="l">longest losing streak</div></div>
  </div><div class="subtle an-note">In the order games ended, across the bots counted.</div>`;
}

// ---- highlights: what the counts add up to, with a yardstick where chess has one ----
const AN_DAYS = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday'];
const anHour = (h) => `${String(h).padStart(2, '0')}:00`;
const anWDL = (w) => `${w.win}–${w.draw}–${w.loss}`;
const anSigned = (v, d = 1) => `${v > 0 ? '+' : v < 0 ? '−' : '±'}${Math.abs(v).toFixed(d)}`;

// anPunch is the server's hour-of-the-week counts (from Monday 00:00 UTC)
// moved to this browser's time zone, to the nearest hour.
function anPunch(d) {
  const off = Math.round(-new Date().getTimezoneOffset() / 60);
  const cells = Array.from({ length: 168 }, () => ({ win: 0, draw: 0, loss: 0 }));
  (d.punch || []).forEach((c, i) => {
    const x = cells[(((i + off) % 168) + 168) % 168];
    x.win += c[0]; x.draw += c[1]; x.loss += c[2];
  });
  return cells;
}
const anSum = (list) => list.reduce((a, w) => ({ win: a.win + w.win, draw: a.draw + w.draw, loss: a.loss + w.loss }), { win: 0, draw: 0, loss: 0 });

function anFactsHTML(d) {
  const t = d.totals, n = nOf(t);
  if (!n) return '';
  const out = [];
  const add = (v, l, txt, cls = '') => out.push(`<div class="fact"><div class="v ${cls}">${v}</div><div class="l">${l}</div><div class="d">${txt}</div></div>`);
  // Small samples say little: a group needs this many games to be named best or worst.
  const minN = Math.max(3, Math.round(Math.sqrt(n) / 2));
  const best = (rows, min) => {
    const ok = rows.filter((g) => nOf(g.wdl) >= min).sort((a, b) => scoreOf(b.wdl) - scoreOf(a.wdl) || nOf(b.wdl) - nOf(a.wdl));
    return ok.length > 1 ? [ok[0], ok[ok.length - 1]] : null;
  };

  if (nOf(d.white) && nOf(d.black)) {
    const edge = (scoreOf(d.white) - scoreOf(d.black)) * 100;
    add(anSigned(edge), 'white\'s edge, in points of score', `Scores ${pct(scoreOf(d.white), 1)} with white and ${pct(scoreOf(d.black), 1)} with black. In master play white scores about 54–55%.`);
  }
  const e = d.expected;
  if (e.n) {
    const delta = e.actual - e.points;
    add(anSigned(delta), 'points against Elo expectation', `Scored ${e.actual.toLocaleString()} of ${e.n.toLocaleString()} where the ratings predicted ${e.points.toLocaleString()}. A 100-point rating edge is worth about 64%, 200 points about 76%.`, delta > 0 ? 'c-win' : delta < 0 ? 'c-loss' : '');
  }
  {
    const by = (k, res) => d.endings.find((g) => g.key === k)?.wdl[res] || 0;
    const parts = [];
    if (t.win) parts.push(`Of the wins, ${pct(by('mate', 'win') / t.win)} end in checkmate, ${pct(by('resign', 'win') / t.win)} by resignation and ${pct((by('outoftime', 'win') + by('timeout', 'win')) / t.win)} on the clock or by the opponent leaving.`);
    if (t.loss) parts.push(`${pct(by('outoftime', 'loss') / t.loss)} of the losses are on time.`);
    add(pct((t.win + t.loss) / n), 'decisive games', parts.join(' ') || 'Every game so far was drawn.');
  }
  const fam = best(d.families, minN);
  if (fam) add(pct(scoreOf(fam[0].wdl)), `best opening · ${esc(fam[0].key)}`, `${anWDL(fam[0].wdl)} over ${nOf(fam[0].wdl)} games. The weakest is the ${esc(fam[1].key)}: ${pct(scoreOf(fam[1].wdl))} over ${nOf(fam[1].wdl)} (openings with ${minN}+ games).`, 'c-win');
  if (d.opponents.length) {
    const top = d.opponents[0];
    const whole = d.opponent_count <= d.opponents.length;
    const once = d.opponents.filter((g) => nOf(g.wdl) === 1).length;
    add(nOf(top.wdl).toLocaleString(), `games against ${esc(top.name || top.key)}`, `The most played of ${plural(d.opponent_count, 'opponent')}: ${pct(nOf(top.wdl) / n)} of all games, ${anWDL(top.wdl)}.${whole && once ? ` ${once.toLocaleString()} ${once === 1 ? 'was' : 'were'} met only once.` : ''}`);
    const opp = best(d.opponents, Math.max(3, Math.round(minN / 2)));
    if (opp) add(pct(scoreOf(opp[1].wdl)), `toughest opponent · ${esc(opp[1].name || opp[1].key)}`, `${anWDL(opp[1].wdl)} over ${nOf(opp[1].wdl)} games${opp[1].wdl.avg_opp ? `, rated ${opp[1].wdl.avg_opp} on average` : ''}. The kindest is ${esc(opp[0].name || opp[0].key)}: ${pct(scoreOf(opp[0].wdl))} over ${nOf(opp[0].wdl)}.`, 'c-loss');
  }
  if (d.days.length) {
    const DAY = 86400000, ms = (x) => Date.parse(x.date + 'T00:00:00Z');
    const busy = d.days.reduce((a, b) => (nOf(b.wdl) > nOf(a.wdl) ? b : a));
    let run = 1, longest = 1;
    for (let i = 1; i < d.days.length; i++) { run = ms(d.days[i]) - ms(d.days[i - 1]) === DAY ? run + 1 : 1; longest = Math.max(longest, run); }
    const span = Math.round((ms(d.days[d.days.length - 1]) - ms(d.days[0])) / DAY) + 1;
    add(nOf(busy.wdl).toLocaleString(), 'games on the busiest day', `${esc(new Date(ms(busy)).toLocaleDateString(undefined, { weekday: 'long', month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC' }))}, ${anWDL(busy.wdl)}. Played on ${d.days.length.toLocaleString()} of ${plural(span, 'day')}, ${(n / d.days.length).toFixed(1)} games per active day; the longest run of days in a row is ${longest}.`);
  }
  {
    const cells = anPunch(d);
    const hours = Array.from({ length: 24 }, (_, h) => ({ key: h, wdl: anSum(cells.filter((_, i) => i % 24 === h)) }));
    const wdays = AN_DAYS.map((name, i) => ({ name, wdl: anSum(cells.slice(i * 24, i * 24 + 24)) }));
    const hr = best(hours, minN);
    const busyDay = wdays.reduce((a, b) => (nOf(b.wdl) > nOf(a.wdl) ? b : a));
    if (hr && scoreOf(hr[0].wdl) !== scoreOf(hr[1].wdl)) add(anHour(hr[0].key), 'best hour of the day', `${pct(scoreOf(hr[0].wdl))} over ${nOf(hr[0].wdl)} games ending between ${anHour(hr[0].key)} and ${anHour((hr[0].key + 1) % 24)}. The worst is ${anHour(hr[1].key)}, at ${pct(scoreOf(hr[1].wdl))} over ${nOf(hr[1].wdl)}. ${busyDay.name} is the busiest day of the week (${pct(nOf(busyDay.wdl) / n)} of games).`);
  }
  const m = d.move_stats;
  if (m.total) {
    const avg = [t.win && `wins take ${m.win}`, t.draw && `draws ${m.draw}`, t.loss && `losses ${m.loss}`].filter(Boolean).join(', ');
    add(m.total.toLocaleString(), 'moves played', `The median game lasts ${m.median} moves; on average ${avg}. Master games average about 40.`);
  }
  const aL = d.after.find((g) => g.key === '3'), aW = d.after.find((g) => g.key === '1');
  if (aL && nOf(aL.wdl) >= 3) add(pct(scoreOf(aL.wdl)), 'score right after a loss', `Over ${nOf(aL.wdl)} games, ${anWDL(aL.wdl)}.${aW ? ` Right after a win it scores ${pct(scoreOf(aW.wdl))} (${nOf(aW.wdl)} games).` : ''}`);
  return out.length ? `<div class="card"><h3>Highlights</h3><div class="an-facts">${out.join('')}</div></div>` : '';
}

// ---- records: the notable games ----
const AN_RECORDS = {
  peak: ['Peak rating', (r) => `<b>${r.value}</b>`],
  best_win: ['Best win', (r) => `<b>${r.value}</b> <span class="subtle">rated</span>`],
  best_draw: ['Highest-rated draw', (r) => `<b>${r.value}</b> <span class="subtle">rated</span>`],
  worst_loss: ['Lowest-rated loss', (r) => `<b>${r.value}</b> <span class="subtle">rated</span>`],
  biggest_gain: ['Biggest rating gain', (r) => ratingDiffHTML(r.value)],
  biggest_drop: ['Biggest rating drop', (r) => ratingDiffHTML(r.value)],
  longest: ['Longest game', (r) => `<b>${r.value}</b> <span class="subtle">moves</span>`],
  fastest_win: ['Quickest win', (r) => `<b>${r.value}</b> <span class="subtle">${r.value === 1 ? 'move' : 'moves'}</span>`],
  fastest_loss: ['Quickest loss', (r) => `<b>${r.value}</b> <span class="subtle">${r.value === 1 ? 'move' : 'moves'}</span>`],
};

function anRecordsHTML(d) {
  const multi = d.bots.length > 1;
  const rows = d.records.filter((r) => AN_RECORDS[r.kind]).map((r) => {
    const b = S.bots.find((x) => x.id === r.bot);
    const [label, val] = AN_RECORDS[r.kind];
    return `<tr><th scope="row">${label}</th><td class="num">${val(r)}</td>
      <td class="an-name">${fullNameHTML(b, r.opponent)}${r.opponent_rating ? ` <span class="subtle">${r.opponent_rating}</span>` : ''}</td>
      <td><span class="c-${esc(r.result)}">${esc(r.result)}</span> <span class="subtle">as ${esc(r.color)} · ${esc(r.speed)} · ${plural(r.moves, 'move')}</span></td>
      ${multi ? `<td class="hist-bot"><span class="key" style="background:${botColor(r.bot)}"></span>${esc(botName(r.bot))}</td>` : ''}
      <td class="subtle" title="${esc(new Date(r.ended_at).toLocaleString())}">${esc(new Date(r.ended_at).toLocaleDateString())}</td>
      <td><a class="small" href="${esc(siteOf(b))}/${esc(r.id)}/${esc(r.color)}" target="_blank" rel="noopener">game ↗</a></td></tr>`;
  }).join('');
  return `<div class="an-scroll"><table class="an-table"><tr><th>Record</th><th></th><th>Opponent</th><th>Game</th>${multi ? '<th>Bot</th>' : ''}<th>Date</th><th></th></tr>${rows}</table></div>
    <div class="subtle an-note">For scale: the longest World Championship game ran 136 moves (Carlsen–Nepomniachtchi, 2021, game 6) and the longest tournament game on record 269 (Nikolić–Arsović, 1989). The quickest possible checkmate, Fool's Mate, takes 2.</div>`;
}

// ---- when games are played: a weekday × hour grid, darker with more games ----
function anPunchHTML(d) {
  const cells = anPunch(d);
  const max = Math.max(1, ...cells.map(nOf));
  const head = `<span></span>${Array.from({ length: 24 }, (_, h) => `<span class="h">${h % 3 ? '' : h}</span>`).join('')}`;
  const rows = AN_DAYS.map((day, i) => `<span class="dl">${day.slice(0, 3)}</span>` + cells.slice(i * 24, i * 24 + 24).map((c, h) => {
    const k = nOf(c);
    const tip = `${day} ${anHour(h)}–${anHour((h + 1) % 24)}: ${k ? `${plural(k, 'game')}, ${anWDL(c)}, ${pct(scoreOf(c))} score` : 'no games'}`;
    return `<i style="--a:${k ? (0.18 + 0.82 * k / max).toFixed(2) : 0}" title="${esc(tip)}"></i>`;
  }).join('')).join('');
  const total = (list, label) => {
    const w = anSum(list);
    return `<span title="${esc(nOf(w) ? `${anWDL(w)}, ${pct(scoreOf(w))} score` : 'no games')}">${label} <b>${nOf(w).toLocaleString()}</b></span>`;
  };
  const part = (from, to) => cells.filter((_, i) => i % 24 >= from && i % 24 < to);
  return `<div class="an-punch" role="img" aria-label="Games by weekday and hour">${head}${rows}</div>
    <div class="an-punch-sum subtle">${total(part(0, 6), 'Night 0–6')}${total(part(6, 12), 'Morning 6–12')}${total(part(12, 18), 'Afternoon 12–18')}${total(part(18, 24), 'Evening 18–24')}${total(cells.slice(0, 120), 'Weekdays')}${total(cells.slice(120), 'Weekend')}</div>`;
}

function anExpectedNote(e) {
  if (!e.n) return '';
  return `<div class="subtle an-note">Over the ${plural(e.n, 'game')} with both ratings known: scored <b>${e.actual.toLocaleString()}</b>, Elo expected ${e.points.toLocaleString()} (${pct(e.actual / e.n, 1)} against ${pct(e.points / e.n, 1)}).</div>`;
}

function anLengthNote(m) {
  if (!m.total) return '';
  return `<div class="subtle an-note">${m.total.toLocaleString()} moves in all · median ${m.median} · mean of a win ${m.win || '—'}, a draw ${m.draw || '—'}, a loss ${m.loss || '—'}.</div>`;
}

const AN_TITLES = { BOT: 'Bots', none: 'Untitled players', GM: 'Grandmasters (GM)', IM: 'International masters (IM)', FM: 'FIDE masters (FM)', CM: 'Candidate masters (CM)', NM: 'National masters (NM)', LM: 'Lichess masters (LM)', WGM: 'Woman grandmasters (WGM)', WIM: 'Woman international masters (WIM)', WFM: 'Woman FIDE masters (WFM)', WCM: 'Woman candidate masters (WCM)', WNM: 'Woman national masters (WNM)' };
// The five volumes of the Encyclopaedia of Chess Openings.
const AN_ECO = {
  A: ['Flank openings', 'English, Réti, Bird, Dutch, Benoni: anything but 1.e4 or 1.d4 d5 / Nf6 main lines'],
  B: ['Semi-open games', '1.e4 met by anything but 1…e5 or the French: Sicilian, Caro-Kann, Pirc, Alekhine'],
  C: ['Open games and the French', '1.e4 e5 (Ruy Lopez, Italian, Petrov) and 1.e4 e6'],
  D: ['Closed and semi-closed games', '1.d4 d5 (Queen\'s Gambit, Slav) and the Grünfeld'],
  E: ['Indian defenses', '1.d4 Nf6 2.c4 e6 or g6: Nimzo-, Queen\'s and King\'s Indian, Catalan'],
};

// ---- activity: games per day (or week, over long spans), stacked by result ----
function anActivityBuckets(days) {
  if (!days.length) return { unit: 'day', list: [] };
  const DAY = 86400000;
  const t0 = Date.parse(days[0].date + 'T00:00:00Z');
  const t1 = Date.parse(days[days.length - 1].date + 'T00:00:00Z');
  const span = Math.round((t1 - t0) / DAY) + 1;
  const unit = span > 120 ? 'week' : 'day';
  const step = unit === 'week' ? 7 * DAY : DAY;
  // Weeks start on Monday.
  const start = unit === 'week' ? t0 - (((new Date(t0).getUTCDay() + 6) % 7) * DAY) : t0;
  const list = [];
  for (let t = start; t <= t1; t += step) list.push({ t, win: 0, draw: 0, loss: 0 });
  for (const d of days) {
    const i = Math.floor((Date.parse(d.date + 'T00:00:00Z') - start) / step);
    for (const k of ['win', 'draw', 'loss']) list[i][k] += d.wdl[k];
  }
  return { unit, list };
}
const anActivityUnit = (days) => anActivityBuckets(days).unit;

// Charts are drawn at the width they are shown at (up to 960), so their
// labels stay readable on a phone.
function anChartW() {
  const el = $('#anbody');
  return el ? Math.max(280, Math.min(960, el.clientWidth - 56)) : 960;
}
window.addEventListener('resize', () => {
  if (S.view === 'analytics' && AN.data && AN.drawnW && AN.drawnW !== anChartW()) renderAnalytics();
});

function anActivityHTML(days) {
  const { unit, list } = anActivityBuckets(days);
  if (!list.length) return '<div class="empty">No games</div>';
  const W = anChartW(), H = 180, pad = { l: 36, r: 8, t: 8, b: 22 };
  const max = niceStep(Math.max(...list.map(nOf), 1));
  const bw = (W - pad.l - pad.r) / list.length;
  const y = (v) => pad.t + (H - pad.t - pad.b) * (1 - v / max);
  const gap = bw > 6 ? 2 : bw > 3 ? 1 : 0;
  let bars = '';
  list.forEach((b, i) => {
    const x = pad.l + i * bw + gap / 2, w = Math.max(bw - gap, 1);
    let acc = 0;
    for (const k of ['loss', 'draw', 'win']) {
      if (!b[k]) continue;
      const top = y(acc + b[k]), bot = y(acc);
      bars += `<rect x="${x.toFixed(1)}" y="${top.toFixed(1)}" width="${w.toFixed(1)}" height="${Math.max(bot - top - (acc ? 1 : 0), 0.5).toFixed(1)}" fill="${WDL_COLORS[k]}" rx="${w > 6 ? 2 : 0}"/>`;
      acc += b[k];
    }
  });
  const grid = (max >= 2 ? [0, max / 2, max] : [0, max]).map((v) => `<line class="grid" x1="${pad.l}" x2="${W - pad.r}" y1="${y(v)}" y2="${y(v)}"/><text class="axis" x="${pad.l - 6}" y="${y(v) + 4}" text-anchor="end">${Math.round(v)}</text>`).join('');
  const fmt = (t) => new Date(t).toLocaleDateString(undefined, { month: 'short', day: 'numeric', timeZone: 'UTC' });
  const ticks = Math.min(W < 500 ? 4 : 6, list.length);
  const labels = Array.from({ length: ticks }, (_, k) => Math.round(k * (list.length - 1) / Math.max(ticks - 1, 1)))
    .map((i) => `<text class="axis" x="${pad.l + (i + 0.5) * bw}" y="${H - 6}" text-anchor="${i === 0 ? 'start' : i === list.length - 1 ? 'end' : 'middle'}">${esc(fmt(list[i].t))}</text>`).join('');
  return `<div class="legend an-legend"><span><i style="background:${WDL_COLORS.win}"></i>Win</span><span><i style="background:${WDL_COLORS.draw}"></i>Draw</span><span><i style="background:${WDL_COLORS.loss}"></i>Loss</span></div>
    <svg class="lag-chart an-chart" id="anAct" viewBox="0 0 ${W} ${H}" data-unit="${unit}">${grid}${bars}<rect class="an-hl" x="0" y="${pad.t}" width="${bw}" height="${H - pad.t - pad.b}" style="display:none"/>${labels}</svg>`;
}

function bindActivityHover(svg, days) {
  if (!svg) return;
  const { unit, list } = anActivityBuckets(days);
  const W = svg.viewBox.baseVal.width, l = 36, r = 8, bw = (W - l - r) / list.length;
  const tip = lagTip(), hl = $('.an-hl', svg);
  bindChartTip(svg, (e) => {
    const rc = svg.getBoundingClientRect();
    const px = (e.clientX - rc.left) * (W / rc.width);
    const i = Math.min(list.length - 1, Math.max(0, Math.floor((px - l) / bw)));
    const b = list[i];
    hl.setAttribute('x', l + i * bw); hl.setAttribute('width', bw); hl.style.display = '';
    const fmt = (t) => new Date(t).toLocaleDateString(undefined, { weekday: unit === 'day' ? 'short' : undefined, month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC' });
    tip.innerHTML = `<div class="tip-v">${plural(nOf(b), 'game')}${nOf(b) ? ` · ${pct(scoreOf(b))} score` : ''}</div>
      ${['win', 'draw', 'loss'].map((k) => `<div class="tip-row"><i class="key" style="background:${WDL_COLORS[k]}"></i>${anCount(b[k], k)}</div>`).join('')}
      <div class="tip-t">${unit === 'week' ? 'Week of ' : ''}${esc(fmt(b.t))}</div>`;
    tip.style.display = 'block';
    placeTip(tip, e, e.pointerType === 'touch');
  }, () => { tip.style.display = 'none'; hl.style.display = 'none'; });
}

// ---- rating: one line per bot, for one time control at a time ----
function anRatingSpeeds(d) {
  const n = {};
  for (const p of d.ratings) n[p.speed] = (n[p.speed] || 0) + 1;
  return Object.keys(n).sort((a, b) => n[b] - n[a]);
}

function anRatingHTML(d) {
  const speeds = anRatingSpeeds(d);
  if (!speeds.includes(AN.ratingSpeed)) AN.ratingSpeed = speeds[0];
  const pts = d.ratings.filter((p) => p.speed === AN.ratingSpeed);
  const bots = [...new Set(pts.map((p) => p.bot))].sort((a, b) => S.bots.findIndex((x) => x.id === a) - S.bots.findIndex((x) => x.id === b));
  const W = anChartW(), H = 220, pad = { l: 44, r: 12, t: 10, b: 22 };
  const ts = pts.map((p) => Date.parse(p.t)), rs = pts.map((p) => p.rating);
  const t0 = Math.min(...ts), t1 = Math.max(...ts, t0 + 1);
  const lo = Math.floor((Math.min(...rs) - 10) / 50) * 50, hi = Math.ceil((Math.max(...rs) + 10) / 50) * 50;
  const x = (t) => pad.l + (W - pad.l - pad.r) * (t - t0) / (t1 - t0);
  const y = (v) => pad.t + (H - pad.t - pad.b) * (1 - (v - lo) / (hi - lo));
  const step = niceStep((hi - lo) / 4);
  let grid = '';
  for (let v = Math.ceil(lo / step) * step; v <= hi; v += step) grid += `<line class="grid" x1="${pad.l}" x2="${W - pad.r}" y1="${y(v)}" y2="${y(v)}"/><text class="axis" x="${pad.l - 6}" y="${y(v) + 4}" text-anchor="end">${v}</text>`;
  const lines = bots.map((id) => {
    const ps = pts.filter((p) => p.bot === id);
    const path = ps.map((p, i) => `${i ? 'L' : 'M'}${x(Date.parse(p.t)).toFixed(1)},${y(p.rating).toFixed(1)}`).join('');
    const last = ps[ps.length - 1];
    return `<path class="lag-line" d="${path}" fill="none" stroke="${botColor(id)}"/>${ps.length === 1 ? '' : ''}<circle cx="${x(Date.parse(last.t))}" cy="${y(last.rating)}" r="4" fill="${botColor(id)}" stroke="var(--panel)" stroke-width="2"/>`;
  }).join('');
  const fmt = (t) => new Date(t).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
  const xl = [t0, (t0 + t1) / 2, t1].map((t, i) => `<text class="axis" x="${x(t)}" y="${H - 6}" text-anchor="${['start', 'middle', 'end'][i]}">${esc(fmt(t))}</text>`).join('');
  const now = bots.map((id) => {
    const ps = pts.filter((p) => p.bot === id);
    const first = ps[0].rating, last = ps[ps.length - 1].rating;
    return `<span><i style="background:${botColor(id)}"></i>${esc(botName(id))} <b class="an-now">${last}</b> ${ratingDiffHTML(last - first)}</span>`;
  }).join('');
  return `<div class="an-rating-head">${speeds.length > 1 ? `<div class="seg" role="group" aria-label="Time control">${speeds.map((s) => `<button class="small ${s === AN.ratingSpeed ? 'on' : ''}" data-rspeed="${esc(s)}" aria-pressed="${s === AN.ratingSpeed}">${esc(s)}</button>`).join('')}</div>` : `<span class="subtle">${esc(AN.ratingSpeed)}</span>`}
    <div class="legend an-legend">${now}</div></div>
    <svg class="lag-chart an-chart" id="anRating" viewBox="0 0 ${W} ${H}">${grid}${lines}<line class="spark-x" y1="${pad.t}" y2="${H - pad.b}" style="display:none"/>${xl}</svg>`;
}

function bindRatingHover(svg, d) {
  if (!svg) return;
  const pts = d.ratings.filter((p) => p.speed === AN.ratingSpeed).map((p) => ({ ...p, ms: Date.parse(p.t) }));
  if (!pts.length) return;
  const W = svg.viewBox.baseVal.width, l = 44, r = 12;
  const t0 = Math.min(...pts.map((p) => p.ms)), t1 = Math.max(...pts.map((p) => p.ms), t0 + 1);
  const tip = lagTip(), hair = $('.spark-x', svg);
  const bots = [...new Set(pts.map((p) => p.bot))];
  bindChartTip(svg, (e) => {
    const rc = svg.getBoundingClientRect();
    const px = (e.clientX - rc.left) * (W / rc.width);
    const t = t0 + (px - l) / (W - l - r) * (t1 - t0);
    // Each bot's rating as of that moment: its last game before it.
    const rows = bots.map((id) => { let p = null; for (const q of pts) if (q.bot === id && q.ms <= t) p = q; return p; }).filter(Boolean);
    if (!rows.length) { tip.style.display = 'none'; hair.style.display = 'none'; return; }
    const hx = Math.min(Math.max(px, l), W - r);
    hair.setAttribute('x1', hx); hair.setAttribute('x2', hx); hair.style.display = '';
    tip.innerHTML = rows.sort((a, b) => b.rating - a.rating).map((p) => `<div class="tip-row"><i class="key" style="background:${botColor(p.bot)}"></i>${esc(botName(p.bot))} <b>${p.rating}</b></div>`).join('')
      + `<div class="tip-t">${esc(new Date(Math.min(t, t1)).toLocaleString())}</div>`;
    tip.style.display = 'block';
    placeTip(tip, e, e.pointerType === 'touch');
  }, () => { tip.style.display = 'none'; hair.style.display = 'none'; });
}

// ---- breakdown tables ----
const AN_SORTS = {
  name: (g) => (g.name || g.key).toLowerCase(),
  n: (g) => nOf(g.wdl),
  win: (g) => share('win', g.wdl) ?? -1,
  draw: (g) => share('draw', g.wdl) ?? -1,
  loss: (g) => share('loss', g.wdl) ?? -1,
  score: (g) => scoreOf(g.wdl) ?? -1,
  perf: (g) => g.wdl.perf || 0,
  avg: (g) => g.wdl.avg_opp || 0,
  diff: (g) => (g.wdl.rated ? g.wdl.rating_diff : -1e9),
  white: (g) => nOf(g.as?.white || { win: 0, draw: 0, loss: 0 }),
  black: (g) => nOf(g.as?.black || { win: 0, draw: 0, loss: 0 }),
  last: (g) => Date.parse(g.last) || 0,
};

function anSorted(id, rows, fixed) {
  const key = AN.sort[id];
  if (fixed && !key) return rows;
  const k = key || 'n';
  const desc = !k.startsWith('-');
  const fn = AN_SORTS[k.replace(/^-/, '')];
  const out = [...rows].sort((a, b) => {
    const va = fn(a), vb = fn(b);
    const c = va < vb ? -1 : va > vb ? 1 : 0;
    return (desc ? -c : c) || nOf(b.wdl) - nOf(a.wdl);
  });
  // Text sorts A→Z first.
  return k.replace(/^-/, '') === 'name' ? out.reverse() : out;
}

function anTh(id, key, label, tip = '', cls = 'num') {
  const cur = AN.sort[id] || '';
  const on = cur.replace(/^-/, '') === key;
  const dir = on ? (cur.startsWith('-') ? 'ascending' : 'descending') : 'none';
  return `<th class="${cls} sortable" data-sort="${id}:${key}" aria-sort="${dir}" ${tip ? `title="${esc(tip)}"` : ''}><button class="link">${label}${on ? (cur.startsWith('-') ? ' ↑' : ' ↓') : ''}</button></th>`;
}

function anMore(id, rows, limit, render) {
  const shown = AN.more[id] ? rows : rows.slice(0, limit);
  return render(shown) + (rows.length > limit ? `<div class="an-more"><button class="small" data-more="${id}">${AN.more[id] ? 'Show fewer' : `Show all ${rows.length}`}</button></div>` : '');
}

// anTable is a breakdown: one row per group, its results and score.
function anTable(id, rows, o = {}) {
  if (!rows.length) return '<div class="empty">None</div>';
  const name = o.name || ((g) => esc(g.name || g.key));
  const sorted = anSorted(id, rows, o.fixed);
  const hasRating = rows.some((g) => g.wdl.avg_opp);
  const hasDiff = rows.some((g) => g.wdl.rated);
  return anMore(id, sorted, o.limit || 15, (list) => `<div class="an-scroll"><table class="an-table">
    <tr>${anTh(id, 'name', o.label || '', '', '')}${anTh(id, 'n', 'Games')}<th class="wdl-h">W / D / L</th>${o.compact ? '' : `${anTh(id, 'win', 'Win')}${anTh(id, 'draw', 'Draw')}${anTh(id, 'loss', 'Loss')}`}${anTh(id, 'score', 'Score', 'Points won out of points played')}
      ${hasRating ? `${anTh(id, 'avg', 'Avg. opp.', 'Average opponent rating')}${anTh(id, 'perf', 'Perf.', 'Performance rating')}` : ''}${hasDiff && !o.compact ? anTh(id, 'diff', '± Rating', 'Net rating change over rated games') : ''}</tr>
    ${list.map((g) => `<tr><td>${name(g)}</td><td class="num">${nOf(g.wdl).toLocaleString()}</td><td class="wdl-cell">${wdlBar(g.wdl)}</td>
      ${o.compact ? '' : `<td class="num">${pct(share('win', g.wdl))}</td><td class="num">${pct(share('draw', g.wdl))}</td><td class="num">${pct(share('loss', g.wdl))}</td>`}
      <td class="num"><b>${pct(scoreOf(g.wdl))}</b></td>
      ${hasRating ? `<td class="num">${g.wdl.avg_opp || '—'}</td><td class="num">${g.wdl.perf || '—'}</td>` : ''}
      ${hasDiff && !o.compact ? `<td class="num">${g.wdl.rated ? ratingDiffHTML(g.wdl.rating_diff) : '<span class="subtle">—</span>'}</td>` : ''}</tr>`).join('')}
  </table></div>`);
}

// A cell with one color's games and score against a group.
function anColorCell(w) {
  if (!w || !nOf(w)) return '<td class="num subtle">—</td>';
  return `<td class="num" title="${w.win}W ${w.draw}D ${w.loss}L">${nOf(w)} <span class="subtle">· ${pct(scoreOf(w))}</span></td>`;
}

function anSearch(id, ph) {
  return `<div class="an-search">${ic('search')}<input type="search" data-q="${id}" placeholder="${esc(ph)}" value="${esc(AN.q[id])}" aria-label="${esc(ph)}"></div>`;
}
const anMatch = (id, ...texts) => { const q = AN.q[id].trim().toLowerCase(); return !q || texts.some((t) => String(t || '').toLowerCase().includes(q)); };

function anOpenToggle() {
  return `<span class="seg" role="group" aria-label="Group openings by">
    <button class="small ${AN.open === 'family' ? 'on' : ''}" data-open="family" aria-pressed="${AN.open === 'family'}" title="Sicilian Defense, French Defense, …">Family</button>
    <button class="small ${AN.open === 'line' ? 'on' : ''}" data-open="line" aria-pressed="${AN.open === 'line'}" title="Each named ECO line, e.g. B90 Sicilian Defense: Najdorf Variation">Line</button></span>`;
}

function anOpenings(d) {
  const all = AN.open === 'family' ? d.families : d.openings;
  const rows = all.filter((g) => anMatch('openings', g.key, g.name));
  if (!rows.length) return `<div class="empty">${AN.q.openings ? 'No opening matches' : 'No openings recorded yet: they are named from the moves as games are played.'}</div>`;
  const id = 'openings';
  // Usage is each opening's share of every game with a named opening.
  const named = all.reduce((n, g) => n + nOf(g.wdl), 0);
  const cell = (k, w) => `<td class="num" title="${anCount(w[k], k)}">${w[k]} <span class="subtle">· ${pct(share(k, w))}</span></td>`;
  return `<div class="subtle an-note">${plural(all.length, AN.open === 'family' ? 'opening family' : 'opening line').replace('familys', 'families')} over ${plural(named, 'decided game')} with a named opening.</div>` + anMore(id, anSorted(id, rows), 20, (list) => `<div class="an-scroll"><table class="an-table">
    <tr>${anTh(id, 'name', 'Opening', '', '')}${anTh(id, 'n', 'Used', 'Games played in this opening, and their share of all games with a named opening')}<th class="wdl-h">W / D / L</th>${anTh(id, 'win', 'Wins')}${anTh(id, 'draw', 'Draws')}${anTh(id, 'loss', 'Losses')}${anTh(id, 'score', 'Score', 'Points won out of points played')}${anTh(id, 'white', 'As white', 'Games and score with white')}${anTh(id, 'black', 'As black', 'Games and score with black')}${anTh(id, 'avg', 'Avg. opp.', 'Average opponent rating')}${anTh(id, 'perf', 'Perf.', 'Performance rating')}${anTh(id, 'diff', '± Rating', 'Net rating change from rated games in this opening')}${anTh(id, 'last', 'Last played', '', '')}</tr>
    ${list.map((g) => `<tr><td class="an-name">${esc(g.name || g.key)}</td>
      <td class="num"><b>${nOf(g.wdl)}</b> <span class="subtle">· ${pct(named ? nOf(g.wdl) / named : null, 1)}</span></td><td class="wdl-cell">${wdlBar(g.wdl)}</td>
      ${cell('win', g.wdl)}${cell('draw', g.wdl)}${cell('loss', g.wdl)}<td class="num"><b>${pct(scoreOf(g.wdl))}</b></td>
      ${anColorCell(g.as?.white)}${anColorCell(g.as?.black)}<td class="num">${g.wdl.avg_opp || '—'}</td><td class="num">${g.wdl.perf || '—'}</td>
      <td class="num">${g.wdl.rated ? ratingDiffHTML(g.wdl.rating_diff) : '<span class="subtle">—</span>'}</td>
      <td class="subtle" title="${esc(new Date(g.last).toLocaleString())}">${esc(since(g.last))} ago</td></tr>`).join('')}
  </table></div>`);
}

function anOpponents(d) {
  const rows = d.opponents.filter((g) => anMatch('opponents', g.name, g.key));
  if (!rows.length) return `<div class="empty">${AN.q.opponents ? 'No opponent matches' : 'No opponents yet'}</div>`;
  const id = 'opponents';
  const multi = S.bots.length > 1;
  return anMore(id, anSorted(id, rows), 20, (list) => `<div class="an-scroll"><table class="an-table">
    <tr>${anTh(id, 'name', 'Opponent', '', '')}${anTh(id, 'n', 'Games')}<th class="wdl-h">W / D / L</th>${anTh(id, 'score', 'Score')}${anTh(id, 'avg', 'Rating', 'Their average rating over these games')}${anTh(id, 'perf', 'Perf.', 'Our performance rating against them')}${anTh(id, 'diff', '± Rating', 'Net rating change from games against them')}${anTh(id, 'white', 'As white')}${anTh(id, 'black', 'As black')}${multi ? '<th>Bots</th>' : ''}${anTh(id, 'last', 'Last played', '', '')}</tr>
    ${list.map((g) => `<tr><td class="an-name">${fullNameHTML(S.bots.find((b) => b.url) || S.bots[0], g.name || g.key)}</td>
      <td class="num">${nOf(g.wdl)}</td><td class="wdl-cell">${wdlBar(g.wdl)}</td><td class="num"><b>${pct(scoreOf(g.wdl))}</b> <span class="subtle">${g.wdl.win}/${g.wdl.draw}/${g.wdl.loss}</span></td>
      <td class="num">${g.wdl.avg_opp || '—'}</td><td class="num">${g.wdl.perf || '—'}</td><td class="num">${g.wdl.rated ? ratingDiffHTML(g.wdl.rating_diff) : '<span class="subtle">—</span>'}</td>
      ${anColorCell(g.as?.white)}${anColorCell(g.as?.black)}
      ${multi ? `<td class="an-bots">${(g.bots || []).map((b) => `<span class="key" style="background:${botColor(b)}" title="${esc(botName(b))}"></span>`).join('')}<span class="subtle">${(g.bots || []).map(botName).map(esc).join(', ')}</span></td>` : ''}
      <td class="subtle" title="${esc(new Date(g.last).toLocaleString())}">${esc(since(g.last))} ago</td></tr>`).join('')}
  </table></div>`);
}

const AN_ENDINGS = { mate: 'Checkmate', resign: 'Resignation', outoftime: 'Time forfeit', timeout: 'Opponent left', draw: 'Draw (agreed or rule)', stalemate: 'Stalemate', insufficientMaterialClaim: 'Insufficient material', variantEnd: 'Variant end', cheat: 'Cheat detected', noStart: 'No start', unknownFinish: 'Unknown' };
const anEnding = (k) => AN_ENDINGS[k] || k;

function bindAnalytics(el, d) {
  $$('select[data-f]', el).forEach((s) => s.onchange = () => {
    AN.f[s.dataset.f] = s.value;
    localStorage.setItem('anFilters', JSON.stringify(AN.f));
    AN.more = {};
    loadAnalytics();
  });
  const reset = $('#anReset', el);
  if (reset) reset.onclick = () => { AN.f = {}; localStorage.removeItem('anFilters'); loadAnalytics(); };
  if (!d) return;
  $$('[data-sort]', el).forEach((th) => $('button', th).onclick = () => {
    const [id, key] = th.dataset.sort.split(':');
    const cur = AN.sort[id] || '';
    AN.sort[id] = cur === key ? '-' + key : key;
    renderAnalytics();
  });
  $$('[data-more]', el).forEach((b) => b.onclick = () => { AN.more[b.dataset.more] = !AN.more[b.dataset.more]; renderAnalytics(); });
  $$('[data-open]', el).forEach((b) => b.onclick = () => { AN.open = b.dataset.open; localStorage.setItem('anOpen', AN.open); renderAnalytics(); });
  $$('[data-rspeed]', el).forEach((b) => b.onclick = () => { AN.ratingSpeed = b.dataset.rspeed; renderAnalytics(); });
  $$('input[data-q]', el).forEach((inp) => inp.oninput = () => {
    AN.q[inp.dataset.q] = inp.value;
    const pos = inp.selectionStart;
    renderAnalytics();
    const again = $(`input[data-q="${inp.dataset.q}"]`);
    if (again) { again.focus(); again.setSelectionRange(pos, pos); }
  });
  bindActivityHover($('#anAct', el), d.days);
  bindRatingHover($('#anRating', el), d);
}

// ---------- tournaments: created on lichess on a schedule ----------
const TN = { data: null, err: '', account: null, accountErr: '' };
const DAY_NAMES = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
const WEEK = [1, 2, 3, 4, 5, 6, 0]; // Monday first
const myZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';

function renderTnBar() {
  const el = $('#tnbar'); if (!el) return;
  const n = TN.data?.schedules.length;
  patchHTML(el, `
    <div class="brand"><img class="logo" src="/static/favicon.svg" alt=""><b>Shinkansen</b><span>Tournaments</span></div>
    <div class="subtle">${n ? plural(n, 'schedule') : ''}</div>
    <div class="spacer"></div>
    <div class="conn ${S.connected ? 'ok' : 'bad'}">${S.connected ? 'live' : 'reconnecting…'}</div>
    <a class="tv-link" href="/" id="tnPanelBtn" title="Back to the control panel (Esc)">${ic('dashboard')}<span class="lbl">Control panel</span></a>`);
  bindViewLink($('#tnPanelBtn'), 'panel');
}

async function loadTournaments() {
  try {
    TN.data = await api('GET', '/api/schedules'); TN.err = '';
  } catch (e) { TN.err = e.message; }
  if (S.view !== 'tournaments') return;
  renderTnBar(); renderTournaments();
  if (TN.data?.token_hint && !TN.account && !TN.accountErr) loadTnAccount();
}

async function loadTnAccount() {
  try {
    TN.account = await api('GET', '/api/schedules/account'); TN.accountErr = '';
  } catch (e) { TN.account = null; TN.accountErr = e.message; }
  if (S.view === 'tournaments') renderTournaments();
}

const fmtStart = (t) => new Date(t).toLocaleString([], { weekday: 'short', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
const clockText = (limit, inc) => `${{ 15: '¼', 30: '½', 45: '¾', 90: '1½' }[limit] || limit / 60}+${inc}`;
const ordinal = (n) => `${n}${[11, 12, 13].includes(n % 100) ? 'th' : ['th', 'st', 'nd', 'rd'][n % 10] || 'th'}`;

function whenText(s) {
  const day = s.repeat === 'daily' ? 'Every day'
    : s.repeat === 'weekly' ? (s.weekdays.length === 7 ? 'Every day' : `Every ${WEEK.filter((d) => s.weekdays.includes(d)).map((d) => DAY_NAMES[d]).join(', ')}`)
      : s.repeat === 'monthly' ? `Monthly on the ${ordinal(s.month_day)}`
        : new Date(`${s.date}T12:00`).toLocaleDateString([], { weekday: 'long', year: 'numeric', month: 'long', day: 'numeric' });
  return `${day} at ${s.time}${s.timezone === myZone() ? '' : ` (${s.timezone})`}`;
}

function whatText(s) {
  return [s.kind === 'swiss' ? 'Swiss' : 'Arena', s.clocks?.length ? `random clock: ${s.clocks.map((c) => clockText(c.limit, c.increment)).join(', ')}` : clockText(s.limit, s.increment), s.variant === 'standard' ? '' : s.variant, s.rated ? 'rated' : 'casual',
    s.kind === 'swiss' ? `${s.rounds} rounds` : `${s.minutes} min`, s.team && `team ${s.team}`, s.bots_allowed && 'bots allowed',
    s.min_rating && `${s.min_rating}+`, s.max_rating && `up to ${s.max_rating}`].filter(Boolean).join(' · ');
}

function scheduleHTML(s) {
  const now = Date.now();
  // Deleted on lichess: not listed as there, and not created again.
  const gone = s.created.filter((t) => t.gone && new Date(t.start) > now);
  const ahead = s.created.filter((t) => !t.gone && new Date(t.start) > now);
  const past = s.created.filter((t) => !t.gone && new Date(t.start) <= now).reverse();
  const made = new Set([...ahead, ...gone].map((t) => +new Date(t.start)));
  const next = s.next.filter((t) => !made.has(+new Date(t)));
  const link = (t) => `<a href="${esc(t.url)}" target="_blank" rel="noopener">${esc(t.name || t.id)}</a> <span class="subtle">${esc(fmtStart(t.start))}</span>`;
  return `<div class="card" data-sid="${esc(s.id)}">
    <div class="tn-head">
      <label class="switch" title="${s.enabled ? 'On' : 'Off: creates nothing'}"><input type="checkbox" data-toggle ${s.enabled ? 'checked' : ''} aria-label="Enable ${esc(s.name || 'schedule')}"><span></span></label>
      <div class="tn-what"><b>${esc(s.name || 'Name picked by lichess')}</b><div class="subtle">${esc(whatText(s))}</div></div>
      <div class="tn-acts"><button class="small" data-edit>${ic('pencil')}Edit</button><button class="small danger" data-del>${ic('trash')}Delete</button></div>
    </div>
    <div>${esc(whenText(s))} <span class="subtle">· created ${esc(leadText(s.lead_hours))} ahead</span></div>
    ${s.error ? `<div class="banner err tn-err">${esc(s.error)}${s.retry_at && s.enabled ? `<div class="subtle">Tries again ${esc(fmtStart(s.retry_at))}</div>` : ''}</div>` : ''}
    ${ahead.length ? `<div class="tn-list"><span class="subtle">On lichess</span>${ahead.map((t) => `<div>${link(t)}</div>`).join('')}</div>` : ''}
    ${gone.length ? `<div class="tn-list"><span class="subtle">Deleted on lichess, ${s.recreate_deleted ? 'being created again' : 'not created again'}</span>${gone.map((t) => `<div class="subtle">${esc(fmtStart(t.start))}</div>`).join('')}</div>` : ''}
    ${next.length ? `<div class="tn-list"><span class="subtle">Next</span>${next.map((t) => `<div>${esc(fmtStart(t))}</div>`).join('')}</div>` : ''}
    ${past.length ? `<details><summary class="subtle">Past (${past.length})</summary>${past.map((t) => `<div>${link(t)}</div>`).join('')}</details>` : ''}
  </div>`;
}

function tnTokenHTML(d) {
  const who = TN.account ? `Creates tournaments as <b>${esc(TN.account.username)}</b>` : TN.accountErr ? `<span class="c-loss">${esc(TN.accountErr)}</span>` : d.token_hint ? 'Checking the token…' : 'Add a lichess API token with the <code>tournament:write</code> scope to create tournaments.';
  return `<div class="card tn-head"><div class="tn-what">${who}${d.token_hint ? ` <span class="subtle mono">${esc(d.token_hint)}</span>` : ''}</div>
    <button class="small" id="tnToken">${ic('key')}${d.token_hint ? 'Change token' : 'Add token'}</button></div>`;
}

function renderTournaments() {
  const el = $('#tnbody'); if (!el) return;
  const d = TN.data;
  if (!d) { el.innerHTML = TN.err ? `<div class="banner err">${esc(TN.err)}</div>` : '<div class="empty">Loading…</div>'; return; }
  const open = $$('details[open]', el).map((n) => n.closest('[data-sid]').dataset.sid);
  el.innerHTML = `${TN.err ? `<div class="banner err">${esc(TN.err)}</div>` : ''}
    ${tnTokenHTML(d)}
    <div class="header"><h2>Schedules</h2><div class="actions"><button class="primary" id="tnNew">${ic('plus')}New schedule</button></div></div>
    ${d.schedules.map(scheduleHTML).join('') || '<div class="card"><div class="empty">No schedules yet. A schedule creates an Arena or Swiss tournament every day, on certain weekdays, monthly, or once on a date.</div></div>'}`;
  $('#tnToken', el).onclick = tnTokenModal;
  $('#tnNew', el).onclick = () => scheduleModal(null);
  for (const s of d.schedules) {
    const c = $(`[data-sid="${s.id}"]`, el);
    if (open.includes(s.id)) { const n = $('details', c); if (n) n.open = true; }
    $('[data-edit]', c).onclick = () => scheduleModal(s);
    $('[data-toggle]', c).onchange = async (e) => {
      try { await act(() => api('PUT', `/api/schedules/${s.id}`, { ...s, enabled: e.target.checked }), e.target.checked ? 'Schedule on' : 'Schedule off'); } catch { /* shown */ }
      loadTournaments();
    };
    $('[data-del]', c).onclick = async () => {
      if (!confirm(`Delete the schedule "${s.name || whenText(s)}"? Tournaments it already created stay on lichess.`)) return;
      await act(() => api('DELETE', `/api/schedules/${s.id}`), 'Schedule deleted');
      loadTournaments();
    };
  }
}

function tnTokenModal() {
  modal(`<h2>Lichess token for tournaments</h2>
    <div class="row"><label for="tnTok">API token (tournament:write scope)</label><input id="tnTok" type="password" autocomplete="off" placeholder="lip_…">
      <div class="help">Tournaments are created by this token's account. For a Swiss, or an arena for a team's members, it must be allowed to create tournaments for that team.</div></div>
    <div class="buttons"><button data-close>${ic('x')}Cancel</button><button class="primary" id="tnTokGo">${ic('save')}Save</button></div>`, (m, close) => {
    $('#tnTokGo', m).onclick = async () => {
      const token = $('#tnTok', m).value.trim();
      if (!token) { toast('Paste a token', 'err'); return; }
      await act(() => api('PUT', '/api/schedules/token', { token }), 'Token saved');
      TN.account = null; TN.accountErr = '';
      close(); loadTournaments();
    };
  });
}

const LEADS = [1, 2, 3, 6, 12, 24, 48, 72, 168];
const leadText = (h) => (h % 24 ? plural(h, 'hour') : plural(h / 24, 'day'));
const secsText = (n) => (!n ? 'Automatic' : n < 60 ? `${n} seconds` : n < 3600 ? plural(n / 60, 'minute') : n < 86400 ? plural(n / 3600, 'hour') : plural(n / 86400, 'day'));

function scheduleModal(s) {
  const ch = TN.data.choices;
  const d = s || { enabled: true, kind: 'arena', repeat: 'daily', weekdays: [], month_day: 1, date: '', time: '18:00', timezone: myZone(), lead_hours: 48, recreate_deleted: false,
    name: '', description: '', team: '', limit: 180, increment: 2, clocks: [], variant: 'standard', rated: true, min_rating: 0, max_rating: 0, min_rated_games: 0,
    minutes: 60, berserk: true, bots_allowed: true, rounds: 7, round_interval: 0 };
  // Every value stays selectable, even one no longer on offer.
  const sel = (id, label, list, cur, text = String, cls = '') => `<div class="field ${cls}"><label class="lbl" for="${id}">${label}</label><select id="${id}">${(list.includes(cur) ? list : [...list, cur]).map((v) => `<option value="${esc(v)}" ${v === cur ? 'selected' : ''}>${esc(text(v))}</option>`).join('')}</select></div>`;
  const box = (id, label, on, cls = '') => `<div class="field check ${cls}"><input type="checkbox" id="${id}" ${on ? 'checked' : ''}><label class="lbl" for="${id}">${label}</label></div>`;
  const input = (id, label, attrs, cur, cls = '', help = '') => `<div class="field ${cls}"><label class="lbl" for="${id}">${label}</label><input id="${id}" ${attrs} value="${esc(cur)}">${help ? `<div class="help">${help}</div>` : ''}</div>`;
  const orAny = (list) => [0, ...list];
  const mins = (n) => ({ 15: '¼', 30: '½', 45: '¾', 90: '1½' }[n] || n / 60) + ' min';
  const zones = Intl.supportedValuesOf ? Intl.supportedValuesOf('timeZone') : [];
  modal(`<h2>${s ? 'Edit schedule' : 'New schedule'}</h2>
    <div class="form tn-form">
      ${sel('tnKind', 'Type', ['arena', 'swiss'], d.kind, (v) => (v === 'arena' ? 'Arena (regular)' : 'Swiss'))}
      ${input('tnName', 'Name', 'maxlength="80" placeholder="Empty: lichess picks one"', d.name, '', `Variables are filled in for each tournament: ${(ch.name_vars || []).map((v) => `<code title="e.g. ${esc(v.example)}">{${esc(v.name)}}</code>`).join(' ')}. E.g. <code>Blitz {date}</code> gives "Blitz 12-31-26". 30 characters at most once filled in.`)}
      ${sel('tnRepeat', 'Repeat', ['daily', 'weekly', 'monthly', 'once'], d.repeat, (v) => ({ daily: 'Daily', weekly: 'Weekly', monthly: 'Monthly', once: 'Once, on a date' }[v]))}
      ${input('tnMonthDay', 'Day of the month', 'type="number" min="1" max="31"', d.month_day || 1, 'r-monthly', 'The last day in shorter months')}
      ${input('tnDate', 'Date', 'type="date"', d.date, 'r-once')}
      <div class="field wide r-weekly"><span class="lbl subtle">On</span><div class="checks">${WEEK.map((n) => `<label><input type="checkbox" data-day="${n}" ${d.weekdays.includes(n) ? 'checked' : ''}>${DAY_NAMES[n].slice(0, 3)}</label>`).join('')}</div></div>
      ${input('tnTime', 'Starts at', 'type="time" required', d.time)}
      ${input('tnZone', 'Time zone', 'list="tnZones" autocomplete="off"', d.timezone)}
      <datalist id="tnZones">${zones.map((z) => `<option value="${esc(z)}">`).join('')}</datalist>
      ${sel('tnLead', 'Create it on lichess', LEADS, d.lead_hours, (v) => `${leadText(v)} before`)}
      ${sel('tnLimitA', 'Clock', ch.arena_limits, ch.arena_limits.includes(d.limit) ? d.limit : 180, mins, 'k-arena')}
      ${sel('tnLimitS', 'Clock', ch.swiss_limits, d.limit, mins, 'k-swiss')}
      ${sel('tnIncA', 'Increment', ch.arena_increments, ch.arena_increments.includes(d.increment) ? d.increment : 0, (v) => `${v} s`, 'k-arena')}
      ${input('tnIncS', 'Increment (seconds)', 'type="number" min="0" max="120"', d.increment, 'k-swiss')}
      ${input('tnClocks', 'Random clocks (optional)', 'autocomplete="off" placeholder="e.g. 1+0, 3+0, 3+2, 5+3"', (d.clocks || []).map((c) => `${c.limit / 60}+${c.increment}`).join(', '), 'wide', 'Minutes+seconds, comma separated. When filled in, each tournament gets one of these at random instead of the clock above.')}
      ${sel('tnMinutes', 'Duration', ch.arena_minutes, d.minutes || 60, (v) => `${v} minutes`, 'k-arena')}
      ${input('tnRounds', 'Rounds', 'type="number" min="3" max="100"', d.rounds || 7, 'k-swiss')}
      ${sel('tnInterval', 'Between rounds', ch.round_intervals, d.round_interval, secsText, 'k-swiss')}
      ${sel('tnVariant', 'Variant', ch.variants, d.variant)}
      ${input('tnTeam', '<span class="k-swiss">Team</span><span class="k-arena">Team members only (optional)</span>', 'list="tnTeams" autocomplete="off" placeholder="team id or URL"', d.team)}
      <datalist id="tnTeams">${(TN.account?.teams || []).map((t) => `<option value="${esc(t.id)}">${esc(t.name)}</option>`).join('')}</datalist>
      ${sel('tnMin', 'Minimum rating', orAny(ch.min_ratings), d.min_rating, (v) => v || 'None')}
      ${sel('tnMax', 'Maximum rating', orAny(ch.max_ratings), d.max_rating, (v) => v || 'None')}
      ${sel('tnGames', 'Minimum rated games', orAny(ch.rated_games), d.min_rated_games, (v) => v || 'None')}
      <div class="field wide"><label class="lbl" for="tnDesc">Description</label><textarea id="tnDesc" rows="3">${esc(d.description)}</textarea></div>
      ${box('tnRated', 'Rated', d.rated)}
      ${box('tnBerserk', 'Berserk allowed', d.berserk, 'k-arena')}
      ${box('tnBots', 'Bots may join', d.bots_allowed, 'k-arena')}
      ${box('tnRecreate', 'Create again if deleted on lichess', d.recreate_deleted)}
    </div>
    <p class="help" id="tnNote"></p>
    <div class="buttons"><button data-close>${ic('x')}Cancel</button><button class="primary" id="tnGo">${ic('save')}Save</button></div>`, (m, close) => {
    $('.modal', m).classList.add('wide');
    const val = (id) => $(`#${id}`, m).value, num = (id) => Number(val(id)), on = (id) => $(`#${id}`, m).checked;
    const sync = () => {
      const kind = val('tnKind'), rep = val('tnRepeat');
      for (const k of ['arena', 'swiss']) $$(`.k-${k}`, m).forEach((n) => { n.hidden = k !== kind; });
      for (const k of ['weekly', 'monthly', 'once']) $$(`.r-${k}`, m).forEach((n) => { n.hidden = k !== rep; });
      $('#tnNote', m).textContent = `If the next start is less than ${leadText(num('tnLead'))} away, the tournament is created on lichess as soon as you save.${s?.created.some((t) => !t.gone && new Date(t.start) > Date.now()) ? ' Tournaments already created are not changed; cancel those on lichess if they no longer fit.' : ''}`;
    };
    for (const id of ['tnKind', 'tnRepeat', 'tnLead']) $(`#${id}`, m).onchange = sync;
    sync();
    $('#tnGo', m).onclick = async (ev) => {
      const btn = ev.currentTarget, kind = val('tnKind'), sw = kind === 'swiss';
      const clocks = [];
      for (const part of val('tnClocks').split(/[\s,;]+/).filter(Boolean)) {
        const c = /^(\d*\.?\d+|[¼½¾])\+(\d+)$/.exec(part);
        if (!c) { toast(`"${part}" is not a clock: write minutes+seconds, like 3+2`, 'err'); return; }
        clocks.push({ limit: Math.round(({ '¼': 0.25, '½': 0.5, '¾': 0.75 }[c[1]] ?? Number(c[1])) * 60), increment: Number(c[2]) });
      }
      const body = {
        enabled: d.enabled, kind, name: val('tnName'), description: val('tnDesc'), team: val('tnTeam'),
        repeat: val('tnRepeat'), weekdays: $$('[data-day]:checked', m).map((n) => Number(n.dataset.day)), month_day: num('tnMonthDay'), date: val('tnDate'),
        time: val('tnTime').slice(0, 5), timezone: val('tnZone').trim(), lead_hours: num('tnLead'), recreate_deleted: on('tnRecreate'),
        limit: num(sw ? 'tnLimitS' : 'tnLimitA'), increment: num(sw ? 'tnIncS' : 'tnIncA'), clocks, variant: val('tnVariant'), rated: on('tnRated'),
        min_rating: num('tnMin'), max_rating: num('tnMax'), min_rated_games: num('tnGames'),
        minutes: num('tnMinutes'), berserk: on('tnBerserk'), bots_allowed: on('tnBots'), rounds: num('tnRounds'), round_interval: num('tnInterval'),
      };
      btn.disabled = true; // a second click would add a second schedule
      try {
        await act(() => (s ? api('PUT', `/api/schedules/${s.id}`, body) : api('POST', '/api/schedules', body)), 'Schedule saved');
      } catch { btn.disabled = false; return; }
      close(); loadTournaments();
    };
  });
}

boot();
