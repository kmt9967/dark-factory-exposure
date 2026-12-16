// The operations dashboard. It reads GET /summary and GET /exposures with the ops token and
// shows both together. Everything that comes from the service is written as text.
'use strict';

const ROWS = 50;
const TIMEOUT_MS = 15000;

const byId = (id) => document.getElementById(id);
const ui = {
  form: byId('access'), token: byId('token'), reveal: byId('reveal'), refresh: byId('refresh'),
  retry: byId('retry'), ecosystem: byId('ecosystem'), announce: byId('announce'),
  denied: byId('denied'), deniedText: byId('denied-text'),
  unreachable: byId('unreachable'), unreachableTitle: byId('unreachable-title'),
  unreachableText: byId('unreachable-text'),
  welcome: byId('welcome'), loading: byId('loading'), fleet: byId('fleet'),
  readAt: byId('read-at'), staleTag: byId('stale-tag'),
  list: byId('list'), head: byId('list-head'), rows: byId('rows'),
  count: byId('count'), empty: byId('empty'),
};

// The token of the last Open, held in memory and nowhere else.
let token = null;
// Each read takes the next number; an answer to any but the latest is dropped.
let latest = 0;
let running = null;
// What is on screen: {ecosystem, time}, or null when no fleet is shown.
let shown = null;

ui.form.addEventListener('submit', (event) => {
  event.preventDefault();
  token = ui.token.value.trim();
  ui.refresh.disabled = false;
  clearFleet(); // another token must not be read under what the last one showed
  read();
});
ui.refresh.addEventListener('click', () => read());
ui.retry.addEventListener('click', () => read());
ui.ecosystem.addEventListener('change', () => {
  if (token === null) return;
  clearRows(); // rows of one ecosystem never stand under another's name
  read();
});
ui.reveal.addEventListener('click', () => {
  const show = ui.reveal.getAttribute('aria-pressed') !== 'true';
  ui.reveal.setAttribute('aria-pressed', String(show));
  ui.token.classList.toggle('masked', !show);
});

// read fetches the summary and the rows and shows them together, or says why it cannot.
async function read() {
  const number = ++latest;
  if (running) running.abort();
  const controller = running = new AbortController();
  const timer = setTimeout(() => controller.abort(), TIMEOUT_MS);
  const ecosystem = ui.ecosystem.value;

  ui.denied.hidden = true;
  ui.welcome.hidden = true;
  ui.loading.hidden = false;
  ui.fleet.setAttribute('aria-busy', 'true');

  let outcome;
  try {
    if (token === '') {
      outcome = { denied: 'Enter the ops token, then select Open.' };
    } else {
      const query = ecosystem ? `&ecosystem=${encodeURIComponent(ecosystem)}` : '';
      const [summary, page] = await Promise.all([
        get('/summary', controller.signal),
        get(`/exposures?limit=${ROWS}${query}`, controller.signal),
      ]);
      outcome = judge(summary, page);
    }
  } catch (error) {
    outcome = { failed: controller.signal.aborted ? 'It did not answer in time.' : 'No answer arrived. Check the connection and that the service is running.' };
  }
  clearTimeout(timer);
  if (number !== latest) return; // a newer read owns the screen

  ui.loading.hidden = true;
  ui.fleet.removeAttribute('aria-busy');
  if (outcome.denied) showDenied(outcome.denied);
  else if (outcome.failed) showFailed(outcome.failed, ecosystem);
  else showFleet(outcome.summary, outcome.page, ecosystem);
}

// get returns {status, body}. A token that cannot be put in a header is nobody's token.
async function get(path, signal) {
  if (/[\u0000-\u001f\u007f]/.test(token)) return { status: 401 };
  // A header carries bytes; this sends the token's UTF-8 bytes as they are.
  const bytes = String.fromCharCode(...new TextEncoder().encode(token));
  const response = await fetch(path, {
    signal, cache: 'no-store', headers: { Authorization: `Bearer ${bytes}` },
  });
  if (!response.ok) return { status: response.status };
  return { status: response.status, body: parse(await response.text()) };
}

