'use strict';

const $ = (id) => document.getElementById(id);

// The language lang.js chose: T(de, en) is the text in it.
const LANG = document.documentElement.dataset.lang === 'en' ? 'en' : 'de';
const T = (de, en) => (LANG === 'en' ? en : de);
const LOCALE = T('de-DE', 'en-GB');

if (LANG === 'en') {
  for (const name of ['title', 'placeholder', 'aria-label']) {
    for (const node of document.querySelectorAll(`[data-en-${name}]`)) node.setAttribute(name, node.getAttribute(`data-en-${name}`));
  }
}

/** Makes an element: el('li', 'row', child, 'text', …); falsy children are left out. Text is text. */
function el(tag, className, ...children) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  for (const child of children) {
    if (child !== null && child !== undefined && child !== false && child !== '') node.append(child);
  }
  return node;
}

function button(text, className, onClick) {
  const b = el('button', className, text);
  b.type = 'button';
  b.addEventListener('click', () => onClick(b));
  return b;
}

/** An × that removes — asked first: a blinking "?" for a moment, a second click does it. */
function removeX(label, onClick) {
  let armed = null;
  const b = button('×', 'link row-x', () => {
    if (armed) {
      clearTimeout(armed);
      armed = null;
      b.textContent = '×';
      b.classList.remove('asking');
      onClick(b);
      return;
    }
    b.textContent = '?';
    b.classList.add('asking');
    armed = setTimeout(() => { armed = null; b.textContent = '×'; b.classList.remove('asking'); }, 4000);
  });
  b.title = label;
  b.setAttribute('aria-label', label);
  return b;
}

