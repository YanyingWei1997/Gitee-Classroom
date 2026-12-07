// 引导流前两步：连接码云（connect）与选择项目（fetch）。
import {$, rpc, run, note, log, ask, setUser, show, session, eventText, onFetchRefresh, asText, confirmUpload, visibilityChoice, visibilityLabel} from './app.js';
import {Events} from '/wails/runtime.js';

// ---------- 第 1 步：连接码云 ----------

function setWaiting(on) {
  $('oauthWaiting').hidden = !on;
  $('oauthLogin').hidden = on;
}

$('oauthLogin').onclick = () => run(async () => {
  setWaiting(true);
  note('');
  try {
    await rpc('StartOAuthLogin');
  } catch (error) {
    setWaiting(false);
    throw error;
  }
});
async function cancelOAuthWaiting() {
  await rpc('CancelOAuthLogin');
  setWaiting(false);
}

$('oauthCancel').onclick = () => run(cancelOAuthWaiting);
Events.On('classroom:login', e => {
  if (session.view !== 'connect') return;
  const text = eventText(e);
  setWaiting(false);
  if (text.startsWith('ok:')) {
    setUser(text.slice(3));
    log('已连接码云。');
    show('fetch');
  } else if (text.startsWith('err:')) {
    note(text.slice(4), true);
    log(text.slice(4), 'error');
  }
});

$('tokenLogin').onclick = () => run(async () => {
  let token = $('token').value;
  $('token').value = '';
  try {
    await cancelOAuthWaiting();
    setUser((await rpc('Login', token)).login);
  } finally { token = ''; }
  log('已连接码云（令牌登录）。');
  show('fetch');
});
$('token').onkeydown = e => { if (e.key === 'Enter') $('tokenLogin').click(); };
$('tokenPage').onclick = () => run(() => rpc('OpenTokenPage'));

// ---------- 第 2 步：选择项目 ----------

let branch = ''; // "return" | "first" | "group"

function markBranch() {
  document.querySelectorAll('#branchCards .branch').forEach(el => {
    el.classList.toggle('hot', el.dataset.branch === branch);
  });
}

export function openAssignmentBranch(next) {
  branch = next;
  const rendered = session.view === 'fetch' ? renderBranch() : show('fetch');
  const panel = $('fetchBody');
  const heading = panel.querySelector('h2');
  if (heading) {
    heading.tabIndex = -1;
    heading.focus({preventScroll: true});
    if (panel.getBoundingClientRect().bottom > window.innerHeight) {
      heading.scrollIntoView({block: 'start'});
    }
  }
  return rendered;
}

document.querySelectorAll('#branchCards .branch').forEach(el => {
  el.onclick = () => run(() => openAssignmentBranch(el.dataset.branch));
});
$('skipFetch').onclick = () => show('home');
$('openLocal').onclick = () => run(async () => {
  const path = await rpc('ChooseFolder');
  if (path) await openLocalProject(path);
});

async function openLocalProject(path) {
  await rpc('OpenLocalProject', path);
  show('home');
  note('已打开本机副本，可在「我的项目」继续操作。');
}

async function renderBranch() {
  markBranch();
  const host = $('fetchBody');
  host.replaceChildren();
  if (branch === 'return') await renderReturn(host);
  else if (branch === 'first') await renderFirst(host);
  else if (branch === 'group') await renderGroup(host);
}

onFetchRefresh(renderBranch);

// 📦 之前交过：列出本人仓库，多选取回
let repos = null, repoError = false, parent = '';
const selected = new Set();

async function renderReturn(host) {
  const box = document.createElement('div');
  box.className = 'panel fetch-panel';
  box.innerHTML = `
    <div class="panel-head"><div><h2>下载我的仓库</h2><p>选择要下载到本机的仓库，可多选。</p></div></div>
    <div class="fetch-panel-body">
      <div class="search-row"><input id="repoSearch" type="search" placeholder="搜索我的仓库" aria-label="搜索仓库"><button id="repoRefresh" class="text-btn">刷新</button></div>
      <div id="repoList" class="repo-list tall" aria-label="本人仓库"></div>
      <div id="repoHint" class="hint"></div>
      <div class="location"><div><strong>保存到</strong><span id="fetchParent" class="path path-text">未选择位置</span></div><button id="fetchPick">选择位置</button></div>
      <div id="fetchTargets" class="hint targets" tabindex="0" role="region" aria-label="将保存到的目录" hidden></div>
      <div class="download-end"><span id="fetchCount" class="hint">已选 0 个</span><button id="fetchDownload" class="blue">下载所选仓库</button></div>
      <div id="fetchResults" class="results" tabindex="0" role="region" aria-label="下载结果" hidden></div>
      <button id="fetchOpenHome" class="soft" hidden>打开我的项目</button>
    </div>`;
  host.append(box);
  $('repoSearch').oninput = drawRepoList;
  $('repoRefresh').onclick = () => run(loadRepos);
  $('fetchPick').onclick = () => run(async () => {
    const p = await rpc('ChooseSaveFolder');
    if (p) { parent = p; drawReturnState(); }
  });
  $('fetchDownload').onclick = () => run(downloadSelected);
  $('fetchOpenHome').onclick = () => show('home');
  if (repos === null && !repoError) await loadRepos(); else { drawRepoList(); drawReturnState(); }
}

