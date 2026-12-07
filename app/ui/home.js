// 第 3 步：项目首页（多仓库卡片）。
import {$, rpc, run, note, show, session, onHomeRefresh, ask, preformatted, commitNoteField, confirmUpload, visibilityChoice, visibilityLabel} from './app.js';
import {openAssignmentBranch} from './wizard.js';
import {showContributionReport} from './group-report.js';

const LOCAL_LABEL = {clean: '本机：没有待保存的文件改动', dirty: '本机：有待保存的文件改动', merging: '本机：合并尚未完成', missing: '本机：文件夹不见了', notgit: '本机：不是有效的 Git 仓库'};
const SYNC_LABEL = {
  checking: '正在核对', uptodate: '与本机保存的版本一致',
  ahead: '尚未包含本机保存的改动', behind: '有新版本，已包含本机保存的改动',
  diverged: '有新版本，本机也有尚未同步的改动', different: '版本不同，暂时无法确认是否已同步',
  unknown: '暂时无法核对',
};
const groupNotes = new Map();
const noteKey = card => card.name + '\n' + card.path;
function groupNote(card) {
  const key = noteKey(card);
  return {value: groupNotes.get(key) || '', onInput: value => groupNotes.set(key, value)};
}
function setSync(card, state) {
  const el = card.querySelector('.remote-status');
  el.dataset.state = state;
  el.textContent = `码云默认分支：${SYNC_LABEL[state] || SYNC_LABEL.unknown}`;
}

async function refreshHome() {
  const v = await rpc('HomeStatus');
  session.repos = [];
  $('offlineBanner').hidden = !v.offline;
  session.offline = !!v.offline;
  const host = $('homeCards');
  $('checkSync').hidden = !v.cards?.some(card => ['clean', 'dirty', 'merging'].includes(card.local));
  host.replaceChildren();
  if (!v.cards?.length) {
    const empty = document.createElement('div');
    empty.className = 'panel repo-empty';
    const title = document.createElement('h2');
    title.textContent = '这台电脑还没有关联项目';
    const hint = document.createElement('p');
    hint.className = 'hint';
    hint.textContent = '上传本机文件夹，或从码云下载已有仓库。';
    const actions = document.createElement('div');
    actions.className = 'card-actions';
    const upload = document.createElement('button');
    upload.className = 'blue';
    upload.textContent = '上传本机项目';
    upload.onclick = () => openAssignmentBranch('first');
    const download = document.createElement('button');
    download.className = 'soft';
    download.textContent = '从码云下载';
    download.onclick = () => openAssignmentBranch('return');
    actions.append(upload, download);
    empty.append(title, hint, actions);
    host.append(empty);
    return;
  }
  const cards = v.cards.map(renderCard);
  host.append(...cards);
  // 仅更新本次渲染的卡片，上一轮请求返回时不会改写新卡片。
  rpc('CheckRemote').then(marks => {
    if (!cards[0].isConnected) return;
    for (const card of cards) setSync(card, marks?.[card.dataset.repo] || 'unknown');
    if (Object.values(marks || {}).some(state => state !== 'unknown')) {
      session.offline = false;
      $('offlineBanner').hidden = true;
    }
  }).catch(() => cards.forEach(card => setSync(card, 'unknown')));
}

function renderCard(card) {
  const el = $('repoCardTemplate').content.firstElementChild.cloneNode(true);
  el.dataset.repo = `${card.kind}/${card.name}`;
  el.querySelector('.card-name').textContent = card.name;
  const kind = el.querySelector('.kind-tag');
  kind.textContent = card.kind === 'group' ? '小组' : '个人';
  kind.classList.toggle('group', card.kind === 'group');
  el.querySelector('.card-path').textContent = card.path;
  const local = el.querySelector('.local-state');
  local.dataset.state = card.local;
  local.textContent = LOCAL_LABEL[card.local] || card.local;
  const remote = el.querySelector('.remote-status');
  remote.hidden = !['clean', 'dirty', 'merging'].includes(card.local);
  setSync(el, 'checking');
  const last = el.querySelector('.last-upload');
  last.hidden = !card.last_upload;
  if (card.last_upload) last.textContent = '本机上次上传：' + card.last_upload.slice(0, 16).replace('T', ' ');
  if (card.local === 'missing') {
    const again = document.createElement('button');
    again.className = 'soft';
    again.textContent = '重新取回';
    again.onclick = () => show('fetch');
    el.querySelector('.card-controls').replaceChildren(again);
    return el;
  }
  el.querySelector('.card-upload').onclick = () => run(() => uploadFlow(card));
  el.querySelector('.card-pull').onclick = () => run(() => pullFlow(card));
  el.querySelector('.card-history').onclick = () => run(async () => {
    const details = await rpc('History', card.path);
    const description = `${card.path}\n本机最近 10 条提交。查看新记录前，请先下载最新版本。`;
    await ask('本地历史版本', description, preformatted(details || '还没有保存过本地版本。'), '关闭');
  });
  const exportButton = el.querySelector('.card-export');
  exportButton.hidden = !card.can_export;
  if (card.can_export) exportButton.onclick = () => run(() => showContributionReport(card));
  el.querySelector('.card-diff').onclick = () => run(async () => {
    await rpc('Status', card.path);
    note('已查看文件改动，详情见操作记录。');
    $('log').scrollIntoView({block: 'nearest'});
  });
  el.querySelector('.card-save').onclick = () => run(async () => {
    const files = await rpc('PreviewSave', card.path);
    if (!files.length) { note('没有需要保存的文件改动。'); return; }
    const draft = card.kind === 'group' ? groupNote(card) : null;
    const message = draft ? commitNoteField(draft.value, draft.onInput) : null;
    const body = document.createElement('div');
    if (message) body.append(message.body);
    body.append(preformatted(files.join('\n')));
    if (!await ask('仅保存到本机？', card.path + '。这一步不会上传到码云。', body, '保存版本')) return;
    await rpc('SaveLocal', card.path, message?.input.value.trim() || '', files);
    groupNotes.delete(noteKey(card));
    note('版本已保存到本机，尚未上传。更换电脑或离开机房前请上传。');
    await refreshHome();
  });
  return el;
}

