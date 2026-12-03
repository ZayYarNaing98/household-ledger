// Household Ledger browser UI. No framework and no build step: it calls the
// JSON API under /api/v1 and builds the page with DOM methods. Signing in with
// a username and password gives an HttpOnly session cookie that the browser
// sends automatically; this script never sees it. Text from the
// API is always set with textContent, never innerHTML, so notes cannot inject markup.
'use strict';

const THEME_KEY = 'hl-theme';

const $ = (sel) => document.querySelector(sel);

const state = {
  me: null,              // the signed-in member
  household: null,
  members: new Map(),    // id -> member
  categories: [],
  categoryById: new Map(),
  today: '',             // YYYY-MM-DD in the household's timezone
  month: '',             // YYYY-MM being viewed
  filter: 'all',         // all | income | expense
  addKind: 'expense',
  txs: [],
  money: null,           // Intl.NumberFormat for the household currency
  digits: 2,             // minor-unit digits for the currency (2 for USD, 0 for JPY)
};

// ---- Small DOM helper ------------------------------------------------------

// h('div', {class: 'x'}, 'text', childNode) creates an element safely.
function h(tag, attrs = {}, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v === false || v == null) continue;
    if (k === 'class') el.className = v;
    else if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else el.setAttribute(k, v === true ? '' : v);
  }
  for (const c of children) {
    if (c == null || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return el;
}

// Static icon markup (constants only, never user data).
const ICONS = {
  light: '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></svg>',
  dark: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 14.5A8 8 0 1 1 9.5 4a6.5 6.5 0 0 0 10.5 10.5z"/></svg>',
  system: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="4" width="18" height="13" rx="2"/><path d="M8 21h8M12 17v4"/></svg>',
  trash: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3"/></svg>',
};

// ---- API -------------------------------------------------------------------

class APIError extends Error {
  constructor(status, body) {
    super(body?.error?.message || `Request failed (HTTP ${status})`);
    this.status = status;
    this.field = body?.error?.field;
  }
}

async function api(path, { method = 'GET', body } = {}) {
  const headers = {};
  if (body) headers['Content-Type'] = 'application/json';
  let res;
  try {
    res = await fetch(path, { method, headers, body: body ? JSON.stringify(body) : undefined, credentials: 'same-origin' });
  } catch {
    throw new APIError(0, { error: { message: "Can't reach the server. Is it running?" } });
  }
  let data = null;
  try { data = await res.json(); } catch { /* empty body */ }
  if (!res.ok) throw new APIError(res.status, data);
  return data;
}

// ---- Money and dates -------------------------------------------------------

function setupMoney(currency) {
  state.money = new Intl.NumberFormat(undefined, { style: 'currency', currency });
  state.digits = state.money.resolvedOptions().maximumFractionDigits;
}

// fmt(4500, '-') -> "−$45.00". sign: '+', '-' or '' (sign of the value).
function fmt(minor, sign = '') {
  const text = state.money.format(Math.abs(minor) / 10 ** state.digits);
  if (sign === '+') return '+' + text;
  if (sign === '-') return '−' + text;
  return minor < 0 ? '−' + text : text;
}

// parseAmount("45.5") -> 4550 (minor units), or NaN if it is not a valid amount.
function parseAmount(input) {
  const t = input.trim().replace(/[,\s]/g, '');
  const m = /^(\d+)(?:\.(\d*))?$/.exec(t);
  if (!m) return NaN;
  const frac = m[2] || '';
  if (frac.length > state.digits) return NaN;
  return Number(m[1]) * 10 ** state.digits + Number(frac.padEnd(state.digits, '0') || 0);
}

function todayIn(timeZone) {
  // en-CA formats dates as YYYY-MM-DD.
  return new Intl.DateTimeFormat('en-CA', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date());
}

const utc = (ymd) => new Date(ymd + 'T00:00:00Z');

function monthLabel(month) {
  return new Intl.DateTimeFormat(undefined, { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(utc(month + '-01'));
}

function dayLabel(day) {
  const text = new Intl.DateTimeFormat(undefined, { weekday: 'short', day: 'numeric', month: 'short', timeZone: 'UTC' }).format(utc(day));
  return day === state.today ? `Today · ${text}` : text;
}

function shiftMonth(month, by) {
  const [y, m] = month.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1 + by, 1)).toISOString().slice(0, 7);
}

// ---- Theme -----------------------------------------------------------------

const SOURCE_LABELS = { web: 'Web', api: 'API' };

const THEMES = ['light', 'dark', 'system'];
const THEME_NAMES = { light: 'Light', dark: 'Dark', system: 'System' };

function applyTheme(theme) {
  if (!THEMES.includes(theme)) theme = 'system';
  document.documentElement.dataset.theme = theme;
  localStorage.setItem(THEME_KEY, theme);
  const next = THEMES[(THEMES.indexOf(theme) + 1) % THEMES.length];
  const btn = $('#theme-btn');
  btn.innerHTML = ICONS[theme];
  btn.append(THEME_NAMES[theme]);
  btn.setAttribute('aria-label', `Theme: ${THEME_NAMES[theme]}. Switch to ${THEME_NAMES[next]}`);
  btn.onclick = () => applyTheme(next);
}

// ---- Toast -----------------------------------------------------------------

let toastTimer;
function toast(text, actionLabel, action) {
  const box = $('#toast');
  const btn = $('#toast-action');
  $('#toast-text').textContent = text;
  btn.hidden = !actionLabel;
  btn.textContent = actionLabel || '';
  btn.onclick = async () => {
    box.hidden = true;
    try { await action(); } catch (err) { toast(err.message); }
  };
  box.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { box.hidden = true; }, 6000);
}