/** Calls the API: JSON in and out; its error as the thrown message. */
async function api(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: { 'X-Lang': LANG, ...(body ? { 'Content-Type': 'application/json' } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (res.status === 401) location.href = '/login';
  if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
  return data;
}

/**
 * A long action — moving or deleting many mails: the server runs it on its own and the page
 * waits behind a dialog with a progress bar, greyed out and not to be used until it is done, so
 * that nothing is changed half way and no request has to wait minutes (Safari gives up: "Load
 * failed"). Answers what the action came to.
 */
async function runWork(path, body) {
  const started = await api('POST', path, body);
  return waitWork(started.work);
}

/**
 * Several long actions one after the other — the inbox's spam decided, some to the junk folder,
 * some back: one dialog over all of them, its text and bar changing, not closing between.
 */
let workHeld = 0;
async function holdWork(run) {
  workHeld++;
  $('work').hidden = false;
  document.body.classList.add('working');
  try {
    return await run();
  } finally {
    if (--workHeld === 0) {
      $('work').hidden = true;
      document.body.classList.remove('working');
    }
  }
}

/**
 * An action and everything after it under one dialog: the long actions it runs, one after the
 * other, then the counts and the tab's lists read anew — the page usable again only once what
 * it shows is what the mailbox holds.
 */
async function act(run) {
  return holdWork(async () => {
    try {
      return await run();
    } finally {
      await refreshView();
    }
  });
}

/** The counts and the open tab's lists read anew; the search's results stay as they are. */
async function refreshView() {
  $('work-label').textContent = T('Ansicht wird aktualisiert …', 'Updating the view …');
  $('work-count').textContent = '';
  $('work-bar').style.width = '100%';
  const name = (location.hash || '#search').slice(1);
  await Promise.all([
    refreshCounts(),
    loaders[name] && name !== 'search' && name !== 'settings' ? loaders[name]() : null,
  ]);
  refreshStatus();
}

/** Shows the action under way until it is done; its result, or its error thrown. */
async function waitWork(id) {
  const box = $('work');
  box.hidden = false;
  document.body.classList.add('working');
  try {
    for (;;) {
      let w;
      try {
        w = await api('GET', '/api/work');
      } catch {
        await new Promise((r) => setTimeout(r, 1500)); // the Pi restarting, the wifi gone a moment
        continue;
      }
      if (id === undefined) id = w.id;
      $('work-label').textContent = w.label;
      const total = Math.max(w.total, 1);
      $('work-bar').style.width = `${Math.round((100 * w.done) / total)}%`;
      $('work-count').textContent = T(`${w.done.toLocaleString(LOCALE)} von ${w.total.toLocaleString(LOCALE)}`, `${w.done.toLocaleString(LOCALE)} of ${w.total.toLocaleString(LOCALE)}`);
      if (w.id === id && !w.active) {
        if (w.error) throw new Error(w.error);
        return w.result || {};
      }
      await new Promise((r) => setTimeout(r, 500));
    }
  } finally {
    if (workHeld === 0) {
      box.hidden = true;
      document.body.classList.remove('working');
    }
  }
}

/**
 * Asked once more, as feed-my-accounting asks: the first click turns the button red and blinking,
 * "Sicher?"; only a second one within four seconds does it. True when this click is that second one.
 */
function sure(b) {
  const disarm = () => {
    clearTimeout(b.armed);
    b.armed = null;
    b.classList.remove('armed');
    b.replaceChildren(...b.label);
    b.style.width = b.wasWidth || '';
  };
  if (b.armed) {
    disarm();
    return true;
  }
  b.label = [...b.childNodes];
  // Its size as it is, kept while it asks: "Sicher?" in place of a longer word, it does not shrink.
  b.wasWidth = b.style.width;
  const small = b.classList.contains('link') || b.classList.contains('sender'); // as small as it can
  if (!small) b.style.width = `${b.getBoundingClientRect().width}px`;
  b.classList.add('armed');
  b.textContent = T('Sicher?', 'Sure?');
  b.armed = setTimeout(disarm, 4000);
  return false;
}

/** A short notice at the bottom, gone after a while. */
function toast(text, bad = false) {
  const t = el('div', bad ? 'toast bad' : 'toast', text);
  document.body.append(t);
  setTimeout(() => t.remove(), bad ? 7000 : 3500);
}

// ── Theme, as on rummeyer.com: auto → the other one → this one → auto ──

function nextTheme(pref) {
  const systemDark = window.matchMedia?.('(prefers-color-scheme: dark)').matches;
  const away = systemDark ? 'light' : 'dark';
  if (pref === 'auto') return away;
  if (pref === away) return systemDark ? 'dark' : 'light';
  return 'auto';
}
function labelTheme() {
  const pref = document.documentElement.dataset.themePref || 'auto';
  const name = T({ light: 'Hell-Modus', dark: 'Dunkel-Modus', auto: 'System-Modus' }, { light: 'light mode', dark: 'dark mode', auto: 'system mode' })[pref];
  $('theme').title = name;
  $('theme').setAttribute('aria-label', name);
}
$('theme').addEventListener('click', () => {
  const root = document.documentElement;
  const next = nextTheme(root.dataset.themePref || 'auto');
  root.dataset.themePref = next;
  try {
    if (next === 'auto') localStorage.removeItem('theme');
    else localStorage.setItem('theme', next);
  } catch { /* private window */ }
  if (next === 'auto') delete root.dataset.theme;
  else root.dataset.theme = next;
  labelTheme();
});
labelTheme();

// ── Tabs ──

const loaders = {};
/**
 * Groups that fold, as in feed-my-accounting: each heading of a long tab with what follows it,
 * up to the next heading, in a box that opens and closes on its title — closed at first, the
 * count in the title telling what is inside. The save bar of the settings stays outside.
 */
/** How the flaps were left, kept in this browser: open or closed, by tab and title. */
const FOLDS_KEY = 'mmf-folds';
let folds = {};
try { folds = JSON.parse(localStorage.getItem(FOLDS_KEY) || '{}') || {}; } catch { folds = {}; }

function foldGroups(container, { open = false } = {}) {
  let box = null;
  for (const node of [...container.children]) {
    if (node.tagName === 'H2') {
      box = el('details', 'group');
      // Opened or closed as left last time; else as the tab has it at first.
      const key = `${container.id}:${node.querySelector('[lang="de"]')?.textContent || node.textContent.trim()}`;
      box.open = key in folds ? !!folds[key] : open;
      box.addEventListener('toggle', function () {
        folds[key] = this.open;
        try { localStorage.setItem(FOLDS_KEY, JSON.stringify(folds)); } catch { /* not kept then */ }
      });
      const summary = el('summary');
      node.before(box);
      summary.append(node);
      // A count for a list of mails that has none of its own yet.
      if (!node.querySelector('.count')) {
        const icon = node.querySelector('.gicon');
        if (icon) icon.before(el('span', 'count auto'), ' ');
        else node.append(' ', el('span', 'count auto'));
      }
      box.append(summary);
    } else if (box && !node.classList.contains('savebar')) {
      box.append(node);
    } else if (node.classList.contains('savebar')) {
      box = null;
    }
  }
}
foldGroups($('tab-bulk'));
foldGroups($('settings'), { open: true }); // settings: open at first
foldGroups($('tab-spam'), { open: true }); // spam and not spam: open at first
foldGroups($('tab-learned'), { open: true }); // short lists: open at first
foldGroups($('tab-cleanup'));

// Who is logged in: an admin sees everything; anyone else the Spam, Automails and Aufräumen tabs,
// of the mailbox given them — no pick of it. Without users, everyone is an admin.
let me = { admin: true, name: '', account: '' };
const USER_TABS = ['spam', 'bulk', 'cleanup', 'history'];
const mayTab = (name) => me.admin || USER_TABS.includes(name);

function showTab() {
  // Coupons and parcels were tabs of their own: now in Automails.
  if (['#coupons', '#shipments'].includes(location.hash)) { history.replaceState(null, '', '#bulk'); }
  const name = (location.hash || (me.admin ? '#search' : '#spam')).slice(1);
  const known = document.getElementById(`tab-${name}`) && mayTab(name) ? name : (me.admin ? 'search' : 'spam');
  for (const tab of document.querySelectorAll('.tab')) tab.hidden = tab.id !== `tab-${known}`;
  for (const a of document.querySelectorAll('.tabs a')) a.classList.toggle('on', a.getAttribute('href') === `#${known}`);
  loaders[known]?.();
  showPick();
}

// The mailbox pick: only where lists of mails are, and only with more than one mailbox. Learned,
// log and settings are of all mailboxes alike.
let manyAccounts = false;
function showPick() {
  const name = (location.hash || '#search').slice(1);
  $('account-pick').hidden = !me.admin || !manyAccounts || !['search', 'spam', 'bulk', 'cleanup', 'history'].includes(name);
}
window.addEventListener('hashchange', showTab);

// ── A list of mails, the same in every tab ──

const dateFmt = new Intl.DateTimeFormat(LOCALE, { day: '2-digit', month: '2-digit', year: '2-digit' });
const timeFmt = new Intl.DateTimeFormat(LOCALE, { hour: '2-digit', minute: '2-digit' });

/** When, short: the time today, else the day. */
function when(iso) {
  const d = new Date(iso);
  return d.toDateString() === new Date().toDateString() ? timeFmt.format(d) : dateFmt.format(d);
}

function day(ymd) {
  const [y, m, d] = ymd.split('-').map(Number);
  return dateFmt.format(new Date(y, m - 1, d));
}

/** The coupon's tag: until when, red when past, yellow within three days. */
function couponTag(m) {
  if (!m.coupon) return null;
  if (!m.couponExpires) return el('span', 'tag coupon', T('Gutschein', 'coupon'));
  const [y, mo, d] = m.couponExpires.split('-').map(Number);
  const left = (new Date(y, mo - 1, d + 1) - new Date()) / 86400000;
  const cls = left <= 0 ? 'expired' : left <= 3 ? 'soon' : 'coupon';
  const text = left <= 0 ? T(`abgelaufen ${day(m.couponExpires)}`, `expired ${day(m.couponExpires)}`) : T(`bis ${day(m.couponExpires)}`, `until ${day(m.couponExpires)}`);
  return el('span', `tag ${cls}`, text);
}

/** Spam as someone marked it, else as the AI saw it — the server's Mail.IsSpam. */
const isSpam = (m) => m.marked === 'spam' || (m.spam && m.marked !== 'ham');

/** A parcel's mail: its state as a tag; a proof of posting and a delivery in green, trouble in yellow. */
const SHIPMENT = {
  receipt: ['Einlieferungsbeleg', 'proof of posting', 'coupon'],
  announced: ['angekündigt', 'announced', ''],
  transit: ['unterwegs', 'on its way', ''],
  out_for_delivery: ['in Zustellung', 'out for delivery', ''],
  delivered: ['zugestellt', 'delivered', 'coupon'],
  problem: ['Problem', 'problem', 'soon'],
};
/** Why a mail looks faked, as the server tells it ("kind|what|domain"), in words; "" if not. */
function phishText(phish) {
  if (!phish) return '';
  const [kind, a, b] = phish.split('|');
  if (kind === 'dmarc') return T(`Gefälscht? Die DMARC-Prüfung schlug fehl: nicht von ${a}.`, `Faked? The DMARC check failed: not from ${a}.`);
  if (kind === 'named') return T(`Gefälscht? Der Name nennt ${a}, die Adresse ist bei ${b}.`, `Faked? The name says ${a}, the address is at ${b}.`);
  if (kind === 'name') return T(`Gefälscht? Gibt sich als „${a}“ aus – als erwünscht gelernt –, kommt aber unsigniert von ${b}.`, `Faked? Claims to be “${a}” – taught as wanted – but comes unsigned from ${b}.`);
  return '';
}

function shipmentTag(m) {
  const s = SHIPMENT[m.shipment];
  return s ? el('span', `tag ${s[2]}`, T(s[0], s[1])) : null;
}

/** The registered domain of an address, near enough: bank.example for emails.bank.example, shop.co.uk for news.shop.co.uk. */
function senderDomain(addr = '') {
  const labels = addr.toLowerCase().split('@').pop().split('.');
  const n = labels.length >= 3 && labels.at(-1).length === 2 && ['co', 'com', 'or', 'ac', 'gv', 'net', 'org', 'ne'].includes(labels.at(-2)) ? 3 : 2;
  return labels.slice(-n).join('.');
}

/**
 * MailList: a list with a box for each mail, the text beneath on a click, and a row of buttons
 * below acting on the ones ticked.
 */
/**
 * The action bars on iPad and iPhone: Safari there places a sticky bar inside a group that folds
 * wrongly, and its toolbars change the height seen while scrolling — the bar floated up, mails
 * showing below it. There each bar is pinned to the bottom of what is really seen (the visual
 * viewport), for as long as its list is in view; a spacer of its height keeps the page still.
 * Elsewhere CSS sticky does it.
 */
const PIN_BARS = typeof CSS !== 'undefined' && CSS.supports('-webkit-touch-callout', 'none');
const pinned = new Set();
function pinBars() {
  const vv = window.visualViewport;
  const seenBottom = vv ? vv.offsetTop + vv.height : window.innerHeight;
  for (const list of pinned) {
    const bar = list.actions;
    if (!bar.isConnected || bar.hidden || !bar.offsetParent && !bar.classList.contains('pinned')) {
      list.unpin();
      continue;
    }
    const spot = list.spacer.getBoundingClientRect();
    const box = list.list.getBoundingClientRect();
    const wide = list.spacer.parentElement.getBoundingClientRect(); // as wide as the bar in its place
    const h = bar.offsetHeight;
    // Pinned while the list's top is above the bottom seen and its own place is below it.
    const pin = box.top < seenBottom - h && spot.top + h > seenBottom && box.height > 0;
    if (pin) {
      bar.classList.add('pinned');
      list.spacer.style.height = `${h}px`;
      // Where: at the bottom, by Safari itself — it moves what is fixed to the bottom along with
      // its toolbars; a place worked out here lagged behind them.
      // In the page's own pixels: under a zoom the measured ones are scaled.
      const z = parseFloat(getComputedStyle(document.documentElement).zoom) || 1;
      bar.style.left = `${wide.left / z}px`;
      bar.style.width = `${wide.width / z}px`;
    } else {
      list.unpin();
    }
  }
}
if (PIN_BARS) {
  let queued = false;
  const later = () => { if (!queued) { queued = true; requestAnimationFrame(() => { queued = false; pinBars(); }); } };
  addEventListener('scroll', later, { passive: true });
  addEventListener('resize', later);
  window.visualViewport?.addEventListener('resize', later);
  window.visualViewport?.addEventListener('scroll', later);
  document.addEventListener('toggle', later, true); // a group opened or closed
}

/** Every list on the page: a list ticked by hand is not read anew under someone's hands. */
const mailLists = [];

class MailList {
  constructor(list, actions, buttons, { byDomain = false, picks = [], tabCount = null, page = MailList.PAGE } = {}) {
    mailLists.push(this);
    // page: how many rows are shown at a time, the rest behind "weitere anzeigen".
    this.page = page;
    // tabCount: the counter on the tab that shows this list's size — kept as the list changes,
    // not only when the server has caught up.
    this.tabCount = tabCount;
    // picks: buttons that tick exactly the mails a test picks, e.g. those taken for spam.
    this.picks = picks;
    // byDomain: ticking or unticking a mail does the same to every mail from its sender's domain.
    this.byDomain = byDomain;
    this.list = list;
    this.actions = actions;
    // [{ label, className, run(ids, list, rest) }]: rest are the mails not ticked; a button with
    // `decide` decides on every mail, the ticked one way, the rest the other — so it works with
    // none ticked too.
    this.buttons = buttons;
    // The mails, whether each is ticked, and why it is listed — all of them; only the first few
    // hundred are shown as rows (boxes), the rest behind "weitere anzeigen". Ticks, picks and
    // buttons act on all: a junk folder of ten thousand stays one list, and the page quick.
    this.mails = new Map();
    this.ticks = new Map();
    this.whys = new Map();
    this.boxes = new Map();
    this.more = null;
    // What is learned is what someone changed: the pre-selection as it came, and the mails
    // ticked or unticked by hand (a row, and the mails of its domain that follow it) — not by
    // Alle, Keine or a pick, and not a mail left as it came.
    this.initial = new Map();
    this.touched = new Set();
    if (PIN_BARS && actions) {
      this.spacer = el('div', 'bar-spacer');
      actions.before(this.spacer);
      pinned.add(this);
    }
  }

  unpin() {
    if (!this.spacer) return;
    this.actions.classList.remove('pinned');
    this.actions.style.left = this.actions.style.width = '';
    this.spacer.style.height = '0';
  }

  clear() {
    this.list.replaceChildren();
    this.mails.clear();
    this.ticks.clear();
    this.whys.clear();
    this.boxes.clear();
    this.initial.clear();
    this.touched.clear();
    this.more = null;
    this.renderActions();
  }

  set(mails, { checked = false, empty } = {}) {
    this.fill(mails.map((m) => ({ m, checked })), empty);
  }

  /** Many mails at once: all known, the first rows shown. */
  fill(items, empty) {
    this.clear();
    if (items.length === 0) {
      if (empty) this.list.append(el('li', 'empty', empty));
      return;
    }
    for (const { m, why, checked } of items) this.register(m, why, checked);
    this.showMore(this.page);
    this.renderActions();
  }

  /** One more mail, as the search finds it: shown at once unless rows are held back. */
  add(m, why = '', checked = false) {
    if (this.mails.has(m.id)) return;
    this.list.querySelector('.empty')?.remove();
    this.register(m, why, checked);
    if (!this.more) this.list.append(this.renderRow(m));
    else this.updateMore();
    this.renderActions();
  }

  register(m, why, checked) {
    if (this.mails.has(m.id)) return;
    this.mails.set(m.id, m);
    // Flagged in the mail program: never pre-ticked — ticked only by hand, and even then the
    // filter leaves it where it is when moving to the trash or the junk folder.
    const on = !!checked && !m.flagged;
    this.ticks.set(m.id, on);
    this.initial.set(m.id, on);
    if (why) this.whys.set(m.id, why);
  }

  /** Ticks a mail, its box too if it is shown. */
  tick(id, on) {
    this.ticks.set(id, on);
    const box = this.boxes.get(id);
    if (box) box.checked = on;
  }

  /** Shows the next n mails not shown yet, and the button for the rest. */
  showMore(n) {
    const rows = [];
    for (const [id, m] of this.mails) {
      if (rows.length >= n) break;
      if (!this.boxes.has(id)) rows.push(this.renderRow(m));
    }
    if (this.more) this.more.before(...rows);
    else this.list.append(...rows);
    this.updateMore();
  }

  updateMore() {
    const left = this.mails.size - this.boxes.size;
    if (left <= 0) {
      this.more?.remove();
      this.more = null;
      return;
    }
    const label = T(`weitere ${Math.min(left, this.page).toLocaleString(LOCALE)} anzeigen — noch ${left.toLocaleString(LOCALE)} (Auswahl und Knöpfe gelten für alle)`,
      `show ${Math.min(left, this.page).toLocaleString(LOCALE)} more — ${left.toLocaleString(LOCALE)} left (picks and buttons count for all)`);
    if (!this.more) {
      this.more = el('li', 'more-row');
      this.list.append(this.more);
    }
    this.more.replaceChildren(button(label, 'link more', () => this.showMore(this.page)));
  }

  renderRow(m) {
    const box = el('input');
    box.type = 'checkbox';
    box.checked = !!this.ticks.get(m.id);
    box.setAttribute('aria-label', m.subject);
    box.addEventListener('click', (e) => e.stopPropagation());
    box.addEventListener('change', () => {
      this.tick(m.id, box.checked);
      this.touched.add(m.id);
      if (this.byDomain) {
        const d = senderDomain(m.fromAddr);
        for (const [id, other] of this.mails) {
          if (id !== m.id && senderDomain(other.fromAddr) === d) {
            this.tick(id, box.checked);
            this.touched.add(id);
          }
        }
      }
      this.renderActions();
    });
    this.boxes.set(m.id, box);
    const tags = el('span', 'tags',
      m.flagged ? el('span', 'tag flagged', T('⚑ markiert', '⚑ flagged')) : null,
      isSpam(m) ? el('span', 'tag spam', 'spam') : null,
      m.keep ? Object.assign(el('span', 'tag keep', T('wichtig', 'important')), { title: m.keep }) : null,
      couponTag(m),
      shipmentTag(m),
      m.category && m.category !== 'spam' && m.category !== 'coupon' ? el('span', 'tag', m.category) : null,
      m.unsubscribe ? el('span', 'tag', T('abmeldbar', 'can unsubscribe')) : null,
      m.phish ? el('span', 'tag phish', T('gefälscht?', 'faked?')) : null);
    // The flap opens the mail; a click anywhere else on the row ticks it, as its box does.
    const flap = el('button', 'flap');
    flap.type = 'button';
    flap.title = T('Mail öffnen', 'Open mail');
    flap.setAttribute('aria-label', flap.title);
    flap.setAttribute('aria-expanded', 'false');
    flap.innerHTML = '<svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true"><path d="M6 3.5 10.5 8 6 12.5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>';
    const line = el('div', 'line', box, el('span', 'when', when(m.date)), el('span', 'who', m.from), el('span', 'what', m.subject || T('(kein Betreff)', '(no subject)')), tags, flap);
    line.title = `${m.from} <${m.fromAddr}>`;
    line.addEventListener('click', (e) => {
      if (e.target.closest('.flap') || getSelection().toString()) return;
      box.checked = !box.checked;
      box.dispatchEvent(new Event('change'));
    });
    const li = el('li', m.seen ? 'seen' : '', line);
    const note = this.whys.get(m.id) || phishText(m.phish) || (m.spam && m.spamWhy) || (m.coupon && m.couponWhat) || '';
    // A note is text, or for a big mail its attachments beside it: { clip, text }.
    if (note && typeof note === 'object') {
      const clip = note.clip ? el('span', 'clip', note.clip > 1 ? String(note.clip) : '') : null;
      if (clip) clip.title = T(`${note.clip} Anhang/Anhänge`, `${note.clip} attachment(s)`);
      li.append(el('div', 'why', clip, clip ? ` · ${note.text}` : note.text));
    } else if (note) li.append(el('div', 'why', note));
    let open = null;
    flap.addEventListener('click', () => {
      flap.classList.toggle('open', !open);
      flap.setAttribute('aria-expanded', String(!open));
      flap.title = open ? T('Mail öffnen', 'Open mail') : T('Mail schließen', 'Close mail');
      if (open) {
        open.remove();
        open = null;
        return;
      }
      // The whole mail, as it was written — HTML in a frame that runs nothing and loads nothing
      // from the internet.
      const view = el('iframe', 'mailview');
      view.setAttribute('sandbox', 'allow-popups allow-popups-to-escape-sandbox');
      view.setAttribute('referrerpolicy', 'no-referrer');
      view.title = m.subject || '';
      view.src = `/api/mails/view?id=${encodeURIComponent(m.id)}&lang=${LANG}`;
      // Pictures from the internet only when asked: loading them tells the sender the mail was
      // opened. Scripts and forms stay out either way.
      const note = el('span', 'grow', T('Bilder aus dem Internet werden nicht geladen.', 'Pictures from the internet are not loaded.'));
      const images = button(T('Bilder laden', 'Load pictures'), 'slim', () => {
        view.src = `/api/mails/view?id=${encodeURIComponent(m.id)}&lang=${LANG}&images=1`;
        note.textContent = T('Bilder aus dem Internet geladen.', 'Pictures from the internet loaded.');
        images.remove();
      });
      open = el('div', '', el('div', 'viewbar', note, images), view,
        el('div', 'where', `${m.fromAddr} · ${m.account} / ${m.folder} · ${new Date(m.date).toLocaleString(LOCALE)}`));
      li.append(open);
    });
    return li;
  }

  remove(ids) {
    for (const id of ids) {
      this.boxes.get(id)?.closest('li')?.remove();
      this.boxes.delete(id);
      this.mails.delete(id);
      this.ticks.delete(id);
      this.whys.delete(id);
    }
    if (this.more) this.updateMore();
    this.renderActions();
  }

  ticked() { return [...this.ticks].filter(([, on]) => on).map(([id]) => id); }

  /** The mails ticked or unticked by hand away from how they came: what is learned. */
  changed() { return [...this.touched].filter((id) => this.mails.has(id) && this.ticks.get(id) !== this.initial.get(id)); }

  renderActions() {
    const auto = this.list.closest('details')?.querySelector('summary .count.auto');
    if (auto) auto.textContent = this.mails.size ? `(${this.mails.size})` : '';
    if (this.tabCount) $(this.tabCount).textContent = this.mails.size ? `(${this.mails.size})` : '';
    if (!this.actions) return;
    const n = this.ticked().length;
    this.actions.hidden = this.mails.size === 0;
    // Every list: all, none, then its own picks — the one the ticks are now shown pressed. A pick
    // of its own that would tick all or none is "Alle" or "Keine" again: not shown.
    const some = ({ pick }) => {
      let yes = 0;
      for (const m of this.mails.values()) if (pick(m)) yes++;
      return yes > 0 && yes < this.mails.size;
    };
    const everyPick = [
      { label: T('Alle', 'All'), pick: () => true },
      { label: T('Keine', 'None'), pick: () => false },
      ...this.picks.filter(some),
    ];
    // The pick the ticks are now — as they come, or as picked — shown pressed: it says what is
    // ticked without looking through the list. Ticked otherwise by hand: none pressed.
    const picks = everyPick.map(({ label, pick }) => {
      const b = button(label, '', () => {
        for (const [id, m] of this.mails) this.tick(id, !!pick(m));
        this.renderActions();
      });
      let same = this.mails.size > 0;
      for (const [id, m] of this.mails) {
        if (!!pick(m) !== !!this.ticks.get(id)) { same = false; break; }
      }
      b.classList.toggle('on', same);
      b.setAttribute('aria-pressed', String(same));
      return b;
    });
    const count = el('span', 'note grow', T(`${n.toLocaleString(LOCALE)} von ${this.mails.size.toLocaleString(LOCALE)} ausgewählt`, `${n.toLocaleString(LOCALE)} of ${this.mails.size.toLocaleString(LOCALE)} selected`));
    const buttons = this.buttons.map(({ label, className, run, decide, when }) => {
      const b = button(typeof label === 'function' ? label(n, this.mails.size - n) : label, className || '', async () => {
        const ids = this.ticked();
        const chosen = new Set(ids);
        const rest = [...this.mails.keys()].filter((id) => !chosen.has(id));
        if ((ids.length === 0 && !decide) || this.mails.size === 0 || !sure(b)) return;
        b.disabled = true;
        try {
          await run(ids, this, rest);
        } catch (e) {
          toast(e.message, true);
        } finally {
          b.disabled = false;
        }
      });
      b.disabled = decide ? this.mails.size === 0 : n === 0;
      // when: shown only while what is ticked calls for it.
      if (when) b.hidden = !when(this.ticked().map((id) => this.mails.get(id)).filter(Boolean));
      return b;
    });
    this.actions.replaceChildren(...picks, count, ...buttons);
    if (PIN_BARS) requestAnimationFrame(pinBars);
  }
}
MailList.PAGE = 10; // rows shown at a time, ten more at each press

/** What leaving the lists came to, for the notice: "" if nothing was tried. */
function leftText(u) {
  if (!u || (!u.left && !u.failed)) return '';
  let text = T(` · ${u.left} abgemeldet`, ` · ${u.left} unsubscribed`);
  if (u.failed) text += T(`, ${u.failed} fehlgeschlagen (Protokoll)`, `, ${u.failed} failed (log)`);
  return text;
}

/**
 * Moves the mails to the trash, the newsletters among them unsubscribed from first — unless they
 * are only cleared away (keepLists): parcels arrived, coupons run out.
 */
async function deleteMails(ids, list, keepLists = false) {
  // Under one dialog until moved and the lists read anew; on an error the lists as they really are.
  list.remove(ids);
  let res;
  try {
    res = await act(() => runWork('/api/mails/delete', { ids, keepLists }));
  } catch (e) {
    toast(e.message, true);
    return;
  }
  toast(T(`${res.moved} Mail(s) im Papierkorb`, `${res.moved} mail(s) in the trash`) + leftText(res.unsubscribed), !!res.unsubscribed?.failed);
}

/** Marks the mails as spam (moving them to the junk folder) or not; learned are only those ticked by hand. */
async function markSpam(ids, list, spam) {
  const learn = list.changed();
  const res = await act(() => runWork('/api/mails/spam', { ids, spam, learn }));
  if (spam) list.remove(ids);
  toast((spam ? T(`${res.marked} als Spam markiert`, `${res.marked} marked as spam`) : T(`${res.marked} als kein Spam markiert`, `${res.marked} marked as not spam`)
    + (res.back ? T(`, ${res.back} zurück im Posteingang`, `, ${res.back} back in the inbox`) : '')) + leftText(res.unsubscribed), !!res.unsubscribed?.failed);
}

// Deleting never leaves a list: that is what "Abmelden & löschen" is for.
const deleteButton = { label: T('Löschen', 'Delete'), className: 'danger', run: (ids, list) => deleteMails(ids, list, true) };
const spamButton = { label: T('Spam', 'Spam'), run: (ids, list) => markSpam(ids, list, true) };
// Not spam: marked so, and off the list at once — done with, wherever it was.
const hamButton = { label: T('Kein Spam', 'Not spam'), run: async (ids, list) => { await markSpam(ids, list, false); list.remove(ids); } };

// ── Search: the question, the plan, the matches as they come ──

const results = new MailList($('results'), $('results-actions'), [hamButton, spamButton, deleteButton]);
let asking = null;

const examples = T(
  ['Newsletter älter als 3 Monate löschen', 'Abgelaufene Gutscheine', 'Mails von Banken, die nach Phishing aussehen', 'Warum landen Mails von shop.example im Spam?', 'shop.example immer erlauben', 'Ordner „Alt“ in den Posteingang verschieben und löschen'],
  ['Delete newsletters older than 3 months', 'Expired coupons', 'Mails from banks that look like phishing', 'Why do mails from shop.example end up in spam?', 'Always allow shop.example', 'Move folder "Old" to the inbox and delete it'],
);
for (const text of examples) {
  $('examples').append(button(text, '', () => { $('question').value = text; fitQuestion(); $('question').focus(); }));
}
// The question grows with what is typed, as in a chat — no scrollbar, the box as tall as its text.
// Enter sends it, Shift+Enter makes a new line; the arrow only when there is something to send.
function fitQuestion() {
  const q = $('question');
  q.style.height = 'auto';
  q.style.height = `${q.scrollHeight}px`;
  $('ask-go').disabled = !q.value.trim() || !!asking;
}
$('question').addEventListener('input', fitQuestion);
$('question').addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault();
    $('ask-form').requestSubmit();
  }
});

