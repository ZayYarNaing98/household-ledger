// Household Ledger browser UI. No framework and no build step: it calls the
// JSON API under /api/v1 and builds the page with DOM methods. Signing in with
// a username and password gives an HttpOnly session cookie that the browser
// sends automatically; this script never sees it. Text from the
// API is always set with textContent, never innerHTML, so notes cannot inject markup.
'use strict';

const THEME_KEY = 'hl-theme';
const VIEW_KEY = 'hl-view';

const $ = (sel) => document.querySelector(sel);

const state = {
  me: null,              // the signed-in member
  household: null,
  members: new Map(),    // id -> member
  categories: [],
  categoryById: new Map(),
  today: '',             // YYYY-MM-DD in the household's timezone
  month: '',             // YYYY-MM being viewed
  day: '',               // YYYY-MM-DD picked in the calendar, or '' for the whole month
  view: localStorage.getItem(VIEW_KEY) === 'calendar' ? 'calendar' : 'list',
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
  state.day = '';
  closeCalendar();

  const { categories } = await api('/api/v1/categories');
  state.categories = categories;
  state.categoryById = new Map(categories.map((c) => [c.id, c]));

  const accountBtn = $('#account-btn');
  accountBtn.hidden = !state.me.username;
  accountBtn.textContent = state.me.username || '';
  accountBtn.setAttribute('aria-label', `Account: ${state.me.username || ''}`);

  $('#household-chip').textContent = `${state.household.name} · ${state.members.size} ${state.members.size === 1 ? 'member' : 'members'}`;
  setAddDate(state.today);
  $('#add-currency').textContent = state.money.formatToParts(0).find((p) => p.type === 'currency')?.value ?? '';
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
  if (m !== state.month) return; // another month was opened meanwhile
  state.txs = list.transactions;

  $('#month-label').textContent = monthLabel(m);
  renderSummary(month, m === currentMonth ? day : null);
  renderCalendar();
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
  const calendar = state.view === 'calendar';
  for (const b of document.querySelectorAll('[data-view]')) {
    b.setAttribute('aria-pressed', String(b.dataset.view === state.view));
  }
  $('.entries').classList.toggle('wide', calendar);
  $('#month-view').hidden = !calendar;
  if (calendar) renderMonthView();
  const clear = $('#day-clear');
  clear.hidden = !state.day;
  clear.textContent = state.day ? `${dayLabel(state.day)} ✕` : '';
  clear.setAttribute('aria-label', state.day ? `Showing ${dayLabel(state.day)}. Show the whole month` : '');

  const inView = state.txs.filter((t) => !state.day || t.occurred_on === state.day);
  const txs = inView.filter((t) => state.filter === 'all' || t.kind === state.filter);
  if (calendar && !state.day) {
    list.replaceChildren(h('p', { class: 'empty' }, 'Pick a day to see its entries.'));
    return;
  }
  if (txs.length === 0) {
    list.replaceChildren(h('p', { class: 'empty' },
      inView.length > 0 ? 'No entries match this filter.'
        : `No entries ${state.day ? 'on this day' : 'this month'} yet. Choose Add entry to add one.`));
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
  const pills = state.categories
    .filter((c) => c.kind === state.addKind)
    .map((c, i) => h('label', { class: 'pill' },
      h('input', { type: 'radio', name: 'category', value: c.id, checked: i === 0 }),
      h('span', {}, c.name)));
  $('#add-category').replaceChildren(...pills);
}

const daysAgo = (n) => new Date(utc(state.today).getTime() - n * 86_400_000).toISOString().slice(0, 10);

// setAddDate sets the Add entry date and marks Today or Yesterday if it is one.
function setAddDate(day) {
  $('#add-date').value = day;
  for (const b of document.querySelectorAll('[data-days-ago]')) {
    b.setAttribute('aria-pressed', String(daysAgo(Number(b.dataset.daysAgo)) === day));
  }
}

// ---- Calendar --------------------------------------------------------------

function showMonth(month) {
  state.month = month;
  showDay('');
  refresh().catch(handleError);
}

// showDay limits the entries to one day of the current month; '' shows all.
// The Add entry date follows, so a new entry lands on the day being viewed.
function showDay(day) {
  if (day || $('#add-date').value === state.day) setAddDate(day || state.today);
  state.day = day;
}

// The first day of the week where the visitor lives: 1 = Monday ... 7 = Sunday.
function firstWeekday() {
  const locale = new Intl.Locale(navigator.language);
  return (locale.getWeekInfo?.() ?? locale.weekInfo)?.firstDay ?? 1;
}

const pad = (n) => String(n).padStart(2, '0');

// weekdayNames starts at the visitor's first day of the week.
function weekdayNames() {
  const weekday = new Intl.DateTimeFormat(undefined, { weekday: 'short', timeZone: 'UTC' });
  // 2024-01-01 was a Monday.
  return Array.from({ length: 7 }, (_, i) =>
    h('span', {}, weekday.format(utc(`2024-01-${pad(((firstWeekday() - 1 + i) % 7) + 1)}`))));
}

// monthDays lists the dates of the month being viewed.
function monthDays() {
  const [year, month] = state.month.split('-').map(Number);
  return Array.from({ length: new Date(Date.UTC(year, month, 0)).getUTCDate() }, (_, i) => `${state.month}-${pad(i + 1)}`);
}

// leadingBlanks is how many cells come before the 1st in a week-aligned grid.
const leadingBlanks = () => (utc(`${state.month}-01`).getUTCDay() - firstWeekday() + 7) % 7;

// dayButton makes one calendar cell. attrs adds its class and click handler.
function dayButton(day, txs, attrs, ...children) {
  const name = new Intl.DateTimeFormat(undefined, { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' }).format(utc(day));
  return h('button', {
    type: 'button',
    'data-day': day,
    'aria-label': `${name}, ${txs.length} ${txs.length === 1 ? 'entry' : 'entries'}`,
    'aria-pressed': String(day === state.day),
    'aria-current': day === state.today ? 'date' : null,
    ...attrs,
  }, ...children);
}

function kindDots(txs) {
  return ['income', 'expense'].filter((kind) => txs.some((t) => t.kind === kind))
    .map((kind) => h('i', { class: `dot dot-${kind}` }));
}

// shortAmount fits a calendar cell: "12.50", "250K". The list shows it in full.
function shortAmount(minor) {
  const value = minor / 10 ** state.digits;
  return new Intl.NumberFormat(undefined, value >= 10_000
    ? { notation: 'compact', maximumFractionDigits: 1 }
    : { minimumFractionDigits: Number.isInteger(value) ? 0 : state.digits, maximumFractionDigits: state.digits }).format(value);
}

// renderMonthView draws the full calendar, with up to three entries per day.
function renderMonthView() {
  const shown = 3;
  $('#month-week').replaceChildren(...weekdayNames());
  const blanks = (n) => Array.from({ length: n }, () => h('div', { class: 'month-blank' }));
  const days = monthDays();
  const before = leadingBlanks();
  $('#month-days').replaceChildren(
    ...blanks(before),
    ...days.map((day) => {
      const txs = state.txs.filter((t) => t.occurred_on === day && (state.filter === 'all' || t.kind === state.filter));
      // With one too many, "+1 more" would take the same space as the entry.
      const visible = txs.length > shown + 1 ? txs.slice(0, shown) : txs;
      return dayButton(day, txs, {
        class: 'month-day',
        onclick: () => {
          showDay(day === state.day ? '' : day);
          renderCalendar();
          renderEntries();
          $(`#month-days [data-day="${day}"]`).focus(); // the cell was redrawn
        },
      },
      h('span', { class: 'month-num' }, Number(day.slice(8))),
      ...visible.map((t) => {
        const income = t.kind === 'income';
        return h('span', { class: 'month-entry' },
          h('span', {}, t.note || state.categoryById.get(t.category_id)?.name || 'Unknown'),
          h('span', { class: income ? 'c-income' : 'c-expense' }, (income ? '+' : '−') + shortAmount(t.amount)));
      }),
      visible.length < txs.length && h('span', { class: 'month-more' }, `+${txs.length - visible.length} more`),
      h('span', { class: 'month-dots' }, ...kindDots(txs)));
    }),
    ...blanks((7 - ((before + days.length) % 7)) % 7));
}

function renderCalendar() {
  const [year, month] = state.month.split('-').map(Number);
  const currentYear = Number(state.today.slice(0, 4));

  const monthName = new Intl.DateTimeFormat(undefined, { month: 'long', timeZone: 'UTC' });
  $('#cal-month').replaceChildren(...Array.from({ length: 12 }, (_, i) => {
    return h('option', { value: pad(i + 1), selected: i + 1 === month },
      monthName.format(utc(`2026-${pad(i + 1)}-01`)));
  }));
  const last = Math.max(currentYear + 5, year);
  const first = Math.min(currentYear - 10, year);
  $('#cal-year').replaceChildren(...Array.from({ length: last - first + 1 }, (_, i) =>
    h('option', { value: last - i, selected: last - i === year }, last - i)));

  $('#cal-week').replaceChildren(...weekdayNames());
  $('#cal-days').replaceChildren(...monthDays().map((day, i) => {
    const txs = state.txs.filter((t) => t.occurred_on === day);
    const btn = dayButton(day, txs, {
      class: 'cal-day',
      onclick: () => {
        showDay(day === state.day ? '' : day);
        closeCalendar();
        $('#month-btn').focus();
        renderCalendar();
        renderEntries();
      },
    }, i + 1, h('span', { class: 'cal-dots' }, ...kindDots(txs)));
    if (i === 0) btn.style.gridColumnStart = leadingBlanks() + 1;
    return btn;
  }));
}

function openCalendar() {
  $('#calendar').hidden = false;
  $('#month-btn').setAttribute('aria-expanded', 'true');
}

function closeCalendar() {
  $('#calendar').hidden = true;
  $('#month-btn').setAttribute('aria-expanded', 'false');
}

$('#month-btn').addEventListener('click', () => ($('#calendar').hidden ? openCalendar() : closeCalendar()));
// Close on a click elsewhere. composedPath still works if the click redrew the calendar.
document.addEventListener('click', (e) => {
  if (!e.composedPath().includes($('.month-nav'))) closeCalendar();
});
document.addEventListener('keydown', (e) => {
  if (e.key !== 'Escape' || $('#calendar').hidden) return;
  closeCalendar();
  $('#month-btn').focus();
});

for (const id of ['#cal-month', '#cal-year']) {
  $(id).addEventListener('change', () => {
    showMonth(`${$('#cal-year').value}-${$('#cal-month').value}`);
  });
}
$('#cal-today').addEventListener('click', () => {
  state.month = state.today.slice(0, 7);
  showDay(state.today);
  closeCalendar();
  $('#month-btn').focus();
  refresh().catch(handleError);
});
$('#day-clear').addEventListener('click', () => {
  showDay('');
  renderCalendar();
  renderEntries();
});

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
        category_id: $('#add-category input:checked')?.value,
        note: $('#add-note').value,
        occurred_on: $('#add-date').value,
        source: 'web',
      },
    });
    $('#add-amount').value = '';
    $('#add-note').value = '';
    addDialog.close();
    state.month = t.occurred_on.slice(0, 7); // jump to the month the entry landed in
    if (state.day !== t.occurred_on) state.day = '';
    await refresh();
    const cat = state.categoryById.get(t.category_id);
    toast(`Saved ${fmt(t.amount, t.kind === 'income' ? '+' : '-')} · ${cat ? cat.name : ''}`, 'Undo', async () => {
      await api(`/api/v1/transactions/${encodeURIComponent(t.id)}`, { method: 'DELETE' });
      await refresh();
      toast('Entry removed');
    });
  } catch (err) {
    if (err.status === 401) addDialog.close();
    if (err.status === 401 || !addDialog.open) {
      handleError(err);
    } else {
      errBox.textContent = err.message; // a toast would be behind the dialog
      errBox.hidden = false;
    }
  } finally {
    btn.disabled = false;
  }
});

