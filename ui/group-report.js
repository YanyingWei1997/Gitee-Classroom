// 小组贡献预览：首次直接查共享版本，范围变更时才重新读取码云。
import {$, rpc, ask, note, asText} from './app.js';

function element(tag, text, className) {
  const node = document.createElement(tag);
  if (text) node.textContent = text;
  if (className) node.className = className;
  return node;
}

function action(text, className = 'text-btn') {
  const button = element('button', text, className);
  button.type = 'button';
  return button;
}

function reportWarning(text) {
  const warning = element('p', text, 'notice err path-text');
  warning.setAttribute('role', 'alert');
  return warning;
}

export async function showContributionReport(card) {
  let scope = {roster: '', baseline: ''};
  let pendingScope = scope;
  let report;
  let exportError = '';
  for (;;) {
    if (pendingScope) {
      note('正在读取码云上的小组贡献记录…');
      try {
        report = await rpc('PreviewGroupReport', card.path, card.name, pendingScope.roster, pendingScope.baseline);
        scope = pendingScope;
        pendingScope = null;
        exportError = '';
      } catch (error) {
        const message = asText(error);
        pendingScope = await chooseScope(pendingScope, message);
        if (pendingScope) continue;
        if (!report) { note(message, true); return; }
      }
      note('');
    }
    let changeScope = false;
    const body = contributionBody(report, () => {
      changeScope = true;
      $('modal').close('cancel');
    });
    const caption = `${report.repo} · ${report.branch}\n共享版本：${report.head}\n仅统计此版本可追溯的记录，不含本机未上传的改动。没有仓库记录不等于没有贡献。`;
    if (exportError) body.prepend(reportWarning(exportError));
    if (await ask('小组贡献记录', caption, body, '导出这版 Excel')) {
      try {
        const result = await rpc('ExportGroupReportPreview', report.id);
        exportError = '';
        if (!result.path) continue;
        note(`已导出 ${result.commits} 条记录（${result.branch} · ${result.head.slice(0, 8)}）到：\n${result.path}`);
        return;
      } catch (error) {
        exportError = asText(error);
        continue;
      }
    }
    if (!changeScope) return;
    pendingScope = await chooseScope(scope);
  }
}

async function chooseScope(scope, error = '') {
  const body = element('div', '', 'report-options');
  if (error) body.append(reportWarning(error));
  const roster = element('textarea');
  roster.rows = 4;
  roster.maxLength = 20000;
  roster.value = scope.roster;
  const baseline = element('input');
  baseline.type = 'text';
  baseline.maxLength = 64;
  baseline.spellcheck = false;
  baseline.value = scope.baseline;
  baseline.onkeydown = event => {
    if (event.key !== 'Enter' || event.isComposing || event.keyCode === 229) return;
    event.preventDefault();
    $('dialogOK').click();
  };
  const field = (title, input, help) => {
    const label = element('label');
    label.append(element('strong', title), input, element('small', help, 'hint'));
    body.append(label);
  };
  field('课程名单（可选）', roster, '每行一个码云账号；留空使用当前仓库成员名单。');
  field('排除起始版本（可选）', baseline, '用过模板时，可填写项目开始前的完整提交 ID。');
  if (!await ask('更改贡献记录范围', '重新读取当前共享版本，并按新范围生成预览。', body, '重新预览')) return null;
  return {roster: roster.value, baseline: baseline.value};
}

function contributionBody(report, changeScope) {
  const body = element('div', '', 'report-preview');
  const toolbar = element('div', '', 'report-toolbar');
  const summary = element('p', `${report.members.length} 位成员 · ${report.commits} 条记录 · ${report.unmatched} 条未匹配名单`, 'hint');
  const scope = action('更改范围');
  scope.onclick = changeScope;
  toolbar.append(summary, scope);
  const source = element('p', `名单：${report.roster_source}。${report.baseline ? '已排除所选起始版本及此前历史。' : '未排除模板或初始化记录。'}`, 'hint');
  const memberTitle = element('h3', '成员汇总');
  const members = element('ul', '', 'report-members');
  const entries = entryList(report);
  for (const member of report.members) {
    const row = element('li');
    const login = element('strong', member.login, 'path-text');
    const status = element('span', member.status, 'hint');
    const counts = element('span', `${member.commits} 条提交 · ${member.merges} 次合并${member.pending ? ` · ${member.pending} 条同名待核对` : ''}`, 'hint');
    const details = action('查看明细');
    details.setAttribute('aria-label', `查看 ${member.login} 的明细`);
    details.onclick = () => entries.show(member.login, member.login, true);
    row.append(login, status, counts, details);
    members.append(row);
  }
  const all = action('查看全部明细', 'soft');
  all.onclick = () => entries.show('', '全部记录', true);
  const recordActions = element('div', '', 'report-toolbar');
  recordActions.append(all);
  if (report.unmatched) {
    const unmatched = action('查看未匹配记录');
    unmatched.onclick = () => entries.show('!unmatched', '未匹配名单', true);
    recordActions.append(unmatched);
  }
  body.append(toolbar, source, memberTitle, members, recordActions, entries.node);
  return body;
}

function entryList(report) {
  const node = element('section', '', 'report-entries');
  node.hidden = true;
  node.tabIndex = -1;
  node.setAttribute('aria-label', '提交明细');
  const title = element('h3');
  const status = element('p', '', 'hint');
  status.setAttribute('role', 'status');
  const list = element('div', '', 'report-list');
  const nav = element('div', '', 'report-toolbar');
  const previous = action('上一页', 'soft');
  const next = action('下一页', 'soft');
  nav.append(previous, next);
  node.append(title, status, list, nav);
  let generation = 0;
  async function show(account, label, focus = false, offset = 0) {
    const request = ++generation;
    node.hidden = false;
    previous.disabled = true;
    next.disabled = true;
    title.textContent = `${label} · 提交明细`;
    status.textContent = '正在读取…';
    list.replaceChildren();
    if (focus) node.focus();
    try {
      const page = await rpc('GroupReportPage', report.id, account, offset);
      if (request !== generation || !node.isConnected) return;
      for (const row of page.rows) list.append(contributionEntry(row));
      const end = offset + page.rows.length;
      status.textContent = page.total ? `第 ${offset + 1}–${end} 条，共 ${page.total} 条` : '此范围没有记录。';
      previous.disabled = offset === 0;
      previous.onclick = () => show(account, label, false, Math.max(0, offset - 20));
      next.disabled = end >= page.total;
      next.onclick = () => show(account, label, false, end);
    } catch (error) {
      if (request === generation) status.textContent = asText(error);
    }
  }
  return {node, show};
}

function contributionEntry(row) {
  const item = element('details', '', 'report-entry');
  const subject = row.subject || '（没有提交说明）';
  const summary = element('summary', `${row.type} · ${row.name || '未记录名字'} · ${subject}`, 'path-text');
  const info = element('p', [row.attribution, row.date, `提交 ID：${row.id}`].filter(Boolean).join('\n'), 'hint path-text');
  item.append(summary, info);
  const files = element('p', `${row.file_count} 个涉及文件${row.file_count > row.files.length ? `（预览前 ${row.files.length} 个，其余可通过 Excel 中的提交链接核对）` : ''}`, 'hint');
  item.append(files);
  if (row.files.length) {
    const names = element('ul', '', 'path-text');
    for (const file of row.files) names.append(element('li', file));
    item.append(names);
  }
  return item;
}