/** A change asked for in the chat, in words; and why it cannot be, if so. */
function describeProposal(p) {
  const n = (p.count || 0).toLocaleString(LOCALE);
  if (p.kind === 'rule') {
    if (p.problem === 'own_domain') return T(`„${p.rule}“ ist eine eigene Domain — automatisch erwünscht, wenn der Mailserver die Mail als echt bestätigt. Eine Regel dafür lege ich nicht an.`, `"${p.rule}" is an own domain — wanted on its own when the mail server confirms the mail as genuine. I make no rule for it.`);
    if (p.problem) return T(`Daraus kann ich keine Regel machen${p.as === 'forget' ? ' — eine Regel für „' + p.rule + '“ gibt es nicht' : ''}.`, `I cannot make a rule of that${p.as === 'forget' ? ' — there is no rule for "' + p.rule + '"' : ''}.`);
    const now = p.current ? T(` (bisher: ${p.current === 'ham' ? 'immer erwünscht' : 'immer Spam'})`, ` (so far: ${p.current === 'ham' ? 'always wanted' : 'always spam'})`) : '';
    if (p.as === 'forget') return T(`Regel „${p.rule}“ vergessen${now} — ${n} Mail(s) passen dazu; sie verlieren ihre Markierung, die KI entscheidet wieder.`, `Forget the rule "${p.rule}"${now} — ${n} mail(s) fit it; they lose their mark, the AI decides again.`);
    return T(`Regel: „${p.rule}“ ${p.as === 'ham' ? 'immer erwünscht' : 'immer Spam'}${now} — gilt sofort für ${n} Mail(s).`, `Rule: "${p.rule}" ${p.as === 'ham' ? 'always wanted' : 'always spam'}${now} — applies at once to ${n} mail(s).`);
  }
  const where = p.account ? T(` im Postfach ${p.account}`, ` in the mailbox ${p.account}`) : '';
  switch (p.problem) {
    case 'not_found': return T(`Einen Ordner „${p.folder}“ finde ich nicht.`, `I find no folder "${p.folder}".`);
    case 'ambiguous': return T(`„${p.folder}“ gibt es in mehreren Postfächern — bitte das Postfach dazu sagen.`, `"${p.folder}" is in several mailboxes — please name the mailbox.`);
    case 'protected': return T(`„${p.folder}“${where} lösche ich nicht: Posteingang, Papierkorb und Spam-Ordner bleiben.`, `I do not delete "${p.folder}"${where}: inbox, trash and junk folder stay.`);
    case 'not_empty': return T(`„${p.folder}“${where} enthält noch ${n} Mail(s) — soll ich sie erst verschieben? Z. B.: „Verschiebe die Mails aus ${p.folder} in den Posteingang und lösche den Ordner“.`, `"${p.folder}"${where} still holds ${n} mail(s) — move them first? E.g.: "Move the mails of ${p.folder} to the inbox and delete the folder".`);
    case 'no_target': return T(`Den Zielordner „${p.target}“ gibt es${where} nicht.`, `There is no target folder "${p.target}"${where}.`);
  }
  if (p.op === 'delete') return T(`Ordner „${p.folder}“${where} löschen — er ist leer.`, `Delete the folder "${p.folder}"${where} — it is empty.`);
  const move = T(`Alle ${n} Mail(s) aus „${p.folder}“${where} nach „${p.target}“ verschieben`, `Move all ${n} mail(s) of "${p.folder}"${where} to "${p.target}"`);
  return p.op === 'move_all_delete' ? move + T(', dann den Ordner löschen.', ', then delete the folder.') : move + '.';
}

/** Shows a proposal with its button: done only after "Sicher?". */
function showProposal(p) {
  const box = el('div', 'proposal', el('p', '', describeProposal(p)));
  if (!p.problem) {
    const go = button(T('Ausführen', 'Do it'), 'danger', async (b) => {
      if (!sure(b)) return;
      b.disabled = true;
      try {
        // The change, its long part if it has one, and the lists read anew: one dialog.
        const res = await act(async () => {
          const r = await api('POST', '/api/assist/do', p);
          return r.work ? { folder: true, ...(await waitWork(r.work)) } : r;
        });
        if (res.folder) {
          toast(T(`Erledigt${res.moved ? ` — ${res.moved} Mail(s) verschoben` : ''}${res.deleted ? ', Ordner gelöscht' : ''}`, `Done${res.moved ? ` — ${res.moved} mail(s) moved` : ''}${res.deleted ? ', folder deleted' : ''}`));
        } else {
          toast(T(`Erledigt — ${res.marked} Mail(s) neu markiert`, `Done — ${res.marked} mail(s) marked anew`));
        }
        box.replaceChildren(el('p', '', '✓ ' + describeProposal(p)));
      } catch (e) {
        toast(e.message, true);
        b.disabled = false;
      }
    });
    box.append(el('div', 'actions', go));
  }
  $('plan').replaceChildren(box);
  $('plan').hidden = false;
}

function describePlan(p) {
  const action = { list: T('Anzeigen', 'Show'), delete: T('Löschen', 'Delete'), spam: T('Als Spam markieren', 'Mark as spam') }[p.action] || p.action;
  return el('div', '', el('span', 'what', `${action}: `), p.summary);
}

$('ask-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const question = $('question').value.trim();
  if (!question || asking) return;
  results.clear();
  $('plan').hidden = true;
  $('progress').hidden = true;
  $('ask-note').textContent = T('Die KI überlegt …', 'The AI is thinking …');
  $('ask-go').disabled = true;
  $('ask-go').hidden = true;
  $('ask-stop').hidden = false;
  asking = new AbortController();
  let plan = null;
  let matched = 0;
  try {
    const res = await fetch('/api/query', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Lang': LANG },
      body: JSON.stringify({ question, account: account() }),
      signal: asking.signal,
    });
    if (res.status === 401) location.href = '/login';
    if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || `HTTP ${res.status}`);
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buffered = '';
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buffered += decoder.decode(value, { stream: true });
      const lines = buffered.split('\n');
      buffered = lines.pop();
      for (const line of lines) {
        if (!line.trim()) continue;
        const ev = JSON.parse(line);
        if (ev.type === 'plan') {
          plan = ev.plan;
          $('plan').replaceChildren(describePlan(plan));
          $('plan').hidden = false;
        } else if (ev.type === 'answer') {
          // A question about the filter itself: its answer, read from its data — nothing changed.
          $('plan').replaceChildren(el('div', 'answer', ev.text));
          $('plan').hidden = false;
          $('ask-note').textContent = T('Antwort aus den Daten des Filters — nichts geändert', 'Answered from the filter\'s data — nothing changed');
        } else if (ev.type === 'proposal') {
          showProposal(ev.proposal);
          $('ask-note').textContent = ev.proposal.problem ? '' : T('Vorschlag — erst „Ausführen“ ändert etwas', 'A proposal — only "Do it" changes anything');
        } else if (ev.type === 'progress') {
          $('progress').hidden = false;
          $('progress').firstElementChild.style.width = `${ev.total ? (100 * ev.done) / ev.total : 100}%`;
          $('ask-note').textContent = T(`${ev.done} von ${ev.total} Mails gelesen, ${matched} gefunden`, `${ev.done} of ${ev.total} mails read, ${matched} found`);
        } else if (ev.type === 'match' && account() && ev.mail.account !== account()) {
          // Not of the mailbox worked on: the server asked for it only, but to be sure.
        } else if (ev.type === 'match') {
          matched++;
          // Asked to delete or mark: everything found ticked, to be looked through.
          results.add(ev.mail, ev.why, plan && plan.action !== 'list');
        } else if (ev.type === 'done') {
          $('progress').hidden = true;
          const n = ev.matches ?? 0;
          let note = T(`${n} gefunden`, `${n} found`);
          if (ev.capped) note += T(' — nur die neuesten 1500 Mails gelesen, bitte enger fragen', ' — only the newest 1500 mails read, please narrow it down');
          $('ask-note').textContent = note;
          if (n === 0) {
            const since = ev.readSince ? T(` Eingelesen sind nur Mails seit ${day(ev.readSince)} — weiter zurück unter Einstellungen → Tage zurück.`, ` Only mails since ${day(ev.readSince)} are read — further back under Settings → Days back.`) : '';
            results.list.append(el('li', 'empty', T('Nichts gefunden.', 'Nothing found.') + since));
          } else if (ev.readSince) {
            $('ask-note').textContent += T(` — nur Mails seit ${day(ev.readSince)} eingelesen`, ` — only mails since ${day(ev.readSince)} read`);
          }
        } else if (ev.type === 'error') {
          throw new Error(ev.error);
        }
      }
    }
  } catch (err) {
    if (err.name !== 'AbortError') {
      $('ask-note').textContent = '';
      toast(err.message, true);
    } else {
      $('ask-note').textContent = T('abgebrochen', 'stopped');
    }
  } finally {
    asking = null;
    $('ask-stop').hidden = true;
    $('ask-go').hidden = false;
    fitQuestion();
    $('progress').hidden = true;
  }
});
$('ask-stop').addEventListener('click', () => asking?.abort());
$('sort-now').addEventListener('click', async () => {
  if (!sure($('sort-now'))) return;
  try {
    await api('POST', '/api/sort');
    setTimeout(refreshStatus, 500);
  } catch (e) { toast(e.message, true); }
});

// ── Spam and coupons ──