async function loadRepos() {
  repoError = false;
  try {
    repos = (await rpc('ListRepos')).sort((a, b) => a.full_name.localeCompare(b.full_name));
    const available = new Set(repos.map(r => r.full_name.split('/')[1]));
    for (const n of selected) if (!available.has(n)) selected.delete(n);
  } catch (e) { repoError = true; note(asText(e), true); }
  drawRepoList();
}

function drawRepoList() {
  const listEl = $('repoList');
  if (!listEl) return;
  const query = ($('repoSearch')?.value || '').trim().toLowerCase();
  const rows = [];
  for (const r of repos || []) {
    const slug = r.full_name.split('/')[1];
    if (!r.full_name.toLowerCase().includes(query) && !(r.name || '').toLowerCase().includes(query)) continue;
    const label = document.createElement('label');
    label.className = 'choice';
    const c = document.createElement('input');
    c.type = 'checkbox';
    c.checked = selected.has(slug);
    c.setAttribute('aria-label', r.full_name);
    c.onchange = () => { if (c.checked) selected.add(slug); else selected.delete(slug); drawReturnState(); };
    const t = document.createElement('strong'); t.textContent = slug;
    const visibility = document.createElement('small');
    visibility.textContent = visibilityLabel(r.private ? 'private' : 'public');
    label.append(c, t, visibility);
    rows.push(label);
  }
  listEl.replaceChildren(...rows);
  drawReturnState();
}

function drawReturnState() {
  if (!$('repoHint')) return;
  $('repoHint').textContent = repoError ? '仓库列表读取失败，可以刷新重试。'
    : repos === null ? '正在读取仓库…'
    : !repos.length ? '你的码云上还没有仓库。可以选「上传本机项目」或「暂不下载」。'
    : selected.size > 30 ? '一次最多下载 30 个。'
    : '每个仓库会保存到同名子文件夹，不覆盖已有文件。';
  $('fetchParent').textContent = parent || '未选择位置';
  $('fetchCount').textContent = '已选 ' + selected.size + ' 个';
  $('fetchDownload').disabled = !selected.size || selected.size > 30;
  const t = $('fetchTargets');
  t.replaceChildren();
  t.hidden = !(parent && selected.size);
  if (!t.hidden) {
    // 保存位置是后端返回的绝对路径。POSIX 的目录名也可能以反斜杠结尾。
    const separator = parent.startsWith('/') ? '/' : '\\';
    const prefix = parent.endsWith(separator) ? parent : parent + separator;
    for (const n of selected) {
      const line = document.createElement('div');
      line.className = 'path-text';
      line.textContent = prefix + n;
      t.append(line);
    }
  }
}

async function downloadSelected() {
  const names = [...selected];
  if (!parent) {
    const p = await rpc('ChooseSaveFolder');
    if (!p) { note('已取消，没有下载。'); return; }
    parent = p;
    drawReturnState();
  }
  await rpc('PlanDownload', parent, names);
  note('正在下载 ' + names.length + ' 个仓库…');
  const rows = await rpc('Download', parent, names);
  const ready = rows.filter(row => !row.reason && (row.path || row.can_update));
  for (const row of ready) {
    const selectedName = names.find(name => name.toLowerCase() === row.repo.toLowerCase());
    selected.delete(selectedName);
  }
  drawRepoList();
  if (ready.length && ready.length === rows.length) {
    show('home');
    note(ready.every(row => row.can_update) ? '已打开本机副本，可在「我的项目」继续操作。' : '已添加到「我的项目」。');
    return;
  }

  const host = $('fetchResults');
  host.replaceChildren();
  host.hidden = !rows.length;
  if (ready.length) $('fetchOpenHome').hidden = false;
  for (const row of rows) {
    const item = document.createElement('div');
    item.className = 'result-row';
    const name = document.createElement('strong'); name.textContent = row.repo;
    const state = document.createElement('span');
    state.className = 'result-state' + (row.reason ? '' : ' ok');
    state.textContent = row.reason ? '未添加' : row.can_update ? '已打开本机副本' : '已下载';
    item.append(name, state);
    const line = document.createElement('div');
    line.className = 'hint path-text' + (row.reason ? ' err' : '');
    const path = row.path || (row.can_update ? row.destination : '');
    line.textContent = [path, row.reason].filter(Boolean).join('。');
    item.append(line);
    host.append(item);
  }
  note(ready.length ? '已添加部分项目，请查看其余项目的结果。' : '没有添加项目，请看下方原因。', true);
}