// ---- Sign in / out ---------------------------------------------------------

// showAuthForm switches the signed-out page between signing in and registering.
function showAuthForm(register) {
  $('#signin-form').hidden = register;
  $('#forgot-hint').hidden = register;
  $('#register-form').hidden = !register;
  $('#signin-error').hidden = true;
  $('#register-error').hidden = true;
  $('#auth-switch').textContent = register ? 'I already have an account' : 'Create an account';
}

function showSignIn(message) {
  $('#app').hidden = true;
  $('#signin').hidden = false;
  showAuthForm(false);
  const err = $('#signin-error');
  err.hidden = !message;
  err.textContent = message || '';
  $('#username').focus();
}

async function signOut(message) {
  try { await api('/api/v1/logout', { method: 'POST' }); } catch { /* already signed out */ }
  $('#password').value = '';
  showSignIn(message);
}

$('#signin-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const btn = e.submitter;
  btn.disabled = true;
  try {
    await api('/api/v1/login', {
      method: 'POST',
      body: { username: $('#username').value, password: $('#password').value },
    });
    $('#password').value = '';
    await start();
  } catch (err) {
    $('#password').value = '';
    showSignIn(err.message);
    $('#password').focus();
  } finally {
    btn.disabled = false;
  }
});

$('#auth-switch').addEventListener('click', () => {
  const register = $('#register-form').hidden;
  showAuthForm(register);
  $(register ? '#reg-name' : '#username').focus();
});

// Show only the fields for starting or joining a household. Disabled inputs
// are not checked by the browser.
function showRegisterMode() {
  for (const field of document.querySelectorAll('#register-form [data-mode]')) {
    const off = field.dataset.mode !== $('#reg-mode').value;
    field.hidden = off;
    field.querySelector('input, select').disabled = off;
  }
}
$('#reg-mode').addEventListener('change', showRegisterMode);

function fillCurrencies() {
  const names = new Intl.DisplayNames(undefined, { type: 'currency' });
  $('#reg-currency').append(...Intl.supportedValuesOf('currency').map((code) =>
    h('option', { value: code, selected: code === 'USD' }, `${code} – ${names.of(code)}`)));
}
fillCurrencies();