/**
 * One decision for a whole list: the ticked as spam, the rest as not — or the other way round
 * (inverse) for mails in the junk folder, where ticked means back to the inbox.
 */
async function decideSpam(spamIds, hamIds, list) {
  // Learned: only the ticks changed by hand; the rest is done as it came, not learned.
  const learn = list.changed();
  // Off the list at once: decided is decided; the mailbox catches up behind.
  list.remove([...spamIds, ...hamIds]);
  let text = '';
  let failed = false;
  try {
    // Both steps, and the lists read anew, under one dialog: its text and bar change, it does
    // not close between.
    await act(async () => {
      if (hamIds.length) {
        const res = await runWork('/api/mails/spam', { ids: hamIds, spam: false, learn });
        text += T(`${res.marked} kein Spam`, `${res.marked} not spam`)
          + (res.back ? T(`, ${res.back} zurück im Posteingang`, `, ${res.back} back in the inbox`) : '');
      }
      if (spamIds.length) {
        const res = await runWork('/api/mails/spam', { ids: spamIds, spam: true, learn });
        text += (text ? ' · ' : '') + T(`${res.marked} Spam`, `${res.marked} spam`) + leftText(res.unsubscribed);
        failed = !!res.unsubscribed?.failed;
      }
    });
    toast(text, failed);
  } catch (e) {
    toast(e.message, true); // the lists read anew already: as they really are
  }
}
// The junk folder: one list, picked by what the AI thinks; only what is ticked moves — to the
// inbox, marked as not spam (learned, if ticked by hand) — or to the trash.
const junkList = new MailList($('junk-list'), $('junk-actions'), [
  { label: T('In den Posteingang', 'To the inbox'), run: (ids, list) => decideSpam([], ids, list) },
  // Out of the junk folder into the trash: nothing learned, no list left — a reply to spam,
  // even an unsubscribing one, tells its sender the address is read.
  { label: T('Löschen', 'Delete'), className: 'danger', run: (ids, list) => deleteMails(ids, list, true) },
], {
  byDomain: true,
  picks: [
    { label: T('Spam', 'Spam'), pick: (m) => isSpam(m) },
    { label: T('Kein Spam', 'No spam'), pick: (m) => m.classified && !isSpam(m) },
  ],
});
const spamList = new MailList($('spam-list'), $('spam-actions'), [{
  decide: true,
  className: 'danger',
  label: (n, rest) => T(`${n} in den Spam-Ordner, ${rest} kein Spam`, `${n} to the junk folder, ${rest} not spam`),
  run: (ids, list, rest) => decideSpam(ids, rest, list),
}], { byDomain: true, tabCount: 'spam-count' });
loaders.spam = async () => {
  try {
    const junk = mine((await api('GET', '/api/junk')).mails);
    junkList.fill(junk.map((m) => {
      const ok = m.classified && !isSpam(m);
      // The AI says spam, but its sender was taught as not spam: said so, to look at.
      const torn = ok && m.spam && m.marked === 'ham';
      const why = torn ? T(`KI: Spam (${m.spamWhy || '?'}) — aber Absender als kein Spam gelernt`, `AI: spam (${m.spamWhy || '?'}) — but the sender was taught as not spam`)
        : ok ? T('KI: kein Spam', 'AI: not spam') : (m.classified ? '' : T('noch nicht sortiert', 'not sorted yet'));
      return { m, why, checked: ok };
    }), T('Nichts — oder der Spam-Ordner wird nicht mitgelesen.', 'Nothing — or the junk folder is not read.'));
    const mails = mine((await api('GET', '/api/spam')).mails);
    spamList.set(mails, { checked: true, empty: T('Kein Spam im Posteingang.', 'No spam in the inbox.') });
  } catch (e) { toast(e.message, true); }
};

const clearButton = { label: T('Löschen', 'Delete'), className: 'danger', run: (ids, list) => deleteMails(ids, list, true) };
// What comes ticked, as the server says (m.tick), as a pick of its own.
const ticked = (label) => ({ label, pick: (m) => !!m.tick });
// Unsubscribe & delete: there as soon as a mail ticked can be left in one click.
const leaveButton = {
  label: T('Abmelden & löschen', 'Unsubscribe & delete'),
  run: (ids, list) => deleteMails(ids, list, false),
  when: (mails) => mails.some((m) => m.unsubscribe),
};
const couponList = new MailList($('coupon-list'), $('coupon-actions'), [leaveButton, clearButton], { picks: [ticked(T('Abgelaufene & alte', 'Expired & old'))] });

const shipmentList = new MailList($('shipment-list'), $('shipment-actions'), [leaveButton, clearButton], { picks: [ticked(T('Erledigte', 'Done with'))] });
loaders.shipments = async () => {
  try {
    const res = await api('GET', '/api/shipments');
    const mails = mine(res.mails);
    // Erledigte only while something waits for a hand: with both automatics on, it all goes on
    // its own — said above the list instead.
    shipmentList.picks = res.auto ? [] : [ticked(T('Erledigte', 'Done with'))];
    $('shipment-auto').hidden = !res.auto;
    // Ticked as the server says: once older than the months set, all but proofs of posting.
    shipmentList.fill(mails.map((m) => {
      const what = [m.shipmentWhat, m.shipmentRef].filter(Boolean).join(' · ');
      // Of a parcel, the mails before its newest: done with.
      const note = m.done ? T('erledigt — eine neuere Mail dieser Sendung ist da', 'done with — a newer mail of this parcel is there')
        : m.arrived && m.shipment !== 'delivered' ? T('angekommen', 'arrived') : '';
      return { m, why: note ? `${what} — ${note}` : what, checked: m.tick };
    }), T('Keine Sendungen gefunden.', 'No parcels found.'));
  } catch (e) { toast(e.message, true); }
};
const bulkList = new MailList($('bulk-list'), $('bulk-actions'), [leaveButton, clearButton], { byDomain: true, picks: [ticked(T('Alte', 'Old'))] });
// Automails: coupons, parcels and the rest, three lists on one tab.
loaders.bulk = async () => {
  await Promise.all([loaders.coupons(), loaders.shipments(), loaders.more(),
    api('GET', '/api/learned').then(showLeft).catch((e) => toast(e.message, true))]);
  refreshCounts();
};
loaders.more = async () => {
  try {
    const mails = mine((await api('GET', '/api/bulk')).mails);
    bulkList.fill(mails.map((m) => ({ m, checked: m.tick })), T('Keine Automails.', 'No automails.'));
  } catch (e) { toast(e.message, true); }
};
loaders.coupons = async () => {
  try {
    const mails = mine((await api('GET', '/api/coupons')).mails);
    couponList.fill(mails.map((m) => ({ m, why: m.couponWhat, checked: m.tick })), T('Keine Gutscheine gefunden.', 'No coupons found.'));
  } catch (e) { toast(e.message, true); }
};

async function refreshCounts() {
  try {
    const [spam, coupons, parcels, more] = (await Promise.all([api('GET', '/api/spam'), api('GET', '/api/coupons'), api('GET', '/api/shipments'), api('GET', '/api/bulk')]))
      .map((r) => mine(r.mails));
    // Counts only, short: a tab's name and its number stay on one line. Automails: those ticked,
    // ready to go — all of them would be a long number; each list's own beside its heading.
    const ticked = (mails) => mails.filter((m) => m.tick).length;
    const show = (id, n) => { $(id).textContent = n ? `(${n})` : ''; };
    show('spam-count', spam.length);
    show('coupon-count', ticked(coupons));
    show('shipment-count', ticked(parcels));
    show('more-count', ticked(more));
    show('bulk-count', ticked(coupons) + ticked(parcels) + ticked(more));
  } catch { /* shown where it matters */ }
}

// ── Learned ──

loaders.learned = async () => {
  try {
    const l = await api('GET', '/api/learned');
    const forget = async (body) => { await api('POST', '/api/learned/forget', body); loaders.learned(); };
    // One's own domains, from the mailboxes: wanted when signed by them — not to be forgotten
    // here, they follow the settings.
    const own = l.own || [];
    $('own').hidden = own.length === 0;
    $('own').replaceChildren(el('strong', '', T('Eigene Domains: ', 'Own domains: ')),
      ...own.flatMap((d, i) => [el('span', 'sender is-ham', '@' + d, el('span', 'mark', '✓')), i < own.length - 1 ? ', ' : '']),
      el('span', 'muted', T(' — automatisch, immer erwünscht, wenn der Mailserver sie als echt bestätigt (DKIM)', ' — automatic, always wanted when the mail server confirms them genuine (DKIM)')));
    const senders = Object.entries(l.senders || {});
    // Two groups, spam first, each in alphabetical order; compact, one after the other: the
    // address, a red ✗ for spam, a green ✓ for not spam. A click forgets it — after "Sicher?", as
    // everywhere.
    const chip = ([addr, kind], comma) => {
      const sign = kind === 'spam' ? '✗' : '✓';
      const mark = el('span', 'mark', sign);
      const b = el('button', `sender ${kind === 'spam' ? 'is-spam' : 'is-ham'}`, addr, mark, comma ? el('span', 'comma', ',') : null);
      b.type = 'button';
      b.title = `${kind === 'spam' ? 'Spam' : T('kein Spam', 'not spam')} — ${T('klicken zum Vergessen', 'click to forget')}`;
      // Asked in place: its ✗ or ✓ a blinking "?" for a moment; a second click forgets it.
      let armed = null;
      b.addEventListener('click', () => {
        if (armed) {
          clearTimeout(armed);
          armed = null;
          forget({ sender: addr });
          return;
        }
        mark.textContent = '?';
        b.classList.add('asking');
        armed = setTimeout(() => { armed = null; mark.textContent = sign; b.classList.remove('asking'); }, 4000);
      });
      return b;
    };
    const group = (kind, title) => {
      const list = senders.filter(([, k]) => k === kind).map(([a]) => a)
        .sort((a, b) => a.replace(/^@/, '').localeCompare(b.replace(/^@/, ''), LOCALE, { sensitivity: 'base' }));
      if (list.length === 0) return null;
      // The comma is part of its sender: a line never starts with one, nor is it left behind. The
      // first ten only, as in the other lists; ten more at each "weitere zeigen".
      const p = el('p', 'senders');
      const show = (n) => {
        const shown = list.slice(0, n);
        const chips = shown.flatMap((a, i) => [chip([a, kind], i < shown.length - 1), ' ']);
        const left = list.length - n;
        const more = left > 0 ? button(T(`… weitere ${Math.min(left, SHORT)} zeigen — noch ${left}`, `… show ${Math.min(left, SHORT)} more — ${left} left`), 'link more', () => show(n + SHORT)) : null;
        p.replaceChildren(el('strong', '', `${title} (${list.length}): `), ...chips, ...(more ? [more] : []));
      };
      show(SHORT);
      return p;
    };
    const groups = [group('spam', 'Spam'), group('ham', T('Kein Spam', 'Not spam'))].filter(Boolean);
    $('senders').replaceChildren(...groups);
    if (senders.length === 0) $('senders').textContent = T('Noch nichts gelernt: Mails als Spam oder kein Spam markieren.', 'Nothing learned yet: mark mails as spam or not spam.');
    const examples = (list) => list.slice().reverse().map((e) => el('li', '',
      el('span', 'grow', `${e.from} — ${e.subject}`),
      removeX(T('Vergessen', 'Forget'), () => forget({ from: e.from, subject: e.subject }))));
    shortList($('ex-spam'), examples(l.spam));
    shortList($('ex-ham'), examples(l.ham));
    showLeft(l);
  } catch (e) { toast(e.message, true); }
};

async function addRule(spam) {
  const text = $('rule-text').value.trim();
  if (!text) { $('rule-text').focus(); return; }
  try {
    const res = await api('POST', '/api/learned/rule', { text, spam });
    $('rule-text').value = '';
    toast(T(`Gelernt: „${text}“ ${spam ? 'immer Spam' : 'immer erwünscht'} — ${res.marked} Mail(s)`, `Learned: "${text}" ${spam ? 'always spam' : 'always wanted'} — ${res.marked} mail(s)`));
    loaders.learned();
    refreshCounts();
  } catch (e) { toast(e.message, true); }
}
$('rule-form').addEventListener('submit', (e) => { e.preventDefault(); addRule(false); });
$('rule-spam').addEventListener('click', (e) => { if (sure(e.currentTarget)) addRule(true); });

/**
 * Leaving a list that failed: "fehlgeschlagen" and why in a word or two — the whole message, with
 * its long link, only on hovering or a tap: as a tag it pushed the sender into a column a letter
 * wide.
 */
function failedTag(error) {
  const why = /HTTP (\d{3})/.exec(error)?.[0]
    || (/no such host|lookup/i.test(error) ? T('Server unbekannt', 'unknown server')
      : /timeout|deadline/i.test(error) ? T('keine Antwort', 'no answer')
        : /not on the internet/i.test(error) ? T('nicht im Internet', 'not on the internet')
          : /certificate|tls|x509/i.test(error) ? T('Zertifikat', 'certificate') : '');
  const tag = el('span', 'tag spam', T('fehlgeschlagen', 'failed') + (why ? ` · ${why}` : ''));
  tag.title = error;
  tag.addEventListener('click', () => toast(error, true));
  return tag;
}

/** The lists left, or tried to: on the Automails tab, the newest first. */
function showLeft(l) {
  const left = (l.unsubscribed || []).slice().reverse();
  const count = $('left').closest('details')?.querySelector('summary .count.auto');
  if (count) count.textContent = left.length ? `(${left.length})` : '';
  shortList($('left'), left.map((u) => el('li', '',
    el('span', 'when', when(u.at)), el('span', 'grow', u.from && u.from !== u.addr ? `${u.from} <${u.addr}>` : u.addr),
    u.error ? failedTag(u.error) : el('span', 'tag', T('abgemeldet', 'unsubscribed')))));
  if (left.length === 0) $('left').append(el('li', 'empty', T('Noch nichts: Newsletter löschen oder als Spam markieren meldet sie ab, wo sie es mit einem Klick erlauben.', 'Nothing yet: deleting a newsletter or marking it as spam unsubscribes from it, where it allows that in one click.')));
}