// 🆕 第一次交：选文件夹 → 起名 → 确认清单 → 建仓库并上传
const leaf = path => path.split(/[\\/]/).filter(Boolean).at(-1) || '';
const suggested = path => {
  const name = leaf(path);
  return /^[a-z\d_]([a-z\d_.-]{0,79})$/i.test(name) &&
    !/\.$|\.git$|^(con|prn|aux|nul|com\d|lpt\d)(\.|$)/i.test(name) ? name : '';
};
async function renderFirst(host) {
  let firstFolder = null;
  const box = document.createElement('div');
  box.className = 'panel fetch-panel';
  box.innerHTML = `
    <div class="panel-head"><div><h2>上传本机项目</h2><p>选好项目文件夹和仓库名。新建仓库时可选私有或公有。</p></div></div>
    <div class="fetch-panel-body">
      <div class="location"><div><strong>项目文件夹</strong><span id="firstPath" class="path path-text">未选择</span></div><button id="firstPick">选择文件夹</button></div>
      <div class="location"><div><strong>仓库名</strong><span class="hint">英文短名，例如 data-project</span></div><input id="firstRepo" aria-label="仓库名" autocomplete="off" spellcheck="false" placeholder="选文件夹后自动填"></div>
      <div class="download-end">
        <span class="hint" id="firstHint">先选项目文件夹。</span>
        <div class="card-actions">
          <button id="firstOpen" class="soft" hidden>打开本机副本</button>
          <button id="firstUpload" class="blue" disabled>预览上传</button>
        </div>
      </div>
    </div>`;
  host.append(box);
  const repo = $('firstRepo');
  const upload = $('firstUpload');
  const open = $('firstOpen');
  function drawFirst() {
    const name = repo.value.trim();
    const paired = firstFolder?.kind === 'paired';
    upload.disabled = !firstFolder || !name;
    open.hidden = !paired;
    $('firstHint').textContent = paired ? `对应仓库 ${firstFolder.remote}`
      : !firstFolder ? '先选项目文件夹。'
      : !name ? '给仓库起个英文短名。'
      : '上传前会列出文件清单，请核对。';
  }
  $('firstPick').onclick = () => run(async () => {
    const path = await rpc('ChooseFolder');
    if (!path) return;
    const info = await rpc('FolderInfo', path);
    const oldSuggestion = firstFolder?.repo || suggested(firstFolder?.path || '');
    if (info.repo || !repo.value || repo.value === oldSuggestion) repo.value = info.repo || suggested(info.path);
    firstFolder = info;
    repo.readOnly = info.kind === 'paired';
    $('firstPath').textContent = info.path;
    drawFirst();
  });
  repo.oninput = drawFirst;
  upload.onclick = () => run(() => firstUploadFlow(firstFolder));
  open.onclick = () => run(() => openLocalProject(firstFolder.path));
}
async function firstUploadFlow(firstFolder) {
  const name = $('firstRepo').value.trim();
  if (!firstFolder || !name) throw Error('请先选择项目文件夹并填写仓库名。');
  const dir = firstFolder.path;
  note('正在核对文件和目标仓库…');
  const uploaded = await confirmUpload(dir, name);
  if (!uploaded) { note('已取消上传。'); return; }
  show('home');
  note(`已上传到${visibilityLabel(uploaded.visibility)}仓库 ${uploaded.target}。`);
}

