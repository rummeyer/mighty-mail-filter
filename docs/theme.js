// The theme as in the app: light, dark or the system's, kept once chosen. Loaded in <head>, so the
// page is painted in it from the start; the switch in the header is bound once the page is there.
(function () {
  const root = document.documentElement;
  const media = window.matchMedia('(prefers-color-scheme: dark)');
  let pref = 'auto';
  try { pref = localStorage.getItem('mmf-site-theme') || 'auto'; } catch (e) { /* private mode */ }

  function apply() {
    root.dataset.themePref = pref;
    root.dataset.theme = pref === 'auto' ? (media.matches ? 'dark' : 'light') : pref;
    const b = document.getElementById('theme');
    if (!b) return;
    const en = root.dataset.lang === 'en';
    const name = (en ? { light: 'light mode', dark: 'dark mode', auto: 'system mode' } : { light: 'Hell-Modus', dark: 'Dunkel-Modus', auto: 'System-Modus' })[pref];
    b.title = name;
    b.setAttribute('aria-label', en ? `Switch between light, dark and system mode (currently ${name})` : `Zwischen hell, dunkel und System wechseln (aktuell ${name})`);
  }
  // Three in a ring, the first click always away from what is on screen.
  function next() {
    const away = media.matches ? 'light' : 'dark';
    if (pref === 'auto') return away;
    if (pref === away) return media.matches ? 'dark' : 'light';
    return 'auto';
  }
  media.addEventListener('change', apply);
  apply();
  document.addEventListener('DOMContentLoaded', () => {
    apply();
    document.getElementById('theme')?.addEventListener('click', () => {
      pref = next();
      try {
        if (pref === 'auto') localStorage.removeItem('mmf-site-theme');
        else localStorage.setItem('mmf-site-theme', pref);
      } catch (e) { /* private mode */ }
      apply();
    });
    document.querySelectorAll('.langs button').forEach((b) => b.addEventListener('click', () => setTimeout(apply)));
  });
})();
