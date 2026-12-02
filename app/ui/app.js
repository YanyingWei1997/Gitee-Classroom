// 入口：共享工具、视图切换、启动路由。视图逻辑在 wizard.js / home.js。
import {Call, Events} from '/wails/runtime.js';

export const $ = id => document.getElementById(id);
export const rpc = (name, ...args) => Call.ByName('main.Service.' + name, ...args);
export const asText = e => typeof e === 'string' ? e : (e?.message || '操作未完成');
export const eventText = e => String(Array.isArray(e.data) ? e.data[0] : e.data);

// 本次会话的全局状态
export const session = { user: '', group: null, repos: [], offline: false, view: 'connect' };

let busy = false;
export const isBusy = () => busy;
export async function run(action) {
  if (busy) return;
  busy = true;
  document.querySelectorAll('main button').forEach(el => { if (!el.closest('dialog')) el.disabled = true; });
  try { await action(); }
  catch (e) { const m = asText(e); note(m, true); log(m, 'error'); }
  finally {
    busy = false;
    document.querySelectorAll('main button').forEach(el => { el.disabled = false; });
  }
}

export function note(text, error = false) {
  $('notice').textContent = text;
  $('notice').classList.toggle('err', error);
}
export function log(text, status = '') {
  const d = document.createElement('div');
  if (status === 'success' || status === 'failure') {
    d.className = `git-result ${status}`;
    const badge = document.createElement('span');
    badge.className = 'git-result-label';
    badge.textContent = status === 'success' ? '成功' : '失败';
    const message = document.createElement('span');
    message.textContent = text;
    d.append(badge, message);
  } else {
    d.textContent = text;
    if (status === 'error') d.className = 'err';
  }
  const el = $('log');
  if (el.childElementCount === 1 && el.firstElementChild.classList.contains('muted')) el.replaceChildren();
  el.append(d);
  while (el.childElementCount > 160) el.firstElementChild.remove();
  el.scrollTop = el.scrollHeight;
}
export function resetLog() {
  $('log').replaceChildren();
  log('这里会显示 Git 命令和对应的中文解释。');
  $('log').firstElementChild.className = 'muted';
}

export function ask(title, text, body, ok, focusInput = false) {
  const dialog = $('modal');
  $('dialogTitle').textContent = title;
  $('dialogText').textContent = text;
  $('dialogBody').replaceChildren(...(body ? [body] : []));
  $('dialogOK').textContent = ok || '确认';
  return new Promise(resolve => {
    dialog.addEventListener('close', () => {
      $('dialogBody').replaceChildren();
      resolve(dialog.returnValue === 'yes');
    }, {once: true});
    dialog.returnValue = 'cancel';
    dialog.showModal();
    dialog.querySelector('.dialog-content').scrollTop = 0;
    const input = focusInput && body && (body.matches('input') ? body : body.querySelector('input, select'));
    (input || $('dialogCancel')).focus();
  });
}
export function preformatted(text) {
  const pre = document.createElement('pre');
  pre.className = 'files path-text';
  pre.textContent = text;
  return pre;
}

export const visibilityLabel = visibility => visibility === 'public' ? '公有' : '私有';

function visibilityHint(visibility) {
  return visibility === 'public' ? '任何人都可以查看仓库内容和提交历史。' : '只有你和有权限的成员可以查看仓库。';
}

export function visibilityChoice() {
  const field = document.createElement('label');
  field.className = 'visibility-field';
  const label = document.createElement('strong');
  label.textContent = '仓库可见性';
  const select = document.createElement('select');
  select.setAttribute('aria-label', label.textContent);
  select.append(new Option('私有仓库', 'private'), new Option('公有仓库', 'public'));
  const hint = document.createElement('small');
  hint.className = 'hint';
  hint.setAttribute('aria-live', 'polite');
  const update = () => { hint.textContent = visibilityHint(select.value); };
  select.onchange = update;
  update();
  field.append(label, select);
  const body = document.createElement('div');
  body.className = 'visibility-choice';
  body.append(field, hint);
  return { body, select };
}

