'use strict';

// The login: the password, where one is set. Without one, or logged in already, on to the page.
const $ = (id) => document.getElementById(id);
const LANG = document.documentElement.dataset.lang === 'en' ? 'en' : 'de';
if (LANG === 'en') document.title = 'Login · mighty-mail-filter';

(async () => {
  const session = await fetch('/api/session', { headers: { 'X-Lang': LANG } }).then((r) => r.json()).catch(() => null);
  if (session?.allowed) {
    location.replace('/');
    return;
  }
  if (session && !session.set) {
    // No password yet: it is set on the machine itself, never through the page.
    $('error').textContent = LANG === 'en'
      ? 'No password is set yet. Set one on the machine: mighty-mail-filter --config … --set-password'
      : 'Noch kein Passwort gesetzt. Auf dem Rechner setzen: mighty-mail-filter --config … --set-password';
    $('error').hidden = false;
    $('login').querySelector('button').disabled = true;
    return;
  }
  $('password').focus();
})();

$('login').addEventListener('submit', async (e) => {
  e.preventDefault();
  $('error').hidden = true;
  const res = await fetch('/api/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Lang': LANG },
    body: JSON.stringify({ password: $('password').value }),
  });
  if (res.ok) {
    location.replace('/');
    return;
  }
  const data = await res.json().catch(() => ({}));
  $('error').textContent = data.error || `HTTP ${res.status}`;
  $('error').hidden = false;
  $('password').select();
});
