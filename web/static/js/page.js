// The language choice of the page, and what the Go client needs of it: see
// cmd/game/i18n.go. The texts are in lang/sv.js for both.
import sv from './lang/sv.js';
import { lang, onLang, pickLang, setLang } from './i18n.js';
import { mountFlags, showFlags } from './flags.js';

// The language is kept with the other settings, which the Go client writes.
const KEY = 'sna-settings';
const read = () => {
  try { return Object(JSON.parse(localStorage.getItem(KEY))); } catch { return {}; }
};

setLang(pickLang(read().lang));
mountFlags((code) => {
  try { localStorage.setItem(KEY, JSON.stringify({ ...read(), lang: code })); } catch { /* storage blocked */ }
  // Give the keyboard back to the game after a choice made with a key.
  if (document.activeElement?.closest('#lang-flags')) document.activeElement.blur();
});
globalThis.i18n = { sv, lang, onLang, showFlags };