$('#register-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const errBox = $('#register-error');
  errBox.hidden = true;
  if ($('#reg-password').value !== $('#reg-repeat').value) {
    errBox.textContent = 'The passwords do not match.';
    errBox.hidden = false;
    return;
  }
  const btn = e.submitter;
  btn.disabled = true;
  try {
    const person = {
      name: $('#reg-name').value,
      username: $('#reg-username').value,
      password: $('#reg-password').value,
    };
    if ($('#reg-mode').value === 'join') {
      await api('/api/v1/join', { method: 'POST', body: { ...person, invite_code: $('#reg-invite').value } });
    } else {
      await api('/api/v1/register', {
        method: 'POST',
        body: {
          ...person,
          household_name: $('#reg-household').value,
          currency: $('#reg-currency').value,
          timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
        },
      });
    }
    e.target.reset();
    showRegisterMode();
    await start();
  } catch (err) {
    errBox.textContent = err.message;
    errBox.hidden = false;
  } finally {
    btn.disabled = false;
  }
});

$('#signout-btn').addEventListener('click', () => signOut());

// Account dialog: invites (admins only) and password change.
const accountDialog = $('#account-dialog');

$('#account-btn').addEventListener('click', () => {
  $('#password-form').reset();
  $('#password-error').hidden = true;
  $('#account-username').value = state.me.username || '';
  $('#invite-section').hidden = state.me.role !== 'admin';
  $('#invite-box').hidden = true;
  $('#invite-error').hidden = true;
  accountDialog.showModal();
});

$('#invite-btn').addEventListener('click', async () => {
  const btn = $('#invite-btn');
  $('#invite-error').hidden = true;
  btn.disabled = true;
  try {
    const { code, expires_at: expires } = await api('/api/v1/invites', { method: 'POST' });
    $('#invite-code').textContent = code;
    const until = new Date(expires).toLocaleDateString(undefined, { day: 'numeric', month: 'long' });
    $('#invite-expiry').textContent = `Works for one person, until ${until}. Creating another code cancels this one.`;
    $('#invite-box').hidden = false;
  } catch (err) {
    $('#invite-error').textContent = err.message;
    $('#invite-error').hidden = false;
  } finally {
    btn.disabled = false;
  }
});
$('#account-close').addEventListener('click', () => accountDialog.close());

$('#password-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const errBox = $('#password-error');
  errBox.hidden = true;
  if ($('#new-password').value !== $('#repeat-password').value) {
    errBox.textContent = 'The new passwords do not match.';
    errBox.hidden = false;
    return;
  }
  const btn = e.submitter;
  btn.disabled = true;
  try {
    await api('/api/v1/password', {
      method: 'POST',
      body: { current_password: $('#current-password').value, new_password: $('#new-password').value },
    });
    accountDialog.close();
    toast('Password changed. Other devices were signed out.');
  } catch (err) {
    if (err.status === 401) { accountDialog.close(); handleError(err); return; }
    errBox.textContent = err.message;
    errBox.hidden = false;
  } finally {
    btn.disabled = false;
  }
});

// ---- Loading ---------------------------------------------------------------

async function start() {
  const me = await api('/api/v1/me');
  state.me = me.member;
  state.household = me.household;
  state.members = new Map(me.members.map((m) => [m.id, m]));
  setupMoney(state.household.currency);
  state.today = todayIn(state.household.timezone);
  state.month = state.today.slice(0, 7);

  const { categories } = await api('/api/v1/categories');
  state.categories = categories;
  state.categoryById = new Map(categories.map((c) => [c.id, c]));

  const accountBtn = $('#account-btn');
  accountBtn.hidden = !state.me.username;
  accountBtn.textContent = state.me.username || '';
  accountBtn.setAttribute('aria-label', `Account: ${state.me.username || ''}`);

  $('#household-chip').textContent = `${state.household.name} · ${state.members.size} ${state.members.size === 1 ? 'member' : 'members'}`;
  $('#add-date').value = state.today;
  $('#add-amount').placeholder = (0).toFixed(state.digits);
  renderCategoryOptions();

  $('#signin').hidden = true;
  $('#app').hidden = false;
  await refresh();
}

