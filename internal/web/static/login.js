'use strict';

// The login: who, and their password — and, with an authenticator set up, its code, once the
// server asks for it. Without users, or logged in already, on to the page.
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
  // From outside the names are not shown: typed, the last one typed here filled in.
  if (session?.typed) {
    const input = document.createElement('input');
    input.id = 'name';
    input.type = 'email';
    input.autocomplete = 'username';
    // The users are their mail addresses: asked for so.
    $('name-label').querySelector('span[lang=de]').textContent = 'E-Mail';
    $('name-label').querySelector('span[lang=en]').textContent = 'Email';
    input.required = true;
    input.value = last;
    $('name').replaceWith(input);
    $('name-label').hidden = false;
    (last ? $('password') : input).focus();
    return;
  }
  $('name').replaceChildren(...names.map((n) => { const o = document.createElement('option'); o.value = o.textContent = n; return o; }));
  if (names.includes(last)) $('name').value = last;
  $('name-label').hidden = names.length === 0;
  $('password').focus();
})();

// codeStep shows the screen for the code, or back the one for name and password. The name and
// password stay as typed: sent again with the code.
function codeStep(on) {
  $('step-password').hidden = on;
  $('step-code').hidden = !on;
  $('code').required = on;
  $('code').value = '';
  $('error').hidden = true;
  (on ? $('code') : $('password')).focus();
}
$('back').addEventListener('click', (e) => { e.preventDefault(); codeStep(false); });

$('login').addEventListener('submit', async (e) => {
  e.preventDefault();
  $('error').hidden = true;
  const res = await fetch('/api/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Lang': LANG },
    body: JSON.stringify({ name: $('name').value, password: $('password').value, code: $('code').value }),
  });
  if (res.ok) {
    try { localStorage.setItem('mmf-user', $('name').value); } catch { /* not kept then */ }
    location.replace('/');
    return;
  }
  const data = await res.json().catch(() => ({}));
  // The password was right; the authenticator's code is asked for, on the next screen.
  if (data.code && $('step-code').hidden) {
    codeStep(true);
    return;
  }
  $('error').textContent = data.error || `HTTP ${res.status}`;
  $('error').hidden = false;
  (data.code ? $('code') : $('password')).select();
});