export function commitNoteField(value = '', onInput = () => {}) {
  const label = document.createElement('label');
  label.className = 'commit-note';
  const title = document.createElement('strong');
  title.textContent = '本次改了什么（可选）';
  const input = document.createElement('input');
  input.type = 'text';
  input.maxLength = 100;
  input.value = value;
  input.placeholder = '例如：修正图表单位';
  input.oninput = () => onInput(input.value);
  input.onkeydown = event => {
    if (event.key !== 'Enter' || event.isComposing || event.keyCode === 229) return;
    event.preventDefault();
    $('dialogOK').click();
  };
  const hint = document.createElement('small');
  hint.className = 'hint';
  hint.textContent = '说明会随这次改动保存，请勿填写个人资料或密钥。';
  label.append(title, input, hint);
  return {body: label, input};
}

export async function confirmUpload(dir, name, groupNote = null) {
  const preview = await rpc('PreviewUpload', dir, name);
  const body = document.createElement('div');
  const visibility = preview.create ? visibilityChoice() : null;
  if (visibility) body.append(visibility.body);
  const files = preview.files?.length ? preview.files.join('\n') : '没有新的文件改动。尚未上传的本地提交仍会上传。';
  const checklist = document.createElement('p');
  checklist.className = 'hint';
  checklist.textContent = '请核对待上传内容，移除个人资料和密钥。';
  const message = groupNote && preview.files?.length ? commitNoteField(groupNote.value, groupNote.onInput) : null;
  body.append(checklist);
  if (message) body.append(message.body);
  body.append(preformatted(files));
  const title = preview.create ? '创建仓库并上传' : `上传到${visibilityLabel(preview.visibility)}仓库`;
  const target = `${dir}\n→ ${preview.target}`;
  const description = preview.create ? target : `${target}。${visibilityHint(preview.visibility)}`;
  if (!await ask(title, description, body, preview.create ? '创建并上传' : '确认上传')) return null;
  const confirmed = {...preview, visibility: visibility?.select.value ?? preview.visibility};
  note('正在上传…');
  await rpc('UploadConfirmed', dir, name, message?.input.value.trim() || '', confirmed);
  return confirmed;
}

export function setUser(login) {
  session.user = login || '';
  $('badge').textContent = session.user ? '码云已连接 · ' + session.user : '未连接码云';
  $('badge').classList.toggle('connected', !!session.user);
}

const VIEWS = ['connect', 'fetch', 'home'];
export function show(view) {
  session.view = view;
  for (const v of VIEWS) $('view-' + v).hidden = v !== view;
  const at = VIEWS.indexOf(view);
  document.querySelectorAll('#stepbar .step').forEach((el, i) => {
    el.classList.toggle('on', i === at);
    el.classList.toggle('done', i < at);
    if (i === at) el.setAttribute('aria-current', 'step');
    else el.removeAttribute('aria-current');
  });
  note('');
  if (view === 'home') refreshHomeView?.();
  if (view === 'fetch') refreshFetchView?.();
}

// 视图模块注册的重绘钩子
export let refreshHomeView = null;
export let refreshFetchView = null;
export function onHomeRefresh(fn) { refreshHomeView = fn; }
export function onFetchRefresh(fn) { refreshFetchView = fn; }

Events.On('classroom:log', e => log(eventText(e)));
Events.On('classroom:git-success', e => log(eventText(e), 'success'));
Events.On('classroom:git-failure', e => log(eventText(e), 'failure'));
Events.On('classroom:notice', e => note(eventText(e), true));
// 托盘"换人"：整页重载，清掉各模块的内存缓存（含上一位学生的仓库列表）。
Events.On('classroom:reset', () => location.reload());

$('quit').onclick = () => run(async () => {
  if (await ask('彻底退出码云助手？', '本地文件和码云仓库不会被删除；下次打开会回到本次状态。', null, '退出')) await rpc('Quit');
});
$('clearlog').onclick = resetLog;

// 由入口模块在页面处理器注册后恢复会话。
export function start() {
  return run(async () => {
    const oauthAvailable = await rpc('OAuthAvailable').catch(() => false);
    $('oauthMethod').hidden = !oauthAvailable;
    $('tokenMethod').classList.toggle('token-fallback', oauthAvailable);
    $('tokenLogin').classList.toggle('blue', !oauthAvailable);
    $('tokenLogin').classList.toggle('soft', oauthAvailable);
    const r = await rpc('Resume');
    if (r.mode === 'home') {
      setUser(r.user);
      session.group = r.group?.full_name ? r.group : null;
      session.repos = r.repos || [];
      session.offline = !!r.offline;
      show('home');
    } else {
      show('connect');
      if (r.reason) note(r.reason, true);
    }
  });
}