async function refresh() {
  const m = state.month;
  const currentMonth = state.today.slice(0, 7);
  const [list, month, day, totals] = await Promise.all([
    api(`/api/v1/transactions?month=${m}&limit=500`),
    api(`/api/v1/summary?period=month&date=${m}`),
    api(`/api/v1/summary?period=day&date=${state.today}`),
    api(`/api/v1/summary/categories?month=${m}&kind=expense`),
  ]);
  state.txs = list.transactions;

  $('#month-label').textContent = monthLabel(m);
  $('#next-month').disabled = m >= currentMonth;
  renderSummary(month, m === currentMonth ? day : null);
  renderEntries();
  renderCategoryTotals(totals.categories);
}

// ---- Rendering -------------------------------------------------------------

function renderSummary(month, today) {
  const incomeCount = state.txs.filter((t) => t.kind === 'income').length;
  const expenseCount = state.txs.length - incomeCount;
  const entries = (n) => `${n} ${n === 1 ? 'entry' : 'entries'} this month`;

  $('#sum-income').textContent = fmt(month.income, '+');
  $('#sum-income-note').textContent = entries(incomeCount);
  $('#sum-expense').textContent = fmt(month.expense, '-');
  $('#sum-expense-note').textContent = today ? `Today: ${fmt(today.expense, '-')}` : entries(expenseCount);
  $('#sum-balance').textContent = fmt(month.balance);
  $('#sum-balance-note').textContent = `Income − expense, ${monthLabel(state.month)}`;
}

function renderEntries() {
  const list = $('#entries-list');
  const txs = state.txs.filter((t) => state.filter === 'all' || t.kind === state.filter);
  if (txs.length === 0) {
    list.replaceChildren(h('p', { class: 'empty' },
      state.txs.length === 0 ? 'No entries this month yet. Add one with Quick add.' : 'No entries match this filter.'));
    return;
  }

  // Transactions arrive newest first; group consecutive ones by date.
  const groups = [];
  for (const t of txs) {
    const last = groups.at(-1);
    if (last && last.day === t.occurred_on) last.items.push(t);
    else groups.push({ day: t.occurred_on, items: [t] });
  }

  list.replaceChildren(...groups.map((g) => {
    const total = g.items.reduce((sum, t) => sum + (t.kind === 'income' ? t.amount : -t.amount), 0);
    return h('div', {},
      h('div', { class: 'day-head' }, h('span', {}, dayLabel(g.day)), h('span', {}, fmt(total, total >= 0 ? '+' : '-'))),
      ...g.items.map(renderEntry));
  }));
}

function renderEntry(t) {
  const cat = state.categoryById.get(t.category_id);
  const catName = cat ? cat.name : 'Unknown';
  const member = state.members.get(t.member_id);
  const canEdit = state.me.role === 'admin' || t.member_id === state.me.id;
  const income = t.kind === 'income';

  let action = h('span', { class: 'entry-delete-spacer' });
  if (canEdit) {
    action = h('button', {
      class: 'entry-delete', type: 'button', 'aria-label': `Delete ${t.note || catName}`, title: 'Delete',
      onclick: () => deleteEntry(t, catName),
    });
    action.innerHTML = ICONS.trash;
  }

  return h('div', { class: 'entry' },
    h('div', { class: 'entry-icon', 'aria-hidden': 'true' }, catName.charAt(0).toUpperCase()),
    h('div', { class: 'entry-main' },
      h('span', { class: 'entry-title' }, t.note || catName),
      h('span', { class: 'entry-sub' }, member ? `${catName} · ${member.name}` : catName)),
    h('span', { class: 'badge' }, SOURCE_LABELS[t.source] || t.source),
    h('span', { class: `entry-amount ${income ? 'c-income' : 'c-expense'}` }, fmt(t.amount, income ? '+' : '-')),
    action);
}

function renderCategoryTotals(totals) {
  const list = $('#cat-list');
  $('#cat-sub').textContent = `Expense, ${monthLabel(state.month)}`;
  if (totals.length === 0) {
    list.replaceChildren(h('p', { class: 'muted small' }, 'No expenses this month.'));
    return;
  }
  const max = totals[0].total; // sorted largest first
  list.replaceChildren(...totals.map((c) => {
    const fill = h('div');
    fill.style.width = `${Math.max(2, Math.round((c.total / max) * 100))}%`;
    return h('div', { class: 'cat-row' },
      h('div', { class: 'cat-line' }, h('span', {}, c.name), h('span', {}, fmt(c.total))),
      h('div', { class: 'bar' }, fill));
  }));
}