/** A list of the latest, ten at a time — the newest first already; kept are only the latest so many, so not all there ever were. */
const SHORT = 10;
function shortList(ul, items) { pagedList(ul, items); }

// ── Aufräumen: the loudest senders, the biggest mails, the history ──

/** A size in bytes, short: 12,3 MB. */
function size(bytes) {
  if (bytes >= 1e9) return `${(bytes / 1e9).toLocaleString(LOCALE, { maximumFractionDigits: 1 })} GB`;
  if (bytes >= 1e6) return `${(bytes / 1e6).toLocaleString(LOCALE, { maximumFractionDigits: 1 })} MB`;
  return `${Math.max(1, Math.round(bytes / 1e3)).toLocaleString(LOCALE)} KB`;
}

/** A list shown ten at a time, ten more behind each "weitere anzeigen". */
const STEP = 10;
function pagedList(ul, items, shown = STEP) {
  ul.replaceChildren(...items.slice(0, shown));
  const left = items.length - shown;
  if (left <= 0) return;
  const n = Math.min(left, STEP);
  ul.append(el('li', 'more-row', button(T(`weitere ${n} anzeigen — noch ${left}`, `show ${n} more — ${left} left`), 'link more',
    () => pagedList(ul, items, shown + STEP))));
}

const picked = () => (account() ? `?account=${encodeURIComponent(account())}` : '');

loaders.cleanup = async () => {
  await Promise.all([loaders.loud(), loaders.big()]);
};

loaders.loud = async () => {
  try {
    const { senders } = await api('GET', `/api/senders${picked()}`);
    const rows = senders.map((s) => {
      const who = s.name && s.name.toLowerCase() !== s.key.replace(/^@/, '') ? `${s.name} · ${s.key}` : s.key;
      const mails = T(s.count === 1 ? '1 Mail' : `${s.count.toLocaleString(LOCALE)} Mails`, s.count === 1 ? '1 mail' : `${s.count.toLocaleString(LOCALE)} mails`);
      const facts = T(`${mails} · ${s.unread.toLocaleString(LOCALE)} ungelesen · ${size(s.bytes)} · zuletzt ${when(s.latest)}`,
        `${mails} · ${s.unread.toLocaleString(LOCALE)} unread · ${size(s.bytes)} · last ${when(s.latest)}`);
      const clear = async () => {
        try {
          const res = await act(() => runWork('/api/mails/delete', { ids: s.ids, keepLists: true }));
          toast(T(`${res.moved} Mail(s) von ${who} im Papierkorb`, `${res.moved} mail(s) of ${who} in the trash`));
        } catch (e) { toast(e.message, true); }
      };
      // Each after "Sicher?", as everywhere.
      const sureButton = (label, cls, run) => button(label, cls, (b) => { if (sure(b)) run(); });
      const buttons = [];
      // No "Abmelden" here: which lists it would leave cannot be seen from a sender's row.
      buttons.push(sureButton(T('Alle löschen', 'Delete all'), '', clear));
      // No "Immer Spam" here either: a rule for a whole sender wants a look at its mails first.
      const taught = s.taught ? el('span', `tag ${s.taught === 'spam' ? 'spam' : 'coupon'}`, s.taught === 'spam' ? T('immer Spam', 'always spam') : T('immer erwünscht', 'always wanted')) : null;
      return el('li', 'sender-row', el('span', 'count-big', s.count.toLocaleString(LOCALE)),
        el('div', 'grow', el('div', 'who', who, taught ? ' ' : '', taught), el('div', 'note', facts)),
        el('div', 'row-actions', ...buttons));
    });
    pagedList($('loud'), rows);
    if (rows.length === 0) $('loud').append(el('li', 'empty', T('Noch keine Mails gelesen.', 'No mail read yet.')));
  } catch (e) { toast(e.message, true); }
};

/** Takes the attachments out of the mails ticked: each kept without them, the old one in the trash. */
const stripButton = {
  label: T('Anhänge löschen', 'Delete attachments'),
  className: 'danger',
  run: async (ids) => {
    try {
      const res = await act(() => runWork('/api/mails/strip', { ids }));
      const notes = [];
      if (res.none) notes.push(T(`${res.none} ohne Anhänge`, `${res.none} without attachments`));
      if (res.signed) notes.push(T(`${res.signed} signiert oder verschlüsselt, nicht angefasst`, `${res.signed} signed or encrypted, left as they are`));
      if (res.flagged) notes.push(T(`${res.flagged} markiert ⚑, nicht angefasst`, `${res.flagged} flagged ⚑, left as they are`));
      toast(T(`Anhänge aus ${res.done} Mail(s) gelöscht — ${size(res.freed)} frei, sobald der Papierkorb geleert ist`,
        `Attachments deleted from ${res.done} mail(s) — ${size(res.freed)} freed once the trash is emptied`) + (notes.length ? ` (${notes.join(', ')})` : ''));
    } catch (e) { toast(e.message, true); }
  },
};
const bigList = new MailList($('big-list'), $('big-actions'), [stripButton, clearButton]);
loaders.big = async () => {
  try {
    const { mails, total } = await api('GET', `/api/big${picked()}`);
    $('big-total').textContent = T(`Alle gelesenen Mails zusammen: ${size(total)}.`, `All mail read together: ${size(total)}.`);
    // A paperclip for a mail with files attached — what Anhänge entfernen would take out.
    bigList.fill(mails.map((m) => ({ m, why: { clip: m.attachments || 0, text: `${size(m.size)} · ${m.folder}` } })), T('Noch keine Größen gelesen — sie kommen mit dem nächsten Abruf.', 'No sizes read yet — they come with the next fetch.'));
  } catch (e) { toast(e.message, true); }
};

/** Why a move was made, in words. */
function whyText(why) {
  return {
    'taught-spam': T('Absender als Spam gelernt', 'sender taught as spam'),
    'taught-ham': T('Absender als erwünscht gelernt', 'sender taught as wanted'),
    coupons: T('abgelaufene Gutscheine', 'expired coupons'),
    automails: T('alte Automails', 'old automails'),
    parcels: T('Sendung — eine neuere Mail ist da', 'parcel — a newer mail is there'),
    codes: T('Code — gelesen und eine Stunde alt', 'code — read and an hour old'),
    'ai-spam': T('von der KI als Spam erkannt', 'taken for spam by the AI'),
    phish: T('gefälschter Absender', 'faked sender'),
    delete: T('gelöscht', 'deleted'),
    spam: T('als Spam markiert', 'marked as spam'),
    ham: T('als kein Spam markiert', 'marked as not spam'),
    attachments: T('Anhänge gelöscht — das Original', 'attachments deleted — the original'),
  }[why] || why;
}

loaders.history = async () => {
  try {
    const { moves } = await api('GET', `/api/history${picked()}`);
    const where = { trash: T('Papierkorb', 'trash'), junk: T('Spam-Ordner', 'junk folder'), inbox: T('Posteingang', 'inbox') };
    const rows = moves.map((mv) => {
      const what = T(`${mv.count.toLocaleString(LOCALE)} Mail(s) → ${where[mv.kind] || mv.to}`, `${mv.count.toLocaleString(LOCALE)} mail(s) → ${where[mv.kind] || mv.to}`);
      const how = `${whyText(mv.why)} · ${mv.auto ? T('von selbst', 'on its own') : T('per Knopf', 'at a press')} · ${mv.account}/${mv.from}`;
      const sample = mv.sample.map((m) => `${m.from}: ${m.subject || T('(kein Betreff)', '(no subject)')}`).join(' · ') + (mv.count > mv.sample.length ? T(` · und ${mv.count - mv.sample.length} weitere`, ` · and ${mv.count - mv.sample.length} more`) : '');
      let side;
      if (mv.undone) {
        side = el('span', 'tag', mv.notFound ? T(`zurückgeholt: ${mv.back}, ${mv.notFound} nicht mehr da`, `brought back: ${mv.back}, ${mv.notFound} gone`) : T('zurückgeholt', 'brought back'));
      } else {
        side = button(T('Rückgängig', 'Undo'), '', async (b) => {
          if (!sure(b)) return;
          try {
            const res = await act(() => runWork('/api/history/undo', { id: String(mv.id) }));
            toast(res.notFound ? T(`${res.back} zurückgeholt, ${res.notFound} nicht mehr gefunden`, `${res.back} brought back, ${res.notFound} not found any more`) : T(`${res.back} Mail(s) zurückgeholt`, `${res.back} mail(s) brought back`), !!res.notFound);
          } catch (e) { toast(e.message, true); }
          loaders.history();
        });
      }
      return el('li', mv.undone ? 'undone' : '', el('span', 'when', when(mv.at)),
        el('div', 'grow', el('div', 'who', what), el('div', 'note', how), el('div', 'note sample', sample)), side);
    });
    pagedList($('history'), rows);
    if (rows.length === 0) $('history').append(el('li', 'empty', T('Noch nichts verschoben.', 'Nothing moved yet.')));
  } catch (e) { toast(e.message, true); }
};

// ── Log ──

loaders.log = async () => {
  try {
    const { lines } = await api('GET', '/api/log');
    $('log').textContent = lines.join('\n') || T('(noch leer)', '(empty so far)');
    $('log').scrollTop = $('log').scrollHeight;
    $('clear-log').disabled = lines.length === 0;
  } catch (e) { toast(e.message, true); }
};
// Empties the log, on disk too — after "Sicher?".
$('clear-log').addEventListener('click', async () => {
  if (!sure($('clear-log'))) return;
  try {
    await api('DELETE', '/api/log');
    loaders.log();
  } catch (e) { toast(e.message, true); }
});
$('sync-now').addEventListener('click', async () => {
  try {
    await api('POST', '/api/sync');
    setTimeout(refreshStatus, 800);
  } catch (e) { toast(e.message, true); }
});
// Stops the run under way: between mailboxes, and before the AI's next portion — the sorting
// on the KI tab too, which runs in it.
async function stopRun() {
  try {
    await api('POST', '/api/stop');
    setTimeout(refreshStatus, 800);
  } catch (e) { toast(e.message, true); }
}
$('stop-run').addEventListener('click', stopRun);
$('sort-stop').addEventListener('click', stopRun);

// ── Settings ──

let settings = null;

function accountCard(a = { name: '', host: '', port: 993, user: '', folders: ['INBOX'], trash: '', junk: '' }) {
  const field = (label, value, type = 'text', attrs = {}) => {
    const input = el('input');
    input.type = type;
    input.value = value ?? '';
    Object.assign(input, attrs);
    return { label: el('label', '', label, input), input };
  };
  const name = field(T('Name', 'Name'), a.name);
  const host = field(T('Server (IMAP)', 'Server (IMAP)'), a.host, 'text', { placeholder: 'imap.mail.me.com' });
  const port = field('Port', a.port || 993, 'number');
  const user = field(T('Benutzer', 'User'), a.user, 'text', { autocomplete: 'off' });
  const pass = field(T('Passwort', 'Password'), '', 'password', { autocomplete: 'new-password', placeholder: a.hasPassword ? T('gespeichert', 'saved') : '' });
  const folders = field(T('Ordner (durch Komma getrennt)', 'Folders (comma separated)'), (a.folders || []).join(', '));
  const trash = field(T('Papierkorb', 'Trash'), a.trash, 'text', { placeholder: T('automatisch', 'automatic') });
  const junk = field(T('Spam-Ordner', 'Junk folder'), a.junk, 'text', { placeholder: T('automatisch', 'automatic') });
  folders.label.classList.add('span');
  // The weekly review to this mailbox's address: only once a sender address for it is set.
  const reviewBox = el('input', 'review-box');
  reviewBox.type = 'checkbox';
  reviewBox.checked = a.review !== false;
  const review = el('label', 'check review', reviewBox, T('Wochenrückblick senden', 'Send weekly review'));
  const digestBox = el('input', 'review-box');
  digestBox.type = 'checkbox';
  digestBox.checked = a.digest !== false;
  const digest = el('label', 'check review', digestBox, T('Täglichen Überblick senden', 'Send daily digest'));
  user.input.addEventListener('input', reviewAllowed);
  const picks = el('div', 'folder-picks span');
  const status = el('p', 'note span');
  const card = el('div', 'account');
  const value = () => ({
    name: name.input.value.trim(), was: a.was || '', host: host.input.value.trim(), port: Number(port.input.value) || 993,
    user: user.input.value.trim(), password: pass.input.value,
    folders: folders.input.value.split(',').map((f) => f.trim()).filter(Boolean),
    trash: trash.input.value.trim(), junk: junk.input.value.trim(), review: reviewBox.checked, digest: digestBox.checked,
  });
  card.value = value;
  // The folders listed, by name: how to set the number shown beside one.
  const recount = new Map();
  // Only checks the login and lists the folders: mail is read once the settings are saved.
  const load = button(T('Verbinden', 'Connect'), '', async (b) => {
    b.disabled = true;
    status.textContent = T('verbinde …', 'connecting …');
    status.classList.remove('error');
    try {
      const res = await api('POST', '/api/accounts/folders', value());
      const chosen = new Set(value().folders);
      recount.clear();
      picks.replaceChildren(...res.folders.map((f) => {
        const box = el('input');
        box.type = 'checkbox';
        box.checked = chosen.has(f.name);
        box.addEventListener('change', () => {
          const now = new Set(value().folders);
          if (box.checked) now.add(f.name); else now.delete(f.name);
          folders.input.value = [...now].join(', ');
        });
        // Each folder with how many mails it holds, as the server counts them — the trash's set
        // anew once it is emptied below.
        const counted = (n) => n >= 0 ? ` (${n.toLocaleString(LOCALE)})` : '';
        // What it is used as, unless its name says so already ("Spam" is the junk folder).
        const said = (w) => f.name.toLowerCase().includes(w);
        const kind = f.trash && !said('papierkorb') && !said('trash') ? T(' · Papierkorb', ' · trash')
          : f.junk && !said('spam') && !said('junk') ? T(' · Spam-Ordner', ' · junk folder') : '';
        const text = el('span', '', f.name + counted(f.count) + kind);
        recount.set(f.name, (n) => { text.textContent = f.name + counted(n) + kind; });
        return el('label', 'check', box, text);
      }));
      // How full the mailbox is, where the server says it.
      const q = res.quota;
      const full = q ? Math.round((q.used / q.limit) * 100) : 0;
      const quota = q ? T(` Belegt: ${size(q.used)} von ${size(q.limit)} (${full} %).`, ` In use: ${size(q.used)} of ${size(q.limit)} (${full} %).`) : '';
      status.textContent = T(`Verbunden — Papierkorb: ${res.trash || '?'}, Spam: ${res.junk || '?'}.`, `Connected — trash: ${res.trash || '?'}, junk: ${res.junk || '?'}.`) + quota;
      // Connecting changes nothing: unsaved only once a folder is ticked or unticked (its change
      // bubbles to the settings form like any other).
      showEmpty();
    } catch (e) {
      status.textContent = e.message;
      status.classList.add('error');
    } finally {
      b.disabled = false;
    }
  });
  // Emptying the trash: for a mailbox saved, after "Sicher?" — erased for good, not moved.
  const emptyLabel = (n) => n === undefined ? T('Papierkorb leeren', 'Empty trash')
    : T(`Papierkorb leeren (${n.toLocaleString(LOCALE)})`, `Empty trash (${n.toLocaleString(LOCALE)})`);
  const empty = button(emptyLabel(), 'danger', async (b) => {
    if (!sure(b)) return;
    b.disabled = true;
    status.classList.remove('error');
    status.textContent = T('leere den Papierkorb …', 'emptying the trash …');
    try {
      const res = await api('POST', '/api/accounts/empty-trash', { account: a.was || a.name });
      status.textContent = T(`Papierkorb „${res.folder}“ geleert: ${res.erased} Mail(s) endgültig gelöscht.`, `Trash "${res.folder}" emptied: ${res.erased} mail(s) erased for good.`);
      b.textContent = emptyLabel(0);
      recount.get(res.folder)?.(0);
    } catch (e) {
      status.textContent = e.message;
      status.classList.add('error');
    } finally {
      b.disabled = false;
    }
  });
  empty.title = T('Löscht alle Mails im Papierkorb endgültig — nicht wiederherstellbar', 'Erases every mail in the trash for good — no way back');
  // Shown only once "Verbinden" worked, for a mailbox saved: then with how many are in it.
  empty.hidden = true;
  const showEmpty = () => {
    if (!a.name) return; // not saved yet: no trash of it known to empty
    api('POST', '/api/accounts/trash', { account: a.was || a.name })
      .then((res) => {
        empty.textContent = emptyLabel(res.count);
        empty.disabled = res.count === 0;
        empty.hidden = false;
      })
      .catch(() => { /* the folder may not be there; then no button */ });
  };
  const buttons = el('div', 'card-actions span', load, empty);
  const grid = el('div', 'grid', name.label, host.label, port.label, user.label, pass.label, review, digest, folders.label, trash.label, junk.label, picks, status, buttons);
  card.append(grid);
  // The bar's list follows the name as it is typed.
  name.input.addEventListener('input', () => accountBar());
  return card;
}