for (const btn of document.querySelectorAll('[data-add-kind]')) {
  btn.addEventListener('click', () => {
    state.addKind = btn.dataset.addKind;
    for (const b of document.querySelectorAll('[data-add-kind]')) {
      b.setAttribute('aria-pressed', String(b === btn));
    }
    $('#add-form').dataset.kind = state.addKind;
    $('#add-save').textContent = `Save ${state.addKind}`;
    renderCategoryOptions();
  });
}

for (const btn of document.querySelectorAll('[data-days-ago]')) {
  btn.addEventListener('click', () => setAddDate(daysAgo(Number(btn.dataset.daysAgo))));
}
$('#add-date').addEventListener('change', (e) => setAddDate(e.target.value));

for (const btn of document.querySelectorAll('[data-view]')) {
  btn.addEventListener('click', () => {
    state.view = btn.dataset.view;
    localStorage.setItem(VIEW_KEY, state.view);
    renderEntries();
  });
}

for (const btn of document.querySelectorAll('[data-filter]')) {
  btn.addEventListener('click', () => {
    state.filter = btn.dataset.filter;
    for (const b of document.querySelectorAll('[data-filter]')) {
      b.setAttribute('aria-pressed', String(b === btn));
    }
    renderEntries();
  });
}

$('#prev-month').addEventListener('click', () => showMonth(shiftMonth(state.month, -1)));
$('#next-month').addEventListener('click', () => showMonth(shiftMonth(state.month, 1)));
const addDialog = $('#add-dialog');

$('#add-btn').addEventListener('click', () => {
  $('#add-error').hidden = true;
  addDialog.showModal();
});
$('#add-close').addEventListener('click', () => addDialog.close());
// Close on a click outside the box. What was typed is kept for next time.
addDialog.addEventListener('pointerdown', (e) => {
  const box = addDialog.getBoundingClientRect();
  const inside = e.clientX >= box.left && e.clientX <= box.right && e.clientY >= box.top && e.clientY <= box.bottom;
  if (e.target === addDialog && !inside) addDialog.close();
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