function renderCategoryOptions() {
  const select = $('#add-category');
  const options = state.categories
    .filter((c) => c.kind === state.addKind)
    .map((c) => h('option', { value: c.id }, c.name));
  select.replaceChildren(...options);
}

// ---- Actions ---------------------------------------------------------------

async function deleteEntry(t, catName) {
  try {
    await api(`/api/v1/transactions/${encodeURIComponent(t.id)}`, { method: 'DELETE' });
    await refresh();
    toast(`Deleted ${t.note || catName}`, 'Undo', async () => {
      await api(`/api/v1/transactions/${encodeURIComponent(t.id)}/restore`, { method: 'POST' });
      await refresh();
      toast('Restored');
    });
  } catch (err) {
    handleError(err);
  }
}

$('#add-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const errBox = $('#add-error');
  errBox.hidden = true;

  const amount = parseAmount($('#add-amount').value);
  if (!(amount > 0)) {
    errBox.textContent = `Enter an amount like ${(12.5).toFixed(state.digits)}.`;
    errBox.hidden = false;
    $('#add-amount').focus();
    return;
  }
  const btn = e.submitter;
  btn.disabled = true;
  try {
    const t = await api('/api/v1/transactions', {
      method: 'POST',
      body: {
        amount,
        category_id: $('#add-category').value,
        note: $('#add-note').value,
        occurred_on: $('#add-date').value,
        source: 'web',
      },
    });
    $('#add-amount').value = '';
    $('#add-note').value = '';
    state.month = t.occurred_on.slice(0, 7); // jump to the month the entry landed in
    await refresh();
    const cat = state.categoryById.get(t.category_id);
    toast(`Saved ${fmt(t.amount, t.kind === 'income' ? '+' : '-')} · ${cat ? cat.name : ''}`, 'Undo', async () => {
      await api(`/api/v1/transactions/${encodeURIComponent(t.id)}`, { method: 'DELETE' });
      await refresh();
      toast('Entry removed');
    });
  } catch (err) {
    if (err.status === 400) {
      errBox.textContent = err.message;
      errBox.hidden = false;
    } else {
      handleError(err);
    }
  } finally {
    btn.disabled = false;
  }
});

for (const btn of document.querySelectorAll('.kind-toggle button')) {
  btn.addEventListener('click', () => {
    state.addKind = btn.dataset.kind;
    for (const b of document.querySelectorAll('.kind-toggle button')) {
      b.setAttribute('aria-pressed', String(b === btn));
    }
    renderCategoryOptions();
  });
}

for (const btn of document.querySelectorAll('.segmented button')) {
  btn.addEventListener('click', () => {
    state.filter = btn.dataset.filter;
    for (const b of document.querySelectorAll('.segmented button')) {
      b.setAttribute('aria-pressed', String(b === btn));
    }
    renderEntries();
  });
}

$('#prev-month').addEventListener('click', () => { state.month = shiftMonth(state.month, -1); refresh().catch(handleError); });
$('#next-month').addEventListener('click', () => { state.month = shiftMonth(state.month, 1); refresh().catch(handleError); });
$('#add-btn').addEventListener('click', () => {
  $('#add-form').scrollIntoView({ behavior: 'smooth', block: 'center' });
  $('#add-amount').focus({ preventScroll: true });
});

function handleError(err) {
  if (err.status === 401) signOut('Your session has ended. Please sign in again.');
  else toast(err.message);
}

// ---- Boot ------------------------------------------------------------------

applyTheme(localStorage.getItem(THEME_KEY) || 'system');
localStorage.removeItem('hl-token'); // saved by older versions
// Try the session cookie; show sign-in if it does not work.
start().catch((err) => showSignIn(err.status === 401 ? '' : err.message));