// Unsaved settings: said so beside the button, kept when another tab is looked at, asked about
// before the page is left — a mailbox connected and never saved was lost without a word.
let settingsDirty = false;
function unsaved(dirty = true) {
  settingsDirty = dirty;
  $('save-note').textContent = dirty ? T('Nicht gespeichert — erst „Speichern“ übernimmt die Änderungen.', 'Not saved — only "Save" keeps the changes.') : '';
  $('save-note').classList.toggle('error', dirty);
  $('save-settings').classList.toggle('danger', dirty);
  $('discard-settings').hidden = !dirty;
}
// What only picks what is shown — a mailbox to show, the review's preview, the backup's fields —
// is no change to save: marked data-view.
for (const kind of ['input', 'change']) {
  $('settings').addEventListener(kind, (e) => { if (!e.target.closest('[data-view]')) unsaved(); });
}
window.addEventListener('beforeunload', (e) => { if (settingsDirty) e.preventDefault(); });
window.addEventListener('hashchange', () => {
  if (settingsDirty && location.hash !== '#settings') toast(T('Einstellungen noch nicht gespeichert', 'Settings not saved yet'), true);
});
$('discard-settings').addEventListener('click', () => { unsaved(false); loaders.settings(); });

loaders.settings = async () => {
  if (settingsDirty) return; // what is typed stays until saved or discarded
  try {
    settings = await api('GET', '/api/settings');
  } catch (e) { toast(e.message, true); return; }
  const byName = [...settings.accounts].sort((x, y) => x.name.localeCompare(y.name, LOCALE, { sensitivity: 'base' }));
  $('accounts').replaceChildren(...byName.map((a) => accountCard(a)));
  renderBackup(byName.map((a) => a.name));
  // The one shown: the one picked before, else the one picked above the tabs, else the first.
  const cards = [...$('accounts').children];
  showAccount(cards.find((c) => c.value().was === shownAccount) || cards.find((c) => c.value().was === account()) || cards[0]);
  // The AI provider: each with its key kept apart, its models to choose from, any typed.
  const provider = $('provider');
  provider.replaceChildren(...Object.entries(settings.providers)
    .sort(([a], [b]) => (a === 'anthropic' ? -1 : b === 'anthropic' ? 1 : a.localeCompare(b)))
    .map(([id, p]) => { const o = el('option', '', p.name); o.value = id; return o; }));
  provider.value = settings.provider;
  $('model').value = settings.model;
  showProvider(false);
  $('minutes').value = settings.minutes;
  $('days').value = settings.days;
  $('all-mail').checked = settings.allMail;
  $('days').disabled = settings.allMail;
  $('days-label').classList.toggle('off', settings.allMail);
  $('spam-auto').checked = settings.spamAuto;
  $('coupons-auto').checked = settings.couponsAuto;
  $('bulk-auto').checked = settings.bulkAuto;
  // The kinds the AI tells apart, those that are automails ticked.
  const KIND = {
    newsletter: ['Newsletter', 'Newsletters'], shopping: ['Werbung & Shops', 'Advertising & shops'], social: ['Soziale Netze', 'Social networks'],
    notification: ['Benachrichtigungen', 'Notifications'],
    order: ['Bestellschritte', 'Order steps'], travel: ['Reisen', 'Travel'], other: ['Sonstiges', 'Other'],
  };
  $('bulk-kinds').replaceChildren(...settings.bulkChoices.map((k) => {
    const box = el('input');
    box.type = 'checkbox';
    box.value = k;
    box.checked = settings.bulkKinds.includes(k);
    return el('label', 'check', box, T(...(KIND[k] || [k, k])));
  }));
  $('keep-words').value = settings.keepWords.join(', ');
  $('unsubscribe').checked = settings.unsubscribe;
  $('budget').value = settings.budget;
  $('cleanup').value = settings.cleanup;
  $('auto-sort').checked = settings.autoSort;
  const rp = settings.report;
  $('report-on').checked = rp.enabled;
  $('report-from').value = rp.from;
  reviewAllowed();
  $('report-host').value = rp.host;
  $('report-port').value = rp.port;
  $('report-user').value = rp.user;
  $('outside').checked = settings.outside;
  $('parcels-tidy').checked = settings.parcelsTidy;
  $('codes-tidy').checked = settings.codesTidy;
  $('proxy-token').value = '';
  $('proxy-token').placeholder = settings.hasProxyToken ? T('gespeichert — zum Ändern eingeben', 'saved — type to change') : T('keins', 'none');
  $('report-password').value = '';
  $('report-password').placeholder = rp.hasPassword ? T('gespeichert', 'saved') : '';
  const days = T(['Sonntag', 'Montag', 'Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag', 'Samstag'], ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']);
  // The daily digest: off until switched on.
  $('digest-on').checked = settings.digest.on;
  $('digest-hour').value = settings.digest.hour;
  $('digest-read').checked = settings.digest.markRead;
  // The weekly backup: off until switched on — a disk could fill up; into a folder, a NAS say.
  const bk = settings.backup;
  $('backup-on').checked = bk.on;
  $('backup-day').replaceChildren(...[1, 2, 3, 4, 5, 6, 0].map((d) => Object.assign(el('option', '', days[d]), { value: String(d), selected: d === bk.weekday })));
  $('backup-hour').value = bk.hour;
  $('backup-auto-attachments').checked = bk.attachments;
  $('backup-dir').value = bk.dir || '';
  $('backup-keep').value = bk.keep;
  $('report-day').replaceChildren(...[1, 2, 3, 4, 5, 6, 0].map((d) => Object.assign(el('option', '', days[d]), { value: String(d), selected: d === rp.weekday })));
  $('report-hour').value = rp.hour;
  $('report-link').value = rp.link;
  // Each mail's own pick of a mailbox for its preview — not the one above the tabs: of those that
  // get it, an address as their user and ticked for it.
  for (const [kind, key] of [['report', 'review'], ['digest', 'digest']]) {
    const gets = settings.accounts.filter((a) => /^[^@\s]+@[^@\s]+$/.test(a.user) && a[key] !== false)
      .sort((x, y) => x.name.localeCompare(y.name, LOCALE, { sensitivity: 'base' }));
    const pick = $(`${kind}-account`);
    const shown = pick.value;
    pick.replaceChildren(...gets.map((a) => { const o = el('option', '', a.name); o.value = a.name; return o; }));
    if (gets.some((a) => a.name === shown)) pick.value = shown;
    pick.disabled = $(`${kind}-preview`).disabled = $(`${kind}-test`).disabled = gets.length === 0;
  }
  reportNote();
  $('users').replaceChildren(...settings.users.map((u) => userRow(u)));
};

/** The provider picked: its key as kept or not, its models; switched, its own default model. */
function showProvider(switched) {
  const p = settings.providers[$('provider').value];
  if (!p) return;
  $('api-key').value = '';
  $('api-key').placeholder = p.hasKey ? T('gespeichert', 'saved') : T('API-Key eintragen', 'enter the API key');
  $('key-note').textContent = p.keyFromEnv ? T(`Der Key kommt aus ${p.env}.`, `The key comes from ${p.env}.`)
    : p.hasKey ? '' : T('Ohne Key liest das Programm nur die Mails — die KI fragt es erst mit einem.', 'Without a key the mail is only read — the AI is asked once there is one.');
  $('models').replaceChildren(...p.models.map((m) => { const o = el('option'); o.value = m; return o; }));
  if (switched && !p.models.includes($('model').value)) $('model').value = p.model;
}
$('provider').addEventListener('change', () => showProvider(true));

/**
 * A user's row: name, password (left empty: as it was), admin or not, and — for one not an
 * admin — the mailbox they work with, from the mailboxes as the cards have them now.
 */
function userRow(u = { name: '', was: '', admin: false, account: '', hasPassword: false }) {
  const name = el('input', 'grow');
  name.value = u.name;
  name.placeholder = T('Name', 'Name');
  name.setAttribute('aria-label', T('Name', 'Name'));
  const pass = el('input');
  pass.type = 'password';
  pass.autocomplete = 'new-password';
  pass.placeholder = u.hasPassword ? T('Passwort gespeichert', 'password saved') : T('Passwort', 'Password');
  pass.setAttribute('aria-label', T('Passwort', 'Password'));
  const adminBox = el('input');
  adminBox.type = 'checkbox';
  adminBox.checked = u.admin;
  const admin = el('label', 'check', adminBox, 'Admin');
  const mailbox = el('select');
  mailbox.setAttribute('aria-label', T('Postfach', 'Mailbox'));
  const names = [...$('accounts').children].map((c) => c.value().name).filter(Boolean)
    .sort((x, y) => x.localeCompare(y, LOCALE, { sensitivity: 'base' }));
  const none = el('option', '', T('— Postfach —', '— mailbox —'));
  none.value = '';
  mailbox.replaceChildren(none, ...names.map((n) => { const o = el('option', '', n); o.value = n; return o; }));
  mailbox.value = names.includes(u.account) ? u.account : '';
  // An admin's row keeps the column, empty: the × stays in line with the others.
  const showMailbox = () => { mailbox.classList.toggle('unused', adminBox.checked); mailbox.disabled = adminBox.checked; };
  adminBox.addEventListener('change', showMailbox);
  showMailbox();
  // The second factor: set up by its QR code, scanned with the user's phone, confirmed with a
  // first code; removed after "Sicher?". Only for a user saved: the server knows them then.
  let hasTOTP = !!u.hasTOTP;
  const setup = el('div', 'totp-setup');
  setup.hidden = true;
  const totp = button('', 'slim', async (b) => {
    if (!u.was) { toast(T('Erst speichern, dann 2FA einrichten', 'Save first, then set up 2FA'), true); return; }
    if (hasTOTP) {
      if (!sure(b)) return;
      try {
        await api('POST', '/api/totp/remove', { name: u.was });
        hasTOTP = false;
        showTOTP();
        toast(T(`2FA für ${u.was} entfernt`, `2FA removed for ${u.was}`));
      } catch (e) { toast(e.message, true); }
      return;
    }
    try {
      const res = await api('POST', '/api/totp/setup', { name: u.was });
      const code = el('input', 'login-code');
      code.inputMode = 'numeric';
      code.maxLength = 7;
      code.placeholder = '123456';
      code.setAttribute('aria-label', 'Code');
      const qr = el('img', 'totp-qr');
      qr.src = res.qr;
      qr.alt = T('QR-Code für die Authenticator-App', 'QR code for the authenticator app');
      const confirm = button(T('Bestätigen', 'Confirm'), 'strong', async () => {
        try {
          await api('POST', '/api/totp/confirm', { name: u.was, code: code.value });
          hasTOTP = true;
          setup.hidden = true;
          showTOTP();
          toast(T(`2FA für ${u.was} eingerichtet`, `2FA set up for ${u.was}`));
        } catch (e) { toast(e.message, true); code.select(); }
      });
      const cancel = button(T('Abbrechen', 'Cancel'), '', () => { setup.hidden = true; });
      setup.replaceChildren(qr, el('div', 'totp-steps',
        el('p', 'note', T('Mit der Authenticator-App des Benutzers (Google Authenticator o. ä.) scannen — oder den Schlüssel eintippen:', "Scan with the user's authenticator app (Google Authenticator or the like) — or type the key:")),
        el('code', 'totp-secret', res.secret),
        el('p', 'note', T('Dann den 6-stelligen Code der App eingeben:', "Then enter the app's 6-digit code:")),
        code, el('div', 'actions', confirm, cancel)));
      setup.hidden = false;
      code.focus();
    } catch (e) { toast(e.message, true); }
  });
  const showTOTP = () => {
    totp.textContent = hasTOTP ? T('2FA entfernen', 'Remove 2FA') : T('2FA einrichten', 'Set up 2FA');
    totp.title = hasTOTP ? T('Die Anmeldung fragt nach dem Code der App', 'Logging in asks for the app\'s code') : '';
  };
  showTOTP();
  const li = el('li', 'user-row', name, pass, admin, mailbox, totp,
    removeX(T('Benutzer entfernen', 'Remove user'), () => { li.remove(); unsaved(); }), setup);
  li.user = () => ({ name: name.value.trim(), was: u.was || '', admin: adminBox.checked, account: adminBox.checked ? '' : mailbox.value, password: pass.value });
  return li;
}
$('user-add').addEventListener('click', () => {
  const row = userRow({ name: '', was: '', admin: $('users').children.length === 0, account: '', hasPassword: false });
  $('users').append(row);
  unsaved();
  row.querySelector('input').focus();
});

$('all-mail').addEventListener('change', () => { $('days').disabled = $('all-mail').checked; $('days-label').classList.toggle('off', $('all-mail').checked); });
// ── The mailboxes: one at a time, picked in a list, as in the settings of Appliance Monitor ──

let shownCard = null;
let shownAccount = ''; // its name as saved, to show it again once the settings are read anew

/** Who gets each mail on its own: the addresses of the mailboxes ticked, as the cards are now. */
function reportNote() {
  for (const [kind, key] of [['report', 'review'], ['digest', 'digest']]) {
    const to = [...$('accounts').children].map((c) => c.value())
      .filter((a) => /^[^@\s]+@[^@\s]+$/.test(a.user) && a[key] !== false).map((a) => a.user);
    $(`${kind}-note`).textContent = to.length
      ? T(`Automatischer Versand an: ${to.join(', ')}`, `Sent on its own to: ${to.join(', ')}`)
      : T('Automatischer Versand an: niemanden — kein Postfach mit Haken und Mail-Adresse.', 'Sent on its own to: no one — no mailbox ticked with a mail address.');
  }
}
$('accounts').addEventListener('input', () => reportNote());
$('accounts').addEventListener('change', () => reportNote());

/**
 * The weekly review's tick of each mailbox: open only once a sender address for the review is
 * entered, and for a mailbox whose user is an address to send to.
 */
function reviewAllowed() {
  const from = $('report-from').value.trim();
  for (const card of $('accounts').children) {
    const boxes = card.querySelectorAll('.review-box');
    if (!boxes.length) continue;
    const to = card.value().user;
    const why = !from ? T('Erst unter „Wochenrückblick“ eine Absender-Adresse eintragen', 'First enter a sender address under "Weekly review"')
      : !to.includes('@') ? T('Der Benutzer ist keine Mail-Adresse — dorthin kann nichts geschickt werden', 'The user is no mail address — nothing can be sent there') : '';
    for (const box of boxes) {
      box.disabled = !!why;
      box.closest('label').classList.toggle('off', !!why);
      box.closest('label').title = why;
    }
  }
}
$('report-from').addEventListener('input', reviewAllowed);

/** Shows one mailbox's card, the others hidden but kept: saving takes them all. */
function showAccount(card) {
  shownCard = card || null;
  shownAccount = card ? card.value().was : '';
  for (const c of $('accounts').children) c.hidden = c !== shownCard;
  accountBar();
}

/** The list of the mailboxes, "+ Hinzufügen" and "Löschen". */
function accountBar() {
  const cards = [...$('accounts').children];
  const list = el('select');
  list.setAttribute('aria-label', T('Postfach', 'Mailbox'));
  list.dataset.view = ''; // picks the card shown: nothing to save
  // A–Z by name; one without a name yet last.
  const nameOf = (c) => c.value().name;
  const order = [...cards.keys()].sort((x, y) => (!nameOf(cards[x]) - !nameOf(cards[y]))
    || nameOf(cards[x]).localeCompare(nameOf(cards[y]), LOCALE, { sensitivity: 'base' }));
  for (const i of order) {
    const c = cards[i];
    const o = el('option', '', nameOf(c) || T('(ohne Namen)', '(no name)'));
    o.value = String(i);
    o.selected = c === shownCard;
    list.append(o);
  }
  list.addEventListener('change', () => showAccount(cards[Number(list.value)]));
  const add = button(T('+ Hinzufügen', '+ Add'), '', () => {
    const card = accountCard();
    $('accounts').append(card);
    unsaved();
    showAccount(card);
    reviewAllowed();
    card.querySelector('input')?.focus();
  });
  const remove = button(T('Löschen', 'Delete'), 'danger', (b) => {
    if (!sure(b) || !shownCard) return;
    const i = cards.indexOf(shownCard);
    shownCard.remove();
    unsaved();
    const left = [...$('accounts').children];
    showAccount(left[Math.min(i, left.length - 1)]);
  });
  remove.disabled = !shownCard;
  if (shownCard) remove.title = T(`${shownCard.value().name || 'Dieses Postfach'} entfernen — wirksam nach „Speichern“`, `Remove ${shownCard.value().name || 'this mailbox'} — done once saved`);
  $('account-bar').replaceChildren(...(cards.length ? [list] : [el('span', 'note grow', T('Noch kein Postfach.', 'No mailbox yet.'))]), add, remove);
}

$('settings').addEventListener('submit', (e) => e.preventDefault());
// The review as it would go now, of the mailbox picked (or the first), in a tab of its own.
$('report-preview').addEventListener('click', () => {
  window.open(`/api/report/preview?account=${encodeURIComponent($('report-account').value)}`, '_blank', 'noopener');
});
// The daily digest of the last 24 hours, of the mailbox picked above, in a tab of its own —
// nothing marked read by it; sent at once, its automails marked read as the tick says.
$('digest-preview').addEventListener('click', () => {
  window.open(`/api/digest/preview?account=${encodeURIComponent($('digest-account').value)}`, '_blank', 'noopener');
});
$('digest-test').addEventListener('click', async () => {
  const b = $('digest-test');
  if (!sure(b)) return;
  b.disabled = true;
  try {
    const name = $('digest-account').value;
    const res = await api('POST', '/api/digest/test', { account: name, markRead: $('digest-read').checked });
    toast(res.sent ? T(`Überblick an ${name} geschickt`, `Digest sent to ${name}`) : T('Nichts gekommen in den letzten 24 Stunden', 'Nothing came in the last 24 hours'));
  } catch (e) {
    toast(e.message, true);
  } finally {
    b.disabled = false;
  }
});
// Sent at once with the settings saved — not those typed but not saved yet.
$('report-test').addEventListener('click', async () => {
  const b = $('report-test');
  if (!sure(b)) return;
  b.disabled = true;
  try {
    const name = $('report-account').value;
    await api('POST', '/api/report/test', { account: name });
    toast(T(`Wochenrückblick an ${name} geschickt`, `Weekly review sent to ${name}`));
  } catch (e) {
    toast(e.message, true);
  } finally {
    b.disabled = false;
  }
});
$('save-settings').addEventListener('click', async () => {
  if (!sure($('save-settings'))) return;
  const body = {
    users: [...$('users').children].map((li) => li.user()),
    apiKey: $('api-key').value.trim(),
    provider: $('provider').value,
    model: $('model').value.trim(),
    accounts: [...$('accounts').children].map((card) => card.value()),
    minutes: Number($('minutes').value) || 0,
    days: Number($('days').value) || 0,
    allMail: $('all-mail').checked,
    spamAuto: $('spam-auto').checked,
    couponsAuto: $('coupons-auto').checked,
    bulkAuto: $('bulk-auto').checked,
    bulkKinds: [...$('bulk-kinds').querySelectorAll('input:checked')].map((b) => b.value),
    keepWords: $('keep-words').value.split(/[,\n]/).map((w) => w.trim()).filter(Boolean),
    unsubscribe: $('unsubscribe').checked,
    budget: Number($('budget').value) || 0,
    cleanup: Number($('cleanup').value) || 0,
    autoSort: $('auto-sort').checked,
    outside: $('outside').checked,
    parcelsTidy: $('parcels-tidy').checked,
    codesTidy: $('codes-tidy').checked,
    digest: { on: $('digest-on').checked, hour: Number($('digest-hour').value) || 0, markRead: $('digest-read').checked },
    backup: {
      on: $('backup-on').checked,
      weekday: Number($('backup-day').value),
      hour: Number($('backup-hour').value) || 0,
      attachments: $('backup-auto-attachments').checked,
      dir: $('backup-dir').value.trim(),
      keep: Number($('backup-keep').value) || 3,
    },
    proxyToken: $('proxy-token').value.trim(),
    report: {
      enabled: $('report-on').checked,
      from: $('report-from').value.trim(),
      host: $('report-host').value.trim(),
      port: Number($('report-port').value) || 465,
      user: $('report-user').value.trim(),
      password: $('report-password').value,
      weekday: Number($('report-day').value),
      hour: Number($('report-hour').value) || 0,
      link: $('report-link').value.trim(),
    },
  };
  try {
    await api('PUT', '/api/settings', body);
    unsaved(false);
    toast(T('Gespeichert', 'Saved'));
    loaders.settings();
    refreshStatus();
    showLogout();
    loadAccounts();
  } catch (err) { toast(err.message, true); }
});

// ── Status, above ──

let statusTimer = null;
let lastPrint = null;

/** The tabs whose lists follow the mailbox on their own. */
const LIVE_TABS = ['spam', 'bulk', 'learned', 'log'];

/**
 * The counts and the tab in view read anew, as the mailbox changed — unless someone is at it:
 * ticks changed by hand and not acted on, an action under way, a mail open. Then it waits for the
 * next look; the fingerprint is taken only once the lists show it.
 */
async function autoRefresh(print) {
  const name = (location.hash || '#search').slice(1);
  const busy = !$('work').hidden || document.querySelector('iframe.mailview')
    || mailLists.some((l) => l !== results && l.changed().length > 0);
  if (busy) return;
  lastPrint = print;
  refreshCounts();
  if (LIVE_TABS.includes(name)) await loaders[name]();
}
async function refreshStatus() {
  try {
    const st = await api('GET', '/api/status');
    const s = $('status');
    s.classList.toggle('busy', st.running);
    s.classList.toggle('failed', !!st.error);
    let text;
    if (st.accounts === 0) text = T('Noch kein Postfach — siehe Einstellungen', 'No mailbox yet — see Settings');
    else if (st.running) text = T('Abruf läuft', 'Fetching');
    else if (st.last && !st.last.startsWith('0001')) {
      text = T(`Abruf ${when(st.last)}`, `Fetched ${when(st.last)}`);
      if (st.next && !st.next.startsWith('0001')) text += T(`, nächster ${when(st.next)}`, `, next ${when(st.next)}`);
    }
    else text = T('Noch nicht abgerufen', 'Not fetched yet');
    s.textContent = text; // short, on one line: the counts are on the KI tab
    // The mailbox picked: its mails; else all of them, saying so when there are several.
    const picked = account() && st.byAccount ? st.byAccount[account()] : null;
    const [n, sorted] = picked || [st.mails, st.classified];
    const where = picked ? T(` in ${account()}`, ` in ${account()}`) : st.accounts > 1 ? T(` in ${st.accounts} Postfächern`, ` in ${st.accounts} mailboxes`) : '';
    $('ai-mails').textContent = T(`${n.toLocaleString(LOCALE)} Mails${where}, ${sorted.toLocaleString(LOCALE)} sortiert`, `${n.toLocaleString(LOCALE)} mails${where}, ${sorted.toLocaleString(LOCALE)} sorted`)
      + (st.ai ? '' : T(' · KI ohne Key', ' · AI without key'));
    s.title = st.error || '';
    // The AI's month, on its tab: spent, and what is left to sort.
    const dollars = (n) => `${n.toFixed(2).replace('.', T(',', '.'))} $`;
    const model = (st.model || '').replace('claude-', '').replace(/-(\d)-(\d)$/, ' $1.$2').replace(/^./, (c) => c.toUpperCase());
    $('ai-spent').textContent = T(`KI diesen Monat: ${dollars(st.spent)} von ${dollars(st.budget)} · ${st.requests} Anfragen · ${model}`,
      `AI this month: ${dollars(st.spent)} of ${dollars(st.budget)} · ${st.requests} requests · ${model}`);
    $('ai-spent').classList.toggle('error', st.spent >= st.budget);
    const sorting = st.sortTotal ? T(`sortiert … ${st.sortDone} von ${st.sortTotal}`, `sorting … ${st.sortDone} of ${st.sortTotal}`)
      : T('sortiert … erst werden die Postfächer gelesen', 'sorting … reading the mailboxes first');
    $('sort-run').hidden = !st.sorting;
    $('sort-progress').firstElementChild.style.width = `${st.sortTotal ? (100 * st.sortDone) / st.sortTotal : 0}%`;
    $('ai-unsorted').textContent = st.sorting ? sorting
      : st.unsorted ? T(`${st.unsorted} Mails nicht sortiert (Spam, Gutscheine, Sendungen) — etwa ${dollars(st.sortCost)}`, `${st.unsorted} mails not sorted (spam, coupons, parcels) — about ${dollars(st.sortCost)}`) : '';
    $('sort-now').hidden = !st.unsorted || st.sorting || st.autoSort || !st.ai;
    // Once more soon while something runs — one timer, however many reasons.
    clearTimeout(statusTimer);
    if (st.running || st.sorting) statusTimer = setTimeout(refreshStatus, 2000);
    $('sync-now').hidden = st.running || st.accounts === 0;
    $('stop-run').hidden = !st.running;
    // Something a list shows changed — fetched, sorted, moved in the mail program, done by the
    // filter on its own: the counts and the tab in view anew, quietly.
    if (lastPrint !== null && st.fingerprint !== lastPrint) autoRefresh(st.fingerprint);
    else lastPrint = st.fingerprint;
  } catch { /* the next try */ }
}

// Logout only where there is a login; beside it, who is logged in. The tabs one may not use,
// gone.
async function showLogout() {
  try {
    const s = await api('GET', '/api/session');
    $('logout').hidden = !s.set;
    if (s.user) me = s.user;
    $('who').textContent = s.set && me.name ? me.name : '';
    for (const a of document.querySelectorAll('.tabs a')) a.hidden = !mayTab(a.getAttribute('href').slice(1));
  } catch { /* as it was */ }
}
$('logout').addEventListener('click', async () => {
  await api('POST', '/api/logout');
  location.href = '/login';
});

(async () => {
  await showLogout();
  showTab();
  refreshStatus();
  refreshCounts();
  loadAccounts();
})();
// Reloaded in the middle of a long action: its dialog again, then the lists as they are now.
api('GET', '/api/work').then((w) => {
  if (!w.active) return;
  act(() => waitWork(w.id)).catch((e) => toast(e.message, true));
}).catch(() => {});
// A look every 15 seconds while the page is in view — the lists follow the mailbox — and at once
// when it comes back into view.
setInterval(() => { if (!document.hidden) refreshStatus(); }, 15000);
document.addEventListener('visibilitychange', () => { if (!document.hidden) refreshStatus(); });

// ── The mailbox worked on: with more than one, a pick under the tabs; remembered in the browser ──

function account() { return $('account-filter').value; }
/** The mails of the mailbox worked on: all of them, without a pick. */
function mine(mails) { return account() ? mails.filter((m) => m.account === account()) : mails; }

async function loadAccounts() {
  // One not an admin: their mailbox, fixed — the lists ask for it, the server holds them to it.
  if (!me.admin) {
    const select = $('account-filter');
    const o = el('option', '', me.account);
    o.value = me.account;
    select.replaceChildren(o);
    select.value = me.account;
    manyAccounts = false;
    showPick();
    return;
  }
  try {
    const { accounts } = await api('GET', '/api/settings');
    const select = $('account-filter');
    let saved = '';
    try { saved = localStorage.getItem('mmf-account') || ''; } catch { /* none kept */ }
    select.querySelector('[data-all]').textContent = T('Alle', 'All');
    const names = accounts.map((a) => a.name).sort((x, y) => x.localeCompare(y, LOCALE, { sensitivity: 'base' }));
    select.replaceChildren(select.querySelector('[data-all]'), ...names.map((n) => el('option', '', n)));
    for (const o of select.options) if (!o.hasAttribute('data-all')) o.value = o.textContent;
    select.value = accounts.some((a) => a.name === saved) ? saved : '';
    manyAccounts = accounts.length > 1;
    showPick();
    if (select.value) reloadForAccount();
  } catch { /* the settings say why */ }
}

function reloadForAccount() {
  refreshCounts();
  const name = (location.hash || '#search').slice(1);
  if (['spam', 'bulk', 'cleanup', 'history'].includes(name)) loaders[name]();
}

$('account-filter').addEventListener('change', () => {
  try { localStorage.setItem('mmf-account', account()); } catch { /* not kept then */ }
  results.clear();
  reloadForAccount();
  refreshStatus(); // the status line's count is the mailbox picked
});

// ── Backup ──
// A mailbox backed up as a ZIP kept on the machine — its progress, then a link to download it and
// an × to remove it — and restored, from a backup kept or a ZIP uploaded, into any mailbox.
// Its fields are no settings (data-view): what is picked here does not ask to be saved.
let backupNames = [];

/**
 * A backup or restore under way, behind the dialog the long actions have: the page greyed out
 * until it is done, its bar and count moving — found again after a reload. Its state once done.
 */
const jobsWaited = new Set();
async function waitJob(key, label, poll, count) {
  if (jobsWaited.has(key)) return null;
  jobsWaited.add(key);
  try {
    return await holdWork(async () => {
      for (;;) {
        let st;
        try {
          st = await poll();
        } catch {
          await new Promise((r) => setTimeout(r, 1500)); // the Pi restarting, the wifi gone a moment
          continue;
        }
        $('work-label').textContent = label;
        $('work-bar').style.width = st.total ? `${Math.round((100 * st.done) / st.total)}%` : '0%';
        $('work-count').textContent = count(st);
        if (!st.running) return st;
        await new Promise((r) => setTimeout(r, 1000));
      }
    });
  } finally {
    jobsWaited.delete(key);
  }
}
const backupAt = (name) => `/api/backup?account=${encodeURIComponent(name)}`;

function renderBackup(names) {
  backupNames = names;
  const options = (select) => {
    const kept = select.value;
    select.replaceChildren(...names.map((n) => el('option', '', n)));
    if (names.includes(kept)) select.value = kept;
  };
  options($('backup-account'));
  options($('restore-target'));
  showBackup();
  showRestore();
  restoreSources();
  // One under way for another mailbox — the page reloaded meanwhile: picked, and its dialog shown.
  for (const n of names) {
    api('GET', backupAt(n)).then((st) => {
      if (st.running && $('backup-account').value !== n) { $('backup-account').value = n; showBackup(st); }
    }).catch(() => {});
    api('GET', `/api/restore?target=${encodeURIComponent(n)}`).then((st) => {
      if (st.running && $('restore-target').value !== n) { $('restore-target').value = n; showRestore(st); }
    }).catch(() => {});
  }
}

// restoreSources are the backups kept, each by its mailbox, and a ZIP to upload.
async function restoreSources() {
  const kept = $('restore-from').value;
  const found = await Promise.all(backupNames.map((n) => api('GET', backupAt(n)).then((st) => (st.file ? [n, st] : null)).catch(() => null)));
  const options = found.filter(Boolean).map(([n, st]) => {
    const o = el('option', '', T(`Sicherung von ${n} (${new Date(st.finished).toLocaleDateString(LOCALE)}, ${size(st.size)})`, `Backup of ${n} (${new Date(st.finished).toLocaleDateString(LOCALE)}, ${size(st.size)})`));
    o.value = n;
    return o;
  });
  // The weekly backups in the folder set, the newest first.
  let inFolder = [];
  try { inFolder = (await api('GET', '/api/backup/kept')).kept; } catch { /* the folder not there */ }
  for (const k of inFolder) {
    const o = el('option', '', T(`${k.account || k.file} vom ${new Date(k.made).toLocaleDateString(LOCALE)} (${size(k.size)}, Ordner)`, `${k.account || k.file} of ${new Date(k.made).toLocaleDateString(LOCALE)} (${size(k.size)}, folder)`));
    o.value = `kept:${k.file}`;
    options.push(o);
  }
  const upload = el('option', '', T('ZIP-Datei hochladen …', 'Upload a ZIP file …'));
  upload.value = '';
  $('restore-from').replaceChildren(...options, upload);
  if ([...$('restore-from').options].some((o) => o.value === kept)) $('restore-from').value = kept;
  $('restore-file-label').hidden = $('restore-from').value !== '';
}
$('restore-from').addEventListener('change', () => { $('restore-file-label').hidden = $('restore-from').value !== ''; });
$('backup-account').addEventListener('change', () => showBackup());
$('restore-target').addEventListener('change', () => showRestore());

async function showBackup(st) {
  const name = $('backup-account').value;
  const note = $('backup-note');
  note.classList.remove('error');
  if (!name) { $('backup-start').disabled = true; note.replaceChildren(); return; }
  if (st === undefined) {
    try { st = await api('GET', backupAt(name)); } catch { return; }
  }
  // Under way: the dialog until it is done; the button left as it is meanwhile, no flicker.
  if (st.running) {
    const done = await waitJob(`backup:${name}`, T(`Sichere ${name} …`, `Backing up ${name} …`), () => api('GET', backupAt(name)),
      (s) => (s.total ? T(`${s.done.toLocaleString(LOCALE)} von ${s.total.toLocaleString(LOCALE)} Mails`, `${s.done.toLocaleString(LOCALE)} of ${s.total.toLocaleString(LOCALE)} mails`) : T('zähle die Mails …', 'counting the mails …')));
    if (done && $('backup-account').value === name) showBackup(done);
    return;
  }
  $('backup-start').disabled = false;
  const parts = [];
  if (st.error) {
    note.classList.add('error');
    parts.push(T(`Sicherung fehlgeschlagen: ${st.error}`, `Backup failed: ${st.error}`));
  }
  if (st.file) {
    const link = el('a', '', T(`ZIP herunterladen (${size(st.size)})`, `Download ZIP (${size(st.size)})`));
    link.href = `/api/backup/file?account=${encodeURIComponent(name)}`;
    link.download = st.file;
    const x = removeX(T('ZIP vom Server löschen', 'Remove the ZIP from the server'), async () => {
      try {
        await api('DELETE', backupAt(name));
        showBackup({});
        restoreSources();
      } catch (e) { toast(e.message, true); }
    });
    parts.push(link, x);
  }
  note.replaceChildren(...parts);
  restoreSources();
}

$('backup-start').addEventListener('click', async () => {
  const b = $('backup-start');
  if (!sure(b)) return;
  b.disabled = true;
  try {
    showBackup(await api('POST', '/api/backup', { account: $('backup-account').value, attachments: $('backup-attachments').checked }));
  } catch (e) {
    b.disabled = false;
    $('backup-note').textContent = e.message;
    $('backup-note').classList.add('error');
  }
});

async function showRestore(st) {
  const target = $('restore-target').value;
  const note = $('restore-note');
  note.classList.remove('error');
  if (!target) { $('restore-start').disabled = true; note.textContent = ''; return; }
  const at = `/api/restore?target=${encodeURIComponent(target)}`;
  if (st === undefined) {
    try { st = await api('GET', at); } catch { return; }
  }
  if (st.running) {
    const done = await waitJob(`restore:${target}`, T(`Stelle ${target} wieder her …`, `Restoring ${target} …`), () => api('GET', at),
      (s) => T(`${s.done.toLocaleString(LOCALE)} von ${s.total.toLocaleString(LOCALE)} Mails · ${s.added.toLocaleString(LOCALE)} zurück, ${s.skipped.toLocaleString(LOCALE)} schon da`,
        `${s.done.toLocaleString(LOCALE)} of ${s.total.toLocaleString(LOCALE)} mails · ${s.added.toLocaleString(LOCALE)} back, ${s.skipped.toLocaleString(LOCALE)} there already`));
    if (done && $('restore-target').value === target) showRestore(done);
    return;
  }
  $('restore-start').disabled = false;
  if (!st.started) { note.textContent = ''; return; }
  note.classList.toggle('error', !!st.error);
  note.textContent = st.error
    ? T(`Wiederherstellen aus ${st.from} abgebrochen nach ${st.added.toLocaleString(LOCALE)} Mails: ${st.error}`, `Restoring from ${st.from} stopped after ${st.added.toLocaleString(LOCALE)} mails: ${st.error}`)
    : T(`Aus ${st.from} wiederhergestellt: ${st.added.toLocaleString(LOCALE)} Mails zurück, ${st.skipped.toLocaleString(LOCALE)} waren schon da.`, `Restored from ${st.from}: ${st.added.toLocaleString(LOCALE)} mails back, ${st.skipped.toLocaleString(LOCALE)} were there already.`);
}

$('restore-start').addEventListener('click', async () => {
  const b = $('restore-start');
  const target = $('restore-target').value;
  const from = $('restore-from').value;
  const file = $('restore-file').files[0];
  if (!from && !file) { toast(T('Erst eine ZIP-Datei wählen', 'Pick a ZIP file first'), true); return; }
  if (!sure(b)) return;
  b.disabled = true;
  const note = $('restore-note');
  note.classList.remove('error');
  try {
    if (from.startsWith('kept:')) {
      showRestore(await api('POST', '/api/restore', { target, file: from.slice(5) }));
      return;
    }
    if (from) {
      showRestore(await api('POST', '/api/restore', { target, from }));
      return;
    }
    // Uploaded as it is, the request's body — a backup with attachments is big — behind the
    // dialog, its bar following the upload.
    const data = await holdWork(() => new Promise((resolve, reject) => {
      $('work-label').textContent = T(`Lade ${file.name} hoch …`, `Uploading ${file.name} …`);
      $('work-bar').style.width = '0%';
      $('work-count').textContent = size(file.size);
      const xhr = new XMLHttpRequest();
      xhr.open('POST', `/api/restore/upload?target=${encodeURIComponent(target)}&name=${encodeURIComponent(file.name)}`);
      xhr.setRequestHeader('X-Lang', LANG);
      xhr.setRequestHeader('Content-Type', 'application/zip');
      xhr.upload.onprogress = (e) => {
        if (!e.lengthComputable) return;
        $('work-bar').style.width = `${Math.round((100 * e.loaded) / e.total)}%`;
        $('work-count').textContent = T(`${size(e.loaded)} von ${size(e.total)}`, `${size(e.loaded)} of ${size(e.total)}`);
      };
      xhr.onload = () => {
        let res = {};
        try { res = JSON.parse(xhr.responseText); } catch { /* none */ }
        if (xhr.status >= 200 && xhr.status < 300) resolve(res);
        else reject(new Error(res.error || `HTTP ${xhr.status}`));
      };
      xhr.onerror = () => reject(new Error(T('Hochladen fehlgeschlagen', 'Upload failed')));
      xhr.send(file);
    }));
    $('restore-file').value = '';
    showRestore(data);
  } catch (e) {
    b.disabled = false;
    note.textContent = e.message;
    note.classList.add('error');
  }
});