// 👥 加入小组：组员粘贴链接；组长创建仓库、邀请组员、复制链接
async function renderGroup(host) {
  const box = document.createElement('div');
  box.className = 'panel fetch-panel';
  box.innerHTML = `
    <div class="panel-head"><div><h2>小组协作</h2></div></div>
    <div class="fetch-panel-body">
      <label for="groupLinkInput"><strong>粘贴组长复制的仓库链接</strong></label>
      <p id="groupLinkHelp" class="hint group-guide">先用自己的码云账号接受邀请。请组长在码云助手点「复制仓库链接」发给你，把收到的链接粘贴到下面。</p>
      <div class="token-row group-link-row"><input id="groupLinkInput" type="url" aria-describedby="groupLinkHelp" placeholder="例如 https://gitee.com/team-leader/project-demo"><button id="groupJoin" class="blue">连接小组</button></div>
      <p class="hint group-guide">如果收到的是码云生成的邀请链接，请在浏览器打开它并加入仓库。连接小组后，再点「下载小组仓库」。</p>
      <p class="hint">我是组长，还没有小组仓库？<button id="groupCreate" class="text-btn">创建一个小组仓库</button></p>
      <div id="groupJoined" class="group-active" hidden>
        <strong id="groupName" class="path-text"></strong>
        <ol id="groupSetup" class="group-setup" hidden>
          <li>
            <strong>在码云邀请组员</strong>
            <p class="hint">在码云点「添加仓库成员」，角色选「开发者」，按网页提示发出邀请。等组员在码云网页上用自己的账号接受邀请后，再进行第二步。</p>
            <button id="groupInvite">打开码云成员页 ↗</button>
          </li>
          <li>
            <strong>把仓库链接发给组员</strong>
            <p class="hint">把复制的仓库链接发给已接受邀请的组员。组员在码云助手粘贴链接，点「连接小组」，再点「下载小组仓库」。</p>
            <button id="groupCopy">复制仓库链接</button>
          </li>
        </ol>
        <p id="groupMsg" class="hint path-text" role="status"></p>
        <div class="group-actions">
          <button id="groupFetch" class="blue">下载小组仓库</button>
        </div>
      </div>
    </div>`;
  host.append(box);
  const showJoined = g => {
    session.group = g;
    $('groupJoined').hidden = false;
    $('groupName').textContent = (g.owner ? '我的小组仓库：' : '已连接小组：') + g.full_name;
    $('groupSetup').hidden = !g.owner;
    $('groupMsg').textContent = '';
  };
  $('groupLinkInput').onkeydown = e => { if (e.key === 'Enter') $('groupJoin').click(); };
  $('groupJoin').onclick = () => run(async () => {
    const link = $('groupLinkInput').value.trim();
    if (!link) throw Error('请先粘贴组长在码云助手点「复制仓库链接」发给你的链接。');
    showJoined(await rpc('GroupConnect', link));
  });
  $('groupCreate').onclick = () => run(async () => {
    const field = document.createElement('input');
    field.setAttribute('aria-label', '小组仓库名称');
    field.placeholder = '例如 team-03-python';
    field.onkeydown = e => { if (e.key === 'Enter') { e.preventDefault(); $('dialogOK').click(); } };
    const {body: visibility, select} = visibilityChoice();
    const body = document.createElement('div');
    body.append(field, visibility);
    if (!await ask('创建小组仓库', '会在你的码云账号下创建仓库并初始化 README，方便组员下载。', body, '创建小组仓库', true)) return;
    if (!field.value.trim()) throw Error('请填写小组仓库名。');
    showJoined(await rpc('GroupCreateWithVisibility', field.value.trim(), select.value));
  });
  $('groupInvite').onclick = () => run(async () => {
    await rpc('GroupInvitePage');
    $('groupMsg').textContent = '已打开码云成员页。点「添加仓库成员」，角色选「开发者」。';
  });
  $('groupCopy').onclick = () => run(async () => {
    await rpc('GroupCopyLink');
    $('groupMsg').textContent = '仓库链接已复制。请发给已接受邀请的组员，用于在码云助手连接并下载小组仓库。';
  });
  $('groupFetch').onclick = () => run(async () => {
    const folder = await rpc('ChooseSaveFolder');
    if (!folder) return;
    $('groupMsg').textContent = '正在下载…';
    const row = await rpc('GroupDownload', folder);
    if (row.reason) {
      const path = row.path || (row.can_update ? row.destination : '');
      $('groupMsg').textContent = [path, row.reason].filter(Boolean).join('。');
      note(row.reason, true);
      return;
    }
    show('home');
    note(row.can_update ? '已打开小组在本机的副本。' : '小组仓库已下载。');
  });
  if (session.group?.full_name) showJoined(session.group);
}