// Days and risk can be larger than a JavaScript number holds exactly, so they stay text.
// Ids, packages and versions cannot contain a quote, so the pattern only meets field names.
function parse(text) {
  return JSON.parse(text.replace(/"(day|fix_by|opened_day|risk|accepted_until)":(\d+)/g, '"$1":"$2"'));
}

function judge(summary, page) {
  const statuses = [summary.status, page.status];
  if (statuses.includes(401)) {
    return { denied: 'The service does not know this token. Check it and select Open again.' };
  }
  if (statuses.includes(403)) {
    return { denied: 'This token belongs to another caller. Only the ops token opens the dashboard.' };
  }
  const bad = statuses.find((status) => status !== 200);
  if (bad) return { failed: `It answered with status ${bad}.` };
  return { summary: summary.body, page: page.body };
}

function showDenied(message) {
  clearFleet();
  hideUnreachable();
  ui.deniedText.textContent = message;
  ui.denied.hidden = false;
}

// hideUnreachable keeps a keyboard user's place: "Try again" goes away with its banner.
function hideUnreachable() {
  if (ui.unreachable.contains(document.activeElement)) ui.refresh.focus();
  ui.unreachable.hidden = true;
}

// A failure that says nothing about the token: what was read before stays, marked as old.
function showFailed(reason, ecosystem) {
  ui.unreachableTitle.textContent = 'The fleet could not be read.';
  if (shown) {
    ui.unreachableText.textContent = `${reason} The figures below were read at ${shown.time} and may be out of date.`;
    ui.staleTag.hidden = false;
    ui.fleet.classList.add('stale');
    if (shown.ecosystem !== ecosystem) {
      ui.empty.textContent = 'The exposures of this ecosystem could not be read.';
      ui.empty.hidden = false;
    }
  } else {
    ui.unreachableText.textContent = reason;
  }
  ui.unreachable.hidden = false;
}

function showFleet(summary, page, ecosystem) {
  const time = new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  shown = { ecosystem, time };

  byId('day').textContent = summary.day;
  byId('open').textContent = summary.open_exposures;
  byId('overdue').textContent = summary.overdue;
  byId('exploited').textContent = summary.exploited_open;
  byId('risk').textContent = summary.risk;
  byId('tile-exploited').classList.toggle('alarm', summary.exploited_open > 0);
  byId('tile-overdue').classList.toggle('alarm', summary.overdue > 0);

  const today = BigInt(summary.day);
  ui.rows.replaceChildren(...page.exposures.slice(0, ROWS).map((e) => row(e, today)));
  describe(summary, page, ecosystem);

  ui.readAt.textContent = `Read at ${time}`;
  ui.staleTag.hidden = true;
  ui.fleet.classList.remove('stale');
  hideUnreachable();
  ui.fleet.hidden = false;
  ui.announce.textContent = `Day ${summary.day}: ${count(summary.open_exposures, 'open exposure')}, ` +
    `${summary.overdue} overdue, ${summary.exploited_open} exploited.`;
}

const count = (n, noun) => `${n} ${noun}${n === 1 ? '' : 's'}`;

// describe says how much of the list is shown, or why it is empty.
function describe(summary, page, ecosystem) {
  const where = ecosystem ? ` in ${ecosystem}` : '';
  const n = page.exposures.length;
  ui.list.hidden = n === 0;
  ui.empty.hidden = n !== 0;
  if (n === 0) {
    ui.count.textContent = '';
    if (summary.open_exposures === 0) {
      ui.empty.textContent = 'No open exposures. Nothing the fleet runs is inside an advisory’s range.';
    } else {
      ui.empty.textContent = `No open exposures${where}. ${summary.open_exposures} open in other ecosystems.`;
    }
  } else if (!page.has_more) {
    ui.count.textContent = `${count(n, 'open exposure')}${where}, by deployment and advisory.`;
  } else if (ecosystem) {
    ui.count.textContent = `Showing the first ${n} open exposures${where}, by deployment and advisory. There are more.`;
  } else {
    ui.count.textContent = `Showing the first ${n} of ${summary.open_exposures} open exposures, by deployment and advisory. Choose an ecosystem to narrow the list.`;
  }
}

