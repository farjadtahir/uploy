'use strict';
// Server text is only ever placed with textContent, never as HTML.
const key = location.hash.slice(1) || sessionKey();
function sessionKey() { try { return sessionStorage.getItem('uploy-key') || ''; } catch { return ''; } }
try { if (key) sessionStorage.setItem('uploy-key', key); } catch {}
history.replaceState(null, '', '/');

const $ = id => document.getElementById(id);
function el(tag, text, cls) {
  const e = document.createElement(tag);
  if (text !== undefined) e.textContent = text;
  if (cls) e.className = cls;
  return e;
}
async function get(path) {
  const res = await fetch('/api/' + path, { headers: { Authorization: 'Bearer ' + key } });
  const text = await res.text();
  let body;
  try { body = JSON.parse(text); } catch { body = { error: text.trim() }; }
  if (!res.ok) throw new Error([body.error, body.next].filter(Boolean).join('. '));
  return body;
}
function table(head, rows) {
  const t = el('table'), top = el('tr');
  head.forEach(h => top.append(el('th', h)));
  t.append(top);
  rows.forEach(cells => {
    const tr = el('tr');
    cells.forEach(c => { const td = el('td'); td.append(c instanceof Node ? c : String(c)); tr.append(td); });
    t.append(tr);
  });
  const wrap = el('div', undefined, 'scroll');
  wrap.append(t);
  return wrap;
}
// The whole text stays available as a tooltip.
function short(text) {
  const e = el('span', text.length > 60 ? text.slice(0, 59) + '…' : text);
  e.title = text;
  return e;
}
const when = at => { const d = new Date(at); return isNaN(d) ? at : d.toLocaleString(); };
const fail = e => el('p', e.message, 'error');

let project, current;

function select(t) {
  current = t.name;
  document.querySelectorAll('nav button').forEach(b => b.setAttribute('aria-current', b.dataset.name === t.name));
  ['details', 'planCard', 'releaseCard'].forEach(id => $(id).hidden = false);
  $('name').textContent = t.name;
  $('facts').replaceChildren();
  [['Method', t.method.toUpperCase()], ['Server', t.server], ['Folder', t.path], ['Protected', t.protected ? 'Yes' : 'No']]
    .forEach(([k, v]) => $('facts').append(el('dt', k), el('dd', v)));
  $('commands').replaceChildren(...['deploy', 'rollback'].map(verb => command('uploy ' + verb + ' ' + t.name)));
  $('plan').replaceChildren();
  $('planNote').textContent = project.builds ? 'Build commands are not run here, so the files may differ from a real deploy.' : '';
  releases();
}

function command(text) {
  const row = el('div', undefined, 'command'), copy = el('button', 'Copy');
  copy.type = 'button';
  copy.onclick = async () => {
    try { await navigator.clipboard.writeText(text); copy.textContent = 'Copied'; }
    catch { copy.textContent = 'Select and copy'; }
  };
  row.append(el('code', text), copy);
  return row;
}

async function releases() {
  const target = current;
  $('releases').replaceChildren(el('p', 'Reading from the server…', 'note'));
  let out;
  try {
    const { releases: list } = await get('releases?target=' + encodeURIComponent(target));
    list.sort((a, b) => b.id.localeCompare(a.id));
    out = list.length === 0 ? el('p', 'Nothing has been deployed yet.', 'note')
      : table(['Release', 'Deployed', 'Commit', 'By', 'Files', ''], list.map(r => [
          r.id, when(r.at), (r.commit || '') + (r.dirty ? ' with edits' : ''), r.by || '', r.files,
          r.current ? el('span', 'Live', 'chip live') : '']));
  } catch (e) { out = fail(e); }
  if (target === current) $('releases').replaceChildren(out);
}

async function compare() {
  const target = current;
  $('compare').disabled = true;
  $('plan').replaceChildren(el('p', 'Comparing…', 'note'));
  let out = [];
  try {
    const p = await get('plan?target=' + encodeURIComponent(target));
    const c = p.changes;
    const counts = el('p', undefined, 'counts');
    counts.append(el('span', '+ ' + c.added.length + ' added', 'add'),
      el('span', '~ ' + c.changed.length + ' changed', 'change'),
      el('span', '− ' + c.removed.length + ' removed', 'remove'));
    out.push(counts);
    const files = [];
    [['−', 'remove', c.removed], ['~', 'change', c.changed], ['+', 'add', c.added]].forEach(([mark, cls, list]) =>
      list.forEach(f => files.push(el('li', mark + ' ' + f, cls))));
    if (files.length) {
      const ul = el('ul', undefined, 'files');
      ul.append(...files.slice(0, 200));
      if (files.length > 200) ul.append(el('li', 'and ' + (files.length - 200) + ' more'));
      out.push(ul);
    }
    const run = [...(p.before_activate || []), ...(p.after_activate || [])];
    if (run.length) {
      const ol = el('ol');
      run.forEach(x => { const li = el('li'); li.append(el('code', x.run)); ol.append(li); });
      out.push(el('h3', 'Commands on the server'), ol);
    }
    if (p.missing_env) out.push(el('p', 'The server has no .env file yet.', 'error'));
    if (p.unfinished_deploy) out.push(el('p', 'An earlier deploy did not finish.', 'error'));
  } catch (e) { out = [fail(e)]; }
  $('compare').disabled = false;
  if (target === current) $('plan').replaceChildren(...out);
}

async function start() {
  try {
    project = await get('project');
  } catch (e) {
    $('error').textContent = e.message;
    $('error').hidden = false;
    return;
  }
  $('main').hidden = false;
  $('project').textContent = project.project;
  $('recipe').textContent = project.recipe;
  $('recipe').hidden = false;
  $('targets').replaceChildren(...project.targets.map(t => {
    const b = el('button');
    b.type = 'button';
    b.dataset.name = t.name;
    b.append(el('span', t.name), el('small', t.method.toUpperCase() + (t.protected ? ' · protected' : '')));
    b.onclick = () => select(t);
    return b;
  }));
  $('compare').onclick = compare;
  $('reload').onclick = releases;
  if (project.targets.length) select(project.targets[0]); else $('empty').hidden = false;
  try {
    const { entries } = await get('log');
    $('log').replaceChildren(entries.length === 0 ? el('p', 'Nothing recorded yet.', 'note')
      : table(['When', 'By', 'Action', 'Target', 'Result'],
          entries.map(e => [when(e.time), e.via, e.action.replaceAll('_', ' '), e.target || '', short(e.result)])));
    $('log').firstChild.classList.add('log');
  } catch (e) { $('log').replaceChildren(fail(e)); }
}
start();
