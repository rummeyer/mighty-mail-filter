'use strict';

// The login: who, and their password. Without users, or logged in already, on to the page.
const $ = (id) => document.getElementById(id);
const LANG = document.documentElement.dataset.lang === 'en' ? 'en' : 'de';
if (LANG === 'en') document.title = 'Login · mighty-mail-filter';

(async () => {
  const session = await fetch('/api/session', { headers: { 'X-Lang': LANG } }).then((r) => r.json()).catch(() => null);
  if (session?.allowed) {
    location.replace('/');
    return;
  }
  // The users A–Z; the one who logged in here last picked.
  const names = [...(session?.names || [])].sort((a, b) => a.localeCompare(b, LANG, { sensitivity: 'base' }));
  let last = '';
  try { last = localStorage.getItem('mmf-user') || ''; } catch { /* none kept */ }
  $('name').replaceChildren(...names.map((n) => { const o = document.createElement('option'); o.value = o.textContent = n; return o; }));
  if (names.includes(last)) $('name').value = last;
  $('name-label').hidden = names.length === 0;
  $('password').focus();
})();

$('login').addEventListener('submit', async (e) => {
  e.preventDefault();
  $('error').hidden = true;
  const res = await fetch('/api/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Lang': LANG },
    body: JSON.stringify({ name: $('name').value, password: $('password').value }),
  });
  if (res.ok) {
    try { localStorage.setItem('mmf-user', $('name').value); } catch { /* not kept then */ }
    location.replace('/');
    return;
  }
  const data = await res.json().catch(() => ({}));
  $('error').textContent = data.error || `HTTP ${res.status}`;
  $('error').hidden = false;
  $('password').select();
});