function element(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

// cell is one column of a row: a label for narrow screens, then the content.
// A short id breaks at its hyphens; a long one fills its lines, or it would run very tall.
function identifier(id) {
  return element('span', id.length > 24 ? 'id long' : 'id', id);
}

function cell(column, label, ...content) {
  const node = element('span', `cell cell-${column}`);
  node.setAttribute('role', 'cell');
  node.append(element('span', 'label', label), ...content);
  return node;
}

// broughtBy names what a team would change to get at the package: the packages nothing else
// there requires that reach it. Nothing to add when that is the package itself and no other.
function broughtBy({ package: name, via }) {
  if (via.length === 0 || (via.length === 1 && via[0] === name)) return [];
  return [element('span', 'note', `Brought in by ${via.join(', ')}`)];
}

function row(exposure, today) {
  const id = `exposure-${exposure.deployment_id}/${exposure.advisory_id}`;
  const value = (suffix, text, className) => {
    const node = element('span', className, text);
    node.dataset.testid = `${id}-${suffix}`;
    return node;
  };
  const state = exposure.exploited ? 'exploited' : exposure.overdue ? 'overdue' : 'open';
  const marks = { exploited: '▲', overdue: '◆', open: '○' };

  const node = element('div', `row ${state}`);
  node.setAttribute('role', 'row');
  node.dataset.testid = id;

  const mark = element('span', `mark mark-${state}`, marks[state]);
  mark.setAttribute('aria-hidden', 'true');
  const badge = element('span', `badge badge-${state}`);
  badge.append(mark, value('state', state));
  const stateContent = [badge];
  // The state names only the worse of the two, so say when both hold.
  if (exposure.exploited && exposure.overdue) stateContent.push(element('span', 'note late', 'also overdue'));
  // An accepted exposure is open but nothing is asked of anyone, so its days over are no alarm.
  const accepted = exposure.accepted_until !== null;
  if (accepted) stateContent.push(element('span', 'note', `Accepted until day ${exposure.accepted_until}`));

  const left = BigInt(exposure.fix_by) - today;
  const when = left > 1n ? `${left} days left` : left === 1n ? '1 day left' : left === 0n ? 'due today' :
    left === -1n ? '1 day over' : `${-left} days over`;

  node.append(
    cell('deployment', 'Deployment', identifier(exposure.deployment_id)),
    cell('advisory', 'Advisory', identifier(exposure.advisory_id)),
    cell('package', 'Package', value('package', `${exposure.ecosystem} ${exposure.package}`), ...broughtBy(exposure)),
    cell('version', 'Runs version', value('version', exposure.version, 'code')),
    cell('due', 'Fix by day', value('due', exposure.fix_by, 'number'),
      element('span', left < 0n && !accepted ? 'note late' : 'note', when)),
    cell('state', 'State', ...stateContent),
  );
  return node;
}

function clearRows() {
  ui.rows.replaceChildren();
  ui.list.hidden = true;
  ui.empty.hidden = true;
  ui.count.textContent = '';
}

// clearFleet takes every figure and row out of the page, not only out of sight.
function clearFleet() {
  shown = null;
  clearRows();
  for (const id of ['day', 'open', 'overdue', 'exploited', 'risk']) byId(id).textContent = '';
  ui.readAt.textContent = '';
  ui.announce.textContent = '';
  ui.fleet.hidden = true;
  ui.fleet.classList.remove('stale');
  ui.staleTag.hidden = true;
  ui.unreachable.hidden = true;
}