async function uploadFlow(card) {
  note('正在核对文件和目标仓库…');
  let uploaded;
  try {
    uploaded = await confirmUpload(card.path, card.name, card.kind === 'group' ? groupNote(card) : null);
  } catch (error) {
    // 推送失败可能已有一个仅在本机的提交；重新查状态但保留原报错。
    await refreshHome().catch(() => {});
    throw error;
  }
  if (!uploaded) { note('已取消上传。'); return; }
  groupNotes.delete(noteKey(card));
  note(`已上传到${visibilityLabel(uploaded.visibility)}仓库 ${uploaded.target}。`);
  await refreshHome();
}

async function pullFlow(card) {
  note('正在检查码云上的版本…');
  const r = await rpc('PullV2', card.path);
  if (r.state === 'conflict') {
    note(r.message);
    try { await resolveConflicts(card, r.conflicts || []); }
    finally { await refreshHome(); }
    return;
  }
  note(r.message, r.state === 'blocked');
  await refreshHome();
}

// 冲突三选一：逐个文件让学生选保留哪个版本，全部选完完成合并。
async function resolveConflicts(card, files) {
  for (const f of files) {
    const body = document.createElement('div');
    body.className = 'choice-list';
    const opts = [
      ['mine', '保留我的', '用我改的版本，组员的这处改动不采用'],
      ['theirs', '用组员的', '用组员提交的版本，放弃我这处改动'],
      ['both', '两个都要', '两段都留下，我自己再删改'],
    ];
    for (const [value, label, desc] of opts) {
      const row = document.createElement('label');
      row.className = 'choice-option';
      const c = document.createElement('input');
      c.type = 'radio';
      c.name = 'resolve';
      c.value = value;
      if (value === 'mine') c.checked = true;
      const text = document.createElement('span');
      const strong = document.createElement('strong');
      strong.textContent = label;
      const small = document.createElement('small');
      small.textContent = desc;
      text.append(strong, small);
      row.append(c, text);
      body.append(row);
    }
    const ok = await ask('这处文件你和组员改了同一个地方', f + ' —— 选一个保留哪个版本：', body, '确定', true);
    if (!ok) {
      note('已暂停。合并还没完成：选好文件后再点一次「下载最新版本」。', true);
      return;
    }
    const choice = body.querySelector('input:checked')?.value || 'mine';
    await rpc('ResolveConflict', card.path, f, choice);
  }
  await rpc('FinishMerge', card.path);
  note('已合并组员的改动。请检查本机结果，再点「上传项目」。');
}

onHomeRefresh(refreshHome);

$('checkSync').onclick = () => run(refreshHome);
$('addRepo').onclick = () => show('fetch');
$('goGroupHome').onclick = () => openAssignmentBranch('group');
$('logout').onclick = () => run(async () => {
  if (await ask('换人？', '会清除这台电脑上的登录和已选目录，下一位使用者可以登录自己的码云账号。', null, '换人')) {
    await rpc('Logout');
    location.reload();
  }
});
$('create').onclick = () => run(async () => {
  const field = document.createElement('input');
  field.setAttribute('aria-label', '新仓库名称');
  field.placeholder = '例如 python-lab-02';
  field.onkeydown = e => { if (e.key === 'Enter') { e.preventDefault(); $('dialogOK').click(); } };
  const {body: visibility, select} = visibilityChoice();
  const body = document.createElement('div');
  body.append(field, visibility);
  if (!await ask('新建空仓库', '创建后可在「添加项目 → 上传本机项目」选中文件夹，填写该仓库名并上传。', body, '新建仓库', true)) return;
  const n = field.value.trim();
  if (!n) throw Error('请填写仓库名。');
  await rpc('CreateEmptyWithVisibility', n, select.value);
  note(`已新建${visibilityLabel(select.value)}仓库 ${session.user}/${n}。`);
});
