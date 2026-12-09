'use strict';

(function () {
  const el = (id) => document.getElementById(id);

  // ---------- DOM ----------

  const loginEl = el('login');
  const appEl = el('app');
  const loginForm = el('login-form');
  const tokenInput = el('token');
  const loginError = el('login-error');

  const sidebar = el('sidebar');
  const scrim = el('scrim');
  const btnCloseSidebar = el('btn-close-sidebar');
  const btnNew = el('btn-new');
  const newForm = el('new-form');
  const newName = el('new-name');
  const newCwd = el('new-cwd');
  const newCwdList = el('new-cwd-list');
  const cwdHints = el('cwd-hints');
  const newError = el('new-error');
  const sessionError = el('session-error');
  const sessionGroups = el('session-groups');
  const connEl = el('conn');
  const versionSideEl = el('claude-version-side');

  const btnBack = el('btn-back');
  const btnMenu = el('btn-menu');
  const titleEl = el('title');
  const subtitleEl = el('subtitle');
  const badgeEl = el('badge');
  const btnResume = el('btn-resume');
  const btnTerminal = el('btn-terminal');
  const btnSessionMenu = el('btn-session-menu');
  const sessionMenu = el('session-menu');
  const sessionRename = el('session-rename');
  const sessionRestart = el('session-restart');
  const sessionFresh = el('session-fresh');
  const sessionClose = el('session-close');
  const btnSettings = el('btn-settings');
  const menuPop = el('menu-pop');
  const menuUpdate = el('menu-update');
  const menuAppearance = el('menu-appearance');
  const versionEl = el('claude-version');

  const claudePanel = el('claude-panel');
  const claudePanelTitle = el('claude-panel-title');
  const claudeStatus = el('claude-status');
  const claudeOutput = el('claude-output');

  const settingsEl = el('settings');
  const settingsBackdrop = el('settings-backdrop');
  const fontSizeEl = el('font-size');
  const cursorBlinkEl = el('cursor-blink');

  const overviewEl = el('overview');
  const overviewCountEl = el('overview-count');
  const overviewNeeds = el('overview-needs');
  const overviewRunning = el('overview-running');
  const overviewRecent = el('overview-recent');
  const overviewNeedsCount = el('overview-needs-count');
  const overviewRunningCount = el('overview-running-count');
  const overviewRecentCount = el('overview-recent-count');
  const overviewObserved = el('overview-observed');
  const overviewObservedCount = el('overview-observed-count');

  const stageEl = el('stage');
  const sessionTabs = el('session-tabs');
  const btnTabNew = el('btn-tab-new');
  const btnTheme = el('btn-theme');
  const btnPanel = el('btn-panel');
  const btnPanelClose = el('btn-panel-close');
  const rightPanel = el('right-panel');
  const sessionSearch = el('session-search');
  const btnFocus = el('btn-focus');
  const focusCount = el('focus-count');
  const btnSideSettings = el('btn-side-settings');
  const btnProjNew = el('btn-proj-new');
  const chatAvatar = el('chat-avatar');

  const sessionView = el('session-view');
  const hooksHintEl = el('hooks-hint');
  const permissionShelf = el('permission-shelf');
  const permissionCardsEl = el('permission-cards');
  const permissionNoteEl = el('permission-note');
  const timelineEl = el('timeline');
  const timelineItemsEl = el('timeline-items');
  const timelineMoreEl = el('timeline-more');
  const timelineStatusEl = el('timeline-status');
  const observedNoteEl = el('observed-note');

  const promptForm = el('prompt-form');
  const promptInput = el('prompt-input');
  const promptSend = el('prompt-send');
  const promptError = el('prompt-error');

  const terminalPane = el('terminal-pane');
  const termEl = el('terminal');
  const btnTerminalClose = el('btn-terminal-close');
  const termSearch = el('term-search');
  const termSearchPrev = el('term-search-prev');
  const termSearchNext = el('term-search-next');
  const keybar = el('keybar');
  const ctrlLatch = el('key-ctrl');

  // ---------- state ----------

  let sessions = [];
  // observed is the read-only list of external Claude Code sessions. It shares
  // the sidebar/overview tree with managed Sessions but has no PTY, no
  // rename/restart/close, and no Prompt Box.
  let observed = [];
  let roots = [];
  let currentId = null;
  let currentSession = null;
  // currentKind is 'managed' or 'observed'; currentKey is 'm:<id>' or
  // 'o:<claudeSessionId>'. currentId stays the managed Session id.
  let currentKind = null;
  let currentKey = null;
  let currentObserved = null;
  // sessionQuery filters the sidebar rows; the workspace tabs always show all
  // managed Sessions.
  let sessionQuery = '';
  let panelVisible = true;

  let socket = null;
  let inReplay = false;
  let lastCols = 0;
  let lastRows = 0;
  let reconnectAttempt = 0;
  let reconnectTimer = null;
  // attachEnded stops the reconnect loop after the server reports the Session
  // exited. A new selection or a restart calls connect() and clears it.
  let attachEnded = false;
  let fitTimer = null;
  let pollTimer = null;
  let claudePath = '';

  let termAdapter = null;
  let terminalOpen = false;
  let pendingBytes = [];
  let pendingBytesSize = 0;

  // The events stream is global: it also updates status badges for Sessions
  // that are not currently open.
  let eventsSocket = null;
  let eventsReconnectTimer = null;
  let eventsReconnectAttempt = 0;

  let timelineItems = [];
  let timelineBefore = 0;
  let timelineHasMore = false;
  let timelineOlderLoaded = false;
  let timelineUnavailable = false;
  let timelineReason = '';
  let timelineError = '';
  let timelineLoading = false;
  let timelineSeq = 0;
  // liveItems are hook-derived entries (a tool call in flight, a submitted
  // prompt) rendered on top of the Transcript. The API also returns its own
  // liveItems snapshot; the two are merged and deduped by tool_use_id/text.
  let liveItems = [];
  let liveSeq = 0;
  // Details state survives the 5-second Timeline refresh. Without it, an
  // expanded Tool Card would snap shut while the user is reading it.
  let toolOpenState = new Map();
  let thinkingOpenState = new Map();

  // Permission cards waiting for this page's decision. The server is the
  // source of truth; this list mirrors it so a reconnect or a 5-second refresh
  // can rebuild the shelf.
  let permissionCards = [];
  let permissionNoteTimer = null;
  // The shelf must stay visible for the transient result note even after the
  // last card is gone; otherwise the note is hidden with the shelf.
  let permissionNoteVisible = false;
  // A pending-list response can be older than a resolution broadcast from
  // another client. Remember resolved IDs for this Session so a stale list
  // cannot put the card back.
  let resolvedPermissionIDs = new Set();

  const drafts = new Map();

  // ---------- helpers ----------

  function make(tag, cls, text) {
    const node = document.createElement(tag);
    if (cls) node.className = cls;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function b64encode(bytes) {
    let bin = '';
    for (let i = 0; i < bytes.length; i += 0x8000) {
      bin += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
    }
    return btoa(bin);
  }

  function b64decode(text) {
    const bin = atob(text);
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    return bytes;
  }

  function encodeText(text) {
    return b64encode(new TextEncoder().encode(text));
  }

  function escapeHtml(text) {
    return String(text).replace(/[&<>"']/g, (c) => ({
      '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'
    }[c]));
  }

  function basename(path) {
    const parts = String(path || '').split(/[\\/]/).filter(Boolean);
    return parts.length ? parts[parts.length - 1] : (path || '未知目录');
  }

  function stateLabel(state) {
    return { running: '运行中', attached: '运行中', exited: '已退出' }[state] || state;
  }

  // activityLabel only names the states worth surfacing next to the lifecycle
  // state; plain "running" is the default and adds no information.
  function activityLabel(activity) {
    return { running: '运行中', needs_you: '需要你', done: '完成' }[activity] || '';
  }

  function activityBadge(s) {
    if (!s || (s.activity !== 'needs_you' && s.activity !== 'done')) return null;
    return make('span', 'row-activity ' + s.activity, activityLabel(s.activity));
  }

  function relativeTime(iso) {
    if (!iso) return '';
    const t = Date.parse(iso);
    if (!t || t < 1000) return '';
    const seconds = Math.floor((Date.now() - t) / 1000);
    if (seconds < 60) return '刚刚';
    if (seconds < 3600) return Math.floor(seconds / 60) + ' 分钟前';
    if (seconds < 86400) return Math.floor(seconds / 3600) + ' 小时前';
    return Math.floor(seconds / 86400) + ' 天前';
  }

  function formatTimestamp(iso) {
    const t = Date.parse(iso);
    if (!t) return '';
    const d = new Date(t);
    const now = new Date();
    const sameDay = d.toDateString() === now.toDateString();
    return sameDay
      ? String(d.getHours()).padStart(2, '0') + ':' + String(d.getMinutes()).padStart(2, '0')
      : (d.getMonth() + 1) + '月' + d.getDate() + '日 ' +
        String(d.getHours()).padStart(2, '0') + ':' + String(d.getMinutes()).padStart(2, '0');
  }

  function metaLabel(s) {
    let text = stateLabel(s.state);
    if (s.activity === 'needs_you' || s.activity === 'done') {
      text += ' · ' + activityLabel(s.activity);
    }
    if (s.state === 'exited' && s.exitCode !== undefined && s.exitCode !== null) {
      text += ' · 退出码 ' + s.exitCode;
    }
    const rel = relativeTime(s.lastOutputAt || s.createdAt);
    if (rel) text += ' · ' + rel;
    return text;
  }

  function updateDocumentTitle() {
    const needs = sessions.filter((s) => s.activity === 'needs_you').length;
    const cur = sessions.find((s) => s.id === currentId);
    let title = 'claude-multi-session';
    if (needs > 0) {
      title = '(' + needs + ') 需要你 · ' + title;
    } else if (cur && cur.activity === 'done') {
      title = '✓ 完成 · ' + title;
    }
    document.title = title;
  }

  function observedName(o) {
    return o.name || basename(o.cwd) || '观察会话';
  }

  const avatarColors = ['#ee7330', '#e7af36', '#0096b8', '#2eaf5a', '#d92e3c', '#e4429e', '#3250df', '#623be2', '#5c5c5c'];

  function avatarFor(cwd) {
    const name = basename(cwd || '') || '?';
    let hash = 0;
    for (let i = 0; i < name.length; i++) hash = (hash * 31 + name.charCodeAt(i)) >>> 0;
    const letter = name.replace(/[^A-Za-z0-9]/g, '').slice(0, 1).toUpperCase() || '?';
    return { letter: letter, color: avatarColors[hash % avatarColors.length] };
  }

  function makeAvatar(cwd) {
    const a = avatarFor(cwd);
    const span = make('span', 'proj-avatar', a.letter);
    span.style.background = a.color;
    return span;
  }

  function setChatAvatar(cwd) {
    if (!chatAvatar) return;
    const a = avatarFor(cwd);
    chatAvatar.textContent = a.letter;
    chatAvatar.style.background = a.color;
  }

  function observedMeta(o) {
    let text = 'Observed · 只读';
    const rel = relativeTime(o.updatedAt);
    if (rel) text += ' · ' + rel;
    if (o.active) text += ' · 最近仍在写入';
    return text;
  }

  function managedKey(s) {
    return 'm:' + s.id;
  }

  function isActive(kind, key) {
    return currentKind === kind && currentKey === key;
  }

  async function api(path, options) {
    const res = await fetch(path, Object.assign({ credentials: 'same-origin' }, options));
    if (res.status === 204) return null;
    let body = null;
    try { body = await res.json(); } catch (e) { /* no body */ }
    if (!res.ok) {
      const err = new Error((body && body.error) || ('HTTP ' + res.status));
      err.status = res.status;
      err.body = body;
      throw err;
    }
    return body;
  }

  function handleAuthError(err) {
    if (err && err.status === 401) {
      stopPolling();
      disconnect();
      disconnectEvents();
      showLogin();
      return true;
    }
    return false;
  }

  // ---------- login ----------

  function showLogin() {
    disconnectEvents();
    loginEl.classList.remove('hidden');
    appEl.classList.add('hidden');
    tokenInput.focus();
  }

  function showApp() {
    loginEl.classList.add('hidden');
    appEl.classList.remove('hidden');
    connectEvents();
  }

  loginForm.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    loginError.textContent = '';
    try {
      await api('/api/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ token: tokenInput.value.trim() })
      });
      tokenInput.value = '';
      await boot();
    } catch (err) {
      loginError.textContent = err.message;
    }
  });

  async function boot() {
    try {
      const [list, observedList, rootInfo] = await Promise.all([
        api('/api/sessions'),
        api('/api/observed'),
        api('/api/roots').catch(() => ({ roots: [] }))
      ]);
      roots = (rootInfo && rootInfo.roots) || [];
      showApp();
      sessions = list || [];
      observed = observedList || [];
      updateCwdOptions();
      showOverview();
      loadClaudeInfo();
      startPolling();
    } catch (err) {
      showLogin();
      if (err.status !== 401) loginError.textContent = err.message;
    }
  }

  // ---------- claude version and update ----------

  function showClaudeVersion(info) {
    const label = info && info.version ? 'claude v' + info.version : 'claude 版本未知';
    versionEl.textContent = label;
    versionSideEl.textContent = label;
    const unknown = !(info && info.version);
    versionEl.classList.toggle('unknown', unknown);
    versionSideEl.classList.toggle('unknown', unknown);
    if (info && info.path !== undefined) claudePath = info.path || '';
    versionEl.title = claudePath;
    versionSideEl.title = unknown ? ((info && info.error) || '') : claudePath;
  }

  function showClaudePanel(title, status, output) {
    claudePanelTitle.textContent = title;
    claudeStatus.textContent = status || '';
    claudeOutput.textContent = output || '';
    claudePanel.classList.remove('hidden');
    claudePanel.open = true;
  }

  async function loadClaudeInfo() {
    try {
      showClaudeVersion(await api('/api/claude'));
    } catch (err) {
      if (err.status === 401) return;
      showClaudeVersion({ error: err.message });
    }
  }

  async function runUpdate() {
    menuUpdate.disabled = true;
    menuUpdate.textContent = '更新中…';
    try {
      const result = await api('/api/claude/update', { method: 'POST' });
      const version = (result && result.version) || '';
      if (version) showClaudeVersion({ version: version });
      const running = sessions.filter((s) => s.state !== 'exited').length;
      let status = version ? '现在安装的是 v' + version + '。' : '';
      if (running) status += '运行中的 ' + running + ' 个会话要重启后才使用新版本。';
      const output = (result && result.output) || '（claude update 没有输出）';
      showClaudePanel('claude update 完成', status, output);
    } catch (err) {
      if (handleAuthError(err)) return;
      const body = err.body || {};
      let status = '更新失败：' + err.message;
      const running = sessions.filter((s) => s.state !== 'exited').length;
      if (running) status += '\n运行中的会话仍在用旧版本，未受影响。';
      showClaudePanel('claude update 失败', status, body.output || '（没有输出）');
    } finally {
      menuUpdate.disabled = false;
      menuUpdate.textContent = '更新 claude';
    }
  }

  // ---------- sessions ----------

  function updateCwdOptions() {
    const seen = new Set();
    newCwdList.textContent = '';
    for (const dir of roots.concat(sessions.map((s) => s.cwd), observed.map((o) => o.cwd))) {
      if (!dir || seen.has(dir)) continue;
      seen.add(dir);
      const option = document.createElement('option');
      option.value = dir;
      newCwdList.appendChild(option);
    }
    const used = new Set();
    cwdHints.textContent = '';
    for (const dir of roots) {
      if (used.has(dir)) continue;
      used.add(dir);
      const chip = make('button', 'cwd-chip', dir);
      chip.type = 'button';
      chip.title = dir;
      chip.addEventListener('click', () => { newCwd.value = dir; newCwd.focus(); });
      cwdHints.appendChild(chip);
    }
  }

  function allEntries() {
    const entries = [];
    for (const s of sessions) {
      entries.push({
        kind: 'managed',
        session: s,
        cwd: s.cwd || '未知目录',
        name: s.name || '',
        updatedAt: s.lastOutputAt || s.createdAt
      });
    }
    for (const o of observed) {
      entries.push({
        kind: 'observed',
        session: o,
        cwd: o.cwd || '未知目录',
        name: observedName(o),
        updatedAt: o.updatedAt
      });
    }
    return entries;
  }

  function groupSessions(list) {
    const groups = new Map();
    for (const e of list) {
      const key = e.cwd || '未知目录';
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push(e);
    }
    return Array.from(groups.entries())
      .sort((a, b) => a[0].localeCompare(b[0]))
      .map(([cwd, items]) => [cwd, items.sort((a, b) => {
        // Managed Sessions come first; within each kind, name/time order keeps
        // the tree stable across the 5-second refresh.
        if (a.kind !== b.kind) return a.kind === 'managed' ? -1 : 1;
        if (a.kind === 'observed') {
          const byTime = Date.parse(b.updatedAt || '') - Date.parse(a.updatedAt || '');
          if (byTime) return byTime;
        }
        return a.name.localeCompare(b.name);
      })]);
  }

  function renderSidebar() {
    sessionGroups.textContent = '';
    const q = sessionQuery.trim().toLowerCase();
    const entries = allEntries().filter((e) =>
      !q || e.name.toLowerCase().includes(q) || (e.cwd || '').toLowerCase().includes(q));
    if (!entries.length) {
      const empty = make('p', 'sidebar-empty',
        (sessions.length || observed.length) ? '没有匹配的会话。' : '还没有会话。点击「新建会话」。');
      sessionGroups.appendChild(empty);
    } else {
      for (const [cwd, list] of groupSessions(entries)) {
        const group = make('div', 'cwd-group');
        const head = make('div', 'cwd-head');
        head.title = cwd;
        head.appendChild(makeAvatar(cwd));
        head.appendChild(make('span', 'cwd-name', basename(cwd)));
        head.appendChild(make('span', 'cwd-count', String(list.length)));
        group.appendChild(head);

        const ul = make('ul', 'session-rows');
        for (const e of list) {
          ul.appendChild(e.kind === 'managed' ? renderSessionRow(e.session) : renderObservedRow(e.session));
        }
        group.appendChild(ul);
        sessionGroups.appendChild(group);
      }
    }
    renderTabs();
  }

  // renderTabs draws the workspace tab strip. Every managed Session gets a tab;
  // an observed Session that is open gets one read-only tab as well.
  function renderTabs() {
    if (!sessionTabs) return;
    sessionTabs.textContent = '';
    const tabs = [];
    if (currentKind === 'observed' && currentObserved) tabs.push({ kind: 'observed', o: currentObserved });
    for (const s of sessions) tabs.push({ kind: 'managed', s });
    for (const t of tabs) {
      const managed = t.kind === 'managed';
      const active = managed
        ? currentKind === 'managed' && t.s.id === currentId
        : currentKind === 'observed' && currentObserved && t.o.claudeSessionId === currentObserved.claudeSessionId;
      const tab = make('div', 'session-tab' + (active ? ' active' : '') + (managed ? '' : ' observed-tab'));
      tab.setAttribute('role', 'tab');
      tab.setAttribute('aria-selected', active ? 'true' : 'false');
      tab.tabIndex = 0;
      tab.title = managed ? (t.s.name + ' — ' + t.s.cwd) : (observedName(t.o) + ' — ' + (t.o.cwd || ''));
      tab.appendChild(makeAvatar(managed ? t.s.cwd : t.o.cwd));
      tab.appendChild(make('span', 'tab-name', managed ? t.s.name : observedName(t.o)));
      if (managed) {
        const x = make('span', 'tab-close', '×');
        x.title = '关闭会话';
        x.addEventListener('click', (ev) => { ev.stopPropagation(); closeSession(t.s); });
        tab.appendChild(x);
      }
      tab.addEventListener('click', () => { managed ? selectSession(t.s) : selectObserved(t.o); });
      tab.addEventListener('keydown', (ev) => {
        if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); tab.click(); }
      });
      sessionTabs.appendChild(tab);
    }
    const needs = sessions.filter((s) => s.activity === 'needs_you').length;
    if (focusCount) {
      focusCount.textContent = String(needs);
      focusCount.classList.toggle('hidden', needs === 0);
    }
    if (btnFocus) btnFocus.classList.toggle('active', !currentId && currentKind !== 'observed');
  }

  function applyPanelVisibility() {
    if (!stageEl) return;
    stageEl.classList.toggle('panel-hidden', !panelVisible);
    if (btnPanel) btnPanel.setAttribute('aria-pressed', panelVisible ? 'true' : 'false');
  }

  function renderSessionRow(s) {
    const active = isActive('managed', managedKey(s));
    const li = make('li', 'session-item' + (active ? ' active' : ''));
    const body = make('button', 'row-main');
    body.type = 'button';
    const top = make('span', 'row-top');
    top.appendChild(make('span', 'dot ' + s.state));
    top.appendChild(make('span', 'row-name', s.name));
    const act = activityBadge(s);
    if (act) top.appendChild(act);
    body.appendChild(top);
    body.appendChild(make('span', 'row-meta', metaLabel(s)));
    body.addEventListener('click', () => selectSession(s));
    li.appendChild(body);

    // Restart actions live on the overview cards and the Session menu, so the
    // sidebar row stays narrow; rename and close are always quick to reach.
    const actions = make('div', 'row-actions');
    actions.appendChild(miniButton('✎', () => renameSession(s)));
    const closeBtn = miniButton('✕', () => closeSession(s));
    closeBtn.classList.add('danger');
    actions.appendChild(closeBtn);
    li.appendChild(actions);
    return li;
  }

  function renderObservedRow(o) {
    const active = isActive('observed', 'o:' + o.claudeSessionId);
    const li = make('li', 'session-item observed' + (active ? ' active' : ''));
    const body = make('button', 'row-main');
    body.type = 'button';
    const top = make('span', 'row-top');
    top.appendChild(make('span', 'dot observed'));
    top.appendChild(make('span', 'row-name', observedName(o)));
    top.appendChild(make('span', 'row-flag', '只读'));
    body.appendChild(top);
    body.appendChild(make('span', 'row-meta', observedMeta(o)));
    body.addEventListener('click', () => selectObserved(o));
    li.appendChild(body);
    return li;
  }

  function miniButton(text, handler) {
    const b = make('button', 'mini', text);
    b.type = 'button';
    b.addEventListener('click', (ev) => {
      ev.stopPropagation();
      handler();
    });
    return b;
  }

  function needsAttention(s) {
    // hooks make "需要你" real (approval in #25); a crashed exit stays a
    // fallback for Sessions whose hooks never reported.
    if (s.activity === 'needs_you') return true;
    return s.state === 'exited' && s.exitCode !== undefined && s.exitCode !== null && s.exitCode !== 0;
  }

  function isRunning(s) {
    return s.state === 'running' || s.state === 'attached';
  }

  function renderOverview() {
    const needs = sessions.filter(needsAttention);
    const running = sessions.filter((s) => isRunning(s) && !needsAttention(s));
    const recent = sessions.filter((s) => !needsAttention(s) && !isRunning(s));
    fillOverviewGroup(overviewNeeds, overviewNeedsCount, needs, '没有需要你处理的会话');
    fillOverviewGroup(overviewRunning, overviewRunningCount, running, '没有运行中的会话');
    fillOverviewGroup(overviewRecent, overviewRecentCount, recent, '还没有结束的会话');
    renderOverviewObserved();
    const total = sessions.length + observed.length;
    overviewCountEl.textContent = total
      ? sessions.length + ' 个会话' + (observed.length ? ' · ' + observed.length + ' 个观察会话' : '')
      : '还没有会话';
    updateDocumentTitle();
  }

  function renderOverviewObserved() {
    overviewObserved.textContent = '';
    overviewObservedCount.textContent = String(observed.length);
    if (!observed.length) {
      overviewObserved.appendChild(make('p', 'group-empty', '没有观察会话'));
      return;
    }
    for (const o of observed) overviewObserved.appendChild(renderObservedCard(o));
  }

  function renderObservedCard(o) {
    const active = isActive('observed', 'o:' + o.claudeSessionId);
    const card = make('article', 'overview-card observed-card' + (active ? ' active' : ''));
    const top = make('div', 'card-top');
    top.appendChild(make('span', 'dot observed'));
    top.appendChild(make('h3', 'card-name', observedName(o)));
    top.appendChild(make('span', 'card-state observed', '只读'));
    card.appendChild(top);
    card.appendChild(make('p', 'card-cwd', o.cwd || '未知目录'));
    card.appendChild(make('p', 'card-meta', observedMeta(o)));
    const actions = make('div', 'card-actions');
    actions.appendChild(miniButton('以 resume 继续', () => takeOverObserved(o)));
    card.appendChild(actions);
    card.addEventListener('click', () => selectObserved(o));
    actions.addEventListener('click', (ev) => ev.stopPropagation());
    return card;
  }

  function fillOverviewGroup(container, countEl, list, emptyText) {
    container.textContent = '';
    countEl.textContent = String(list.length);
    if (!list.length) {
      container.appendChild(make('p', 'group-empty', emptyText));
      return;
    }
    for (const s of list) container.appendChild(renderOverviewCard(s));
  }

  function renderOverviewCard(s) {
    const card = make('article', 'overview-card' + (isActive('managed', managedKey(s)) ? ' active' : ''));
    const top = make('div', 'card-top');
    top.appendChild(make('span', 'dot ' + s.state));
    top.appendChild(make('h3', 'card-name', s.name));
    top.appendChild(make('span', 'card-state ' + s.state, stateLabel(s.state)));
    const act = activityBadge(s);
    if (act) top.appendChild(act);
    card.appendChild(top);
    card.appendChild(make('p', 'card-cwd', s.cwd));
    card.appendChild(make('p', 'card-meta', metaLabel(s)));
    const actions = make('div', 'card-actions');
    if (s.state === 'exited') {
      if (!s.adopted) actions.appendChild(miniButton('重启', () => restartSession(s, true)));
      actions.appendChild(miniButton('新对话', () => restartSession(s, false)));
    }
    actions.appendChild(miniButton('重命名', () => renameSession(s)));
    const closeBtn = miniButton('关闭', () => closeSession(s));
    closeBtn.classList.add('danger');
    actions.appendChild(closeBtn);
    card.appendChild(actions);
    card.addEventListener('click', () => selectSession(s));
    actions.addEventListener('click', (ev) => ev.stopPropagation());
    return card;
  }

  async function renameSession(s) {
    sessionError.textContent = '';
    const name = window.prompt('新的会话名（留空取消）', s.name);
    if (name === null) return;
    const trimmed = name.trim();
    if (!trimmed || trimmed === s.name) return;
    try {
      const updated = await api('/api/sessions/' + encodeURIComponent(s.id), {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: trimmed })
      });
      if (s.id === currentId) updateHeader(updated);
      await refreshSessions();
    } catch (err) {
      if (!handleAuthError(err)) sessionError.textContent = err.message;
    }
  }

  async function restartSession(s, resume) {
    sessionError.textContent = '';
    if (!resume && !window.confirm('从空对话重启 “' + s.name + '”？原来的对话不会再接上。')) return;
    try {
      await api('/api/sessions/' + encodeURIComponent(s.id) + '/restart', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ resume: !!resume })
      });
      await refreshSessions();
      if (currentId === s.id) {
        const now = sessions.find((x) => x.id === s.id);
        if (now) selectSession(now);
      }
    } catch (err) {
      if (!handleAuthError(err)) sessionError.textContent = err.message;
    }
  }

  async function closeSession(s) {
    sessionError.textContent = '';
    if (!window.confirm('关闭会话 “' + s.name + '”？其中的 tmux 会话会被终止。')) return;
    try {
      await api('/api/sessions/' + encodeURIComponent(s.id), { method: 'DELETE' });
      if (s.id === currentId) showOverview();
      await refreshSessions();
    } catch (err) {
      if (!handleAuthError(err)) sessionError.textContent = err.message;
    }
  }

  // takeOverObserved is the only way an Observed Session becomes writable. It
  // always creates a NEW Managed Session with --resume; it never attaches to or
  // signals the original claude process, which may still be running.
  async function takeOverObserved(o) {
    sessionError.textContent = '';
    let warning = '这会新建一个托管会话并用 --resume 继续同一个对话，不会直接接管原进程。';
    warning += '\n\n原 claude 进程可能仍在运行；同时恢复同一对话可能产生冲突。';
    if (o.active) {
      warning += '\n该会话最近仍在写入，很可能确实还在运行，风险更高。建议先关闭原进程。';
    }
    if (!window.confirm('以 resume 继续观察会话 “' + observedName(o) + '”？\n\n' + warning)) return;
    try {
      const created = await api('/api/observed/' + encodeURIComponent(o.claudeSessionId) + '/resume', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: o.name || '' })
      });
      await refreshSessions();
      const picked = sessions.find((x) => x.id === created.id) || created;
      selectSession(picked);
    } catch (err) {
      if (!handleAuthError(err)) sessionError.textContent = err.message;
    }
  }

  async function refreshSessions() {
    try {
      const [list, observedList] = await Promise.all([
        api('/api/sessions'),
        api('/api/observed')
      ]);
      sessions = list || [];
      observed = observedList || [];
      updateCwdOptions();
      renderSidebar();
      renderOverview();
      if (currentKind === 'managed' && currentId) {
        const cur = sessions.find((s) => s.id === currentId);
        if (!cur) {
          showOverview();
        } else {
          currentSession = cur;
          updateHeader(cur);
          renderOverview();
          // If a card is waiting but this page missed its event, restore it.
          if (cur.activity === 'needs_you' && !permissionCards.length) loadPermissions(cur.id);
        }
      } else if (currentKind === 'observed' && currentKey) {
        const cur = observed.find((o) => 'o:' + o.claudeSessionId === currentKey);
        if (!cur) {
          // The session was taken over elsewhere; its next refresh no longer
          // includes it. Returning to the overview avoids showing stale data.
          showOverview();
        } else {
          currentObserved = cur;
          updateObservedHeader(cur);
        }
      }
      updateDocumentTitle();
    } catch (err) {
      handleAuthError(err);
    }
  }

  function startPolling() {
    stopPolling();
    pollTimer = setInterval(async () => {
      await refreshSessions();
      if (currentKey && !timelineOlderLoaded && !timelineLoading) {
        loadTimeline(false);
      }
    }, 5000);
  }

  function stopPolling() {
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
  }

  function updateHeader(s) {
    titleEl.textContent = s.name;
    subtitleEl.textContent = s.cwd;
    subtitleEl.title = s.cwd;
    badgeEl.classList.remove('hidden');
    badgeEl.textContent = metaLabel(s);
    badgeEl.className = 'badge ' + s.state;

    btnBack.classList.remove('hidden');
    btnTerminal.classList.remove('hidden');
    btnSessionMenu.classList.remove('hidden');
    btnResume.classList.add('hidden');
    sessionRename.classList.remove('hidden');
    sessionClose.classList.remove('hidden');
    // adopted is omitted from the JSON when false, so force a boolean:
    // toggle(token, undefined) flips the class on every header refresh.
    sessionRestart.classList.toggle('hidden', s.state !== 'exited' || !!s.adopted);
    sessionFresh.classList.toggle('hidden', s.state !== 'exited');
promptForm.classList.remove('hidden');
    observedNoteEl.classList.add('hidden');
    renderHooksHint(s);
    renderPermissions();
    updateDocumentTitle();
  }

  // renderHooksHint explains why realtime events may be missing. Hooks do not
  // run before the workspace trust dialog is accepted, and a Session started
  // before hooks were configured has no settings to run. The untrusted case is
  // explained by the permission shelf instead, which also names approval cards.
  function renderHooksHint(s) {
    if (!s || s.state === 'exited' || s.adopted) {
      hooksHintEl.classList.add('hidden');
      hooksHintEl.textContent = '';
      return;
    }
    let text = '';
    if (s.trusted === false) {
      text = '';
    } else if (!s.hooksActive) {
      text = '等待 hooks 事件；若一直没有，重启会话后生效。';
    }
    hooksHintEl.textContent = text;
    hooksHintEl.classList.toggle('hidden', !text);
  }

  // An Observed Session is read-only: no terminal, no Prompt Box and no
  // rename/restart/close. The only action is an explicit resume takeover.
  function updateObservedHeader(o) {
    titleEl.textContent = observedName(o);
    subtitleEl.textContent = o.cwd || '未知目录';
    subtitleEl.title = o.cwd || '';
    badgeEl.classList.remove('hidden');
    badgeEl.textContent = 'Observed · 只读' + (o.active ? ' · 最近仍在写入' : '');
    badgeEl.className = 'badge observed';

    btnBack.classList.remove('hidden');
    btnTerminal.classList.add('hidden');
    btnSessionMenu.classList.add('hidden');
    btnResume.classList.remove('hidden');
    sessionRename.classList.add('hidden');
    sessionClose.classList.add('hidden');
    sessionRestart.classList.add('hidden');
    sessionFresh.classList.add('hidden');
    promptForm.classList.add('hidden');
    observedNoteEl.classList.remove('hidden');
    observedNoteEl.textContent = o.active
      ? '这是观察会话，只读；最近仍有写入，原进程可能仍在运行。需要继续时点击「以 resume 继续」。'
      : '这是观察会话，只读。需要继续时点击「以 resume 继续」创建托管会话。';
hooksHintEl.classList.add('hidden');
    // Observed Sessions have no hooks or Attach PTY, so approval cards never
    // apply; hide a shelf left over from the previous managed Session.
    renderPermissions();
  }

  // ---------- views ----------

  function saveDraft() {
    if (currentId) drafts.set(currentId, promptInput.value);
  }

  function restoreDraft(id) {
    promptInput.value = drafts.get(id) || '';
    autoGrowPrompt();
  }

  function resetTimelineState() {
    timelineSeq++;
    timelineItems = [];
    liveItems = [];
    permissionCards = [];
    resolvedPermissionIDs = new Set();
    clearPermissionNote();
    timelineBefore = 0;
    timelineHasMore = false;
    timelineOlderLoaded = false;
    timelineUnavailable = false;
    timelineReason = '';
    timelineError = '';
    timelineLoading = false;
    toolOpenState = new Map();
    thinkingOpenState = new Map();
  }

  function showOverview() {
    saveDraft();
    currentId = null;
    currentSession = null;
    currentKind = null;
    currentKey = null;
    currentObserved = null;
    resetTimelineState();
    closeTerminal();
    disconnect();
    closeMenus();
    overviewEl.classList.remove('hidden');
    stageEl.classList.add('hidden');
    stageEl.classList.remove('observed');
    sessionView.classList.add('hidden');
    setChatAvatar('claude-multi-session');
    btnBack.classList.add('hidden');
    btnTerminal.classList.add('hidden');
    btnSessionMenu.classList.add('hidden');
    btnResume.classList.add('hidden');
    badgeEl.classList.add('hidden');
    observedNoteEl.classList.add('hidden');
    subtitleEl.textContent = '';
    titleEl.textContent = '总览';
    promptError.textContent = '';
    renderSidebar();
    renderOverview();
  }

  function selectSession(s) {
    if (!s) return;
    if (currentKind === 'managed' && currentId && currentId !== s.id) saveDraft();
    const changed = currentKind !== 'managed' || currentId !== s.id;
    currentKind = 'managed';
    currentKey = managedKey(s);
    currentId = s.id;
    currentSession = s;
    currentObserved = null;
    if (changed) {
      resetTimelineState();
      restoreDraft(s.id);
    }
    overviewEl.classList.add('hidden');
    stageEl.classList.remove('hidden');
    stageEl.classList.remove('observed');
    applyPanelVisibility();
    setChatAvatar(s.cwd);
    sessionView.classList.remove('hidden');
    updateHeader(s);
    renderSidebar();
    renderOverview();
    renderTimeline();
    loadTimeline(false);
    connect(s.id);
    loadPermissions(s.id);
    closeDrawer();
  }

  // selectObserved opens the read-only Timeline. It deliberately does not
  // connect the Attach WebSocket and hides the Prompt Box and managed-session
  // actions.
  function selectObserved(o) {
    if (!o) return;
    if (currentKind === 'managed' && currentId) saveDraft();
    const changed = currentKind !== 'observed' || currentKey !== 'o:' + o.claudeSessionId;
    currentKind = 'observed';
    currentKey = 'o:' + o.claudeSessionId;
    currentId = null;
    currentSession = null;
    currentObserved = o;
    if (changed) resetTimelineState();
    disconnect();
    closeTerminal();
    overviewEl.classList.add('hidden');
    stageEl.classList.remove('hidden');
    stageEl.classList.add('observed');
    setChatAvatar(o.cwd);
    sessionView.classList.remove('hidden');
    updateObservedHeader(o);
    renderSidebar();
    renderOverview();
    renderTimeline();
    loadTimeline(false);
    closeDrawer();
  }

  function showTerminal() {
    if (!currentId) return;
    terminalOpen = true;
    terminalPane.classList.remove('hidden');
    btnTerminal.setAttribute('aria-pressed', 'true');
    btnTerminal.title = '收起终端';
    setKeybarEnabled(true);
    ensureTerm();
    feedPending();
    requestAnimationFrame(() => {
      doFit();
      if (termAdapter) {
        termAdapter.scrollToBottom();
        termAdapter.focus();
      }
    });
  }

  function closeTerminal() {
    terminalOpen = false;
    terminalPane.classList.add('hidden');
    btnTerminal.setAttribute('aria-pressed', 'false');
    btnTerminal.title = '终端';
    setKeybarEnabled(false);
  }

  btnBack.addEventListener('click', showOverview);
  btnResume.addEventListener('click', () => {
    if (currentObserved) takeOverObserved(currentObserved);
  });
  btnTerminal.addEventListener('click', () => {
    if (terminalOpen) closeTerminal();
    else showTerminal();
  });
  btnTerminalClose.addEventListener('click', closeTerminal);

  // ---------- workspace chrome ----------

  btnTheme.addEventListener('click', () => {
    setAppearance({ theme: appearance.theme === 'light' ? 'dark' : 'light' });
  });
  btnPanel.addEventListener('click', () => {
    panelVisible = !panelVisible;
    applyPanelVisibility();
  });
  btnPanelClose.addEventListener('click', () => {
    panelVisible = false;
    applyPanelVisibility();
  });
  btnFocus.addEventListener('click', showOverview);
  btnSideSettings.addEventListener('click', openSettings);
  btnTabNew.addEventListener('click', openNewForm);
  btnProjNew.addEventListener('click', openNewForm);
  sessionSearch.addEventListener('input', () => {
    sessionQuery = sessionSearch.value;
    renderSidebar();
  });
  for (const tab of document.querySelectorAll('.rp-tab')) {
    tab.addEventListener('click', () => {
      for (const t of document.querySelectorAll('.rp-tab')) {
        const on = t === tab;
        t.classList.toggle('active', on);
        t.setAttribute('aria-selected', on ? 'true' : 'false');
      }
      for (const view of document.querySelectorAll('.rp-view')) {
        view.classList.toggle('hidden', view.id !== 'rp-' + tab.dataset.rp);
      }
    });
  }
  applyPanelVisibility();

  function openNewForm() {
    if (newForm.classList.contains('hidden')) btnNew.click();
    if (window.innerWidth <= 1023) openDrawer();
    newCwd.focus();
  }

  // ---------- drawer and menus ----------

  function openDrawer() {
    sidebar.classList.add('open');
    scrim.classList.add('show');
  }

  function closeDrawer() {
    sidebar.classList.remove('open');
    scrim.classList.remove('show');
  }

  btnMenu.addEventListener('click', () => {
    if (sidebar.classList.contains('open')) closeDrawer();
    else openDrawer();
  });
  btnCloseSidebar.addEventListener('click', closeDrawer);
  scrim.addEventListener('click', closeDrawer);

  function closeMenus() {
    menuPop.classList.add('hidden');
    sessionMenu.classList.add('hidden');
    btnSettings.setAttribute('aria-expanded', 'false');
    btnSessionMenu.setAttribute('aria-expanded', 'false');
  }

  btnSettings.addEventListener('click', (ev) => {
    ev.stopPropagation();
    const willOpen = menuPop.classList.contains('hidden');
    closeMenus();
    if (willOpen) {
      menuPop.classList.remove('hidden');
      btnSettings.setAttribute('aria-expanded', 'true');
    }
  });

  btnSessionMenu.addEventListener('click', (ev) => {
    ev.stopPropagation();
    const willOpen = sessionMenu.classList.contains('hidden');
    closeMenus();
    if (willOpen) {
      sessionMenu.classList.remove('hidden');
      btnSessionMenu.setAttribute('aria-expanded', 'true');
    }
  });

  menuAppearance.addEventListener('click', (ev) => {
    ev.stopPropagation();
    closeMenus();
    openSettings();
  });
  menuUpdate.addEventListener('click', (ev) => {
    ev.stopPropagation();
    closeMenus();
    runUpdate();
  });

  sessionRename.addEventListener('click', () => {
    closeMenus();
    if (currentSession) renameSession(currentSession);
  });
  sessionRestart.addEventListener('click', () => {
    closeMenus();
    if (currentSession) restartSession(currentSession, true);
  });
  sessionFresh.addEventListener('click', () => {
    closeMenus();
    if (currentSession) restartSession(currentSession, false);
  });
  sessionClose.addEventListener('click', () => {
    closeMenus();
    if (currentSession) closeSession(currentSession);
  });

  document.addEventListener('click', (ev) => {
    if (!menuPop.classList.contains('hidden') || !sessionMenu.classList.contains('hidden')) {
      if (ev.target.closest('.dropdown')) return;
      closeMenus();
    }
    if (settingsEl.classList.contains('hidden')) return;
    if (settingsEl.contains(ev.target)) return;
    closeSettings();
  });

  document.addEventListener('keydown', (ev) => {
    if (ev.key !== 'Escape') return;
    if (!menuPop.classList.contains('hidden') || !sessionMenu.classList.contains('hidden')) {
      closeMenus();
      return;
    }
    if (sidebar.classList.contains('open')) {
      closeDrawer();
      return;
    }
    if (!settingsEl.classList.contains('hidden')) {
      closeSettings();
      return;
    }
    if (terminalOpen) {
      closeTerminal();
      return;
    }
    if (currentKind) showOverview();
  });

  // ---------- new session ----------

  btnNew.addEventListener('click', () => {
    const willOpen = newForm.classList.contains('hidden');
    newForm.classList.toggle('hidden');
    btnNew.setAttribute('aria-expanded', willOpen ? 'true' : 'false');
    newError.textContent = '';
    if (willOpen) newCwd.focus();
  });

  el('btn-cancel-new').addEventListener('click', () => {
    newForm.classList.add('hidden');
    btnNew.setAttribute('aria-expanded', 'false');
    newError.textContent = '';
  });

  newForm.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    newError.textContent = '';
    try {
      const created = await api('/api/sessions', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: newName.value.trim(), cwd: newCwd.value.trim() })
      });
      newName.value = '';
      newForm.classList.add('hidden');
      btnNew.setAttribute('aria-expanded', 'false');
      await refreshSessions();
      const picked = sessions.find((x) => x.id === created.id) || created;
      selectSession(picked);
    } catch (err) {
      if (!handleAuthError(err)) newError.textContent = err.message;
    }
  });

  // ---------- markdown ----------

  function renderMarkdown(text) {
    if (!text) return '';
    if (!window.marked || !window.DOMPurify) {
      return escapeHtml(text).replace(/\n/g, '<br>');
    }
    try {
      const html = window.marked.parse(text, { gfm: true, breaks: false });
      return window.DOMPurify.sanitize(html, {
        USE_PROFILES: { html: true },
        ADD_ATTR: ['target', 'rel']
      });
    } catch (e) {
      return escapeHtml(text);
    }
  }

  function hardenLinks(root) {
    for (const a of root.querySelectorAll('a[href]')) {
      a.target = '_blank';
      a.rel = 'noopener noreferrer';
    }
  }

  function markdownBlock(text, cls) {
    const div = make('div', cls || 'md');
    div.innerHTML = renderMarkdown(text);
    hardenLinks(div);
    return div;
  }

  // ---------- timeline ----------

  function itemKey(it) {
    return [
      it.offset,
      it.kind,
      it.id || '',
      it.name || '',
      it.role || '',
      it.text ? it.text.length : 0,
      it.text ? it.text.slice(0, 48) : ''
    ].join('|');
  }

  function mergeItems(existing, incoming) {
    const map = new Map();
    for (const it of existing) map.set(itemKey(it), it);
    for (const it of incoming) map.set(itemKey(it), it);
    return Array.from(map.values()).sort((a, b) => a.offset - b.offset);
  }

  // ---------- live hook items ----------

  function statusRank(status) {
    if (status === 'ok' || status === 'error') return 2;
    if (status === 'running') return 1;
    return 0;
  }

  // mergeToolItem overlays a live hook update onto an existing Tool Card. The
  // Transcript keeps its richer fields (diff, todos, permission); the hook only
  // makes status/result current, and a stale running event cannot reopen a
  // completed card.
  function mergeToolItem(history, live) {
    const merged = Object.assign({}, history);
    if (statusRank(live.status) >= statusRank(history.status)) {
      if (live.status) merged.status = live.status;
      if (live.result) merged.result = live.result;
      if (live.truncated) merged.truncated = true;
    }
    if (!merged.input && live.input) merged.input = live.input;
    if ((!merged.name || merged.name === 'unknown') && live.name) merged.name = live.name;
    if (live.truncated) merged.truncated = true;
    return merged;
  }

  function liveKey(item) {
    if (item.kind === 'tool' && item.id) return 'tool:' + item.id;
    if (item.kind === 'message' && item.role === 'user') return 'user:' + (item.text || '').trim();
    if (item.kind === 'notice') return 'notice:' + (item.text || '');
    return 'other:' + item.kind + ':' + item.offset;
  }

  // mergeLiveLists combines the server's live snapshot with locally received
  // events, keeping one entry per logical item.
  function mergeLiveLists(base, incoming) {
    const out = [];
    const index = new Map();
    for (const item of (base || []).concat(incoming || [])) {
      const key = liveKey(item);
      if (index.has(key)) {
        const i = index.get(key);
        out[i] = item.kind === 'tool' ? mergeToolItem(out[i], item) : item;
        continue;
      }
      index.set(key, out.length);
      out.push(item);
    }
    return out;
  }

  // mergeTimeline renders Transcript history plus live hook items, deduping a
  // live tool by tool_use_id and a live prompt by text.
  function mergeTimeline(history, live) {
    const out = history.slice();
    const toolIndex = new Map();
    out.forEach((it, i) => {
      if (it.kind === 'tool' && it.id) toolIndex.set(it.id, i);
    });
    const prompts = new Set();
    out.forEach((it) => {
      if (it.kind === 'message' && it.role === 'user') prompts.add((it.text || '').trim());
    });
    for (const item of live) {
      if (item.kind === 'tool' && item.id && toolIndex.has(item.id)) {
        const i = toolIndex.get(item.id);
        out[i] = mergeToolItem(out[i], item);
        continue;
      }
      if (item.kind === 'message' && item.role === 'user' &&
          prompts.has((item.text || '').trim())) {
        continue;
      }
      out.push(item);
    }
    return out.sort((a, b) => a.offset - b.offset);
  }

  // nextLiveOffset sorts after Transcript byte offsets while staying inside
  // JavaScript's safe integer range.
  function nextLiveOffset() {
    liveSeq += 1;
    return Date.now() * 1000 + (liveSeq % 1000);
  }

  function truncateText(text, limit) {
    if (!text || text.length <= limit) return text;
    return text.slice(0, limit) + '\n…（内容已截断）';
  }

  function hookResultText(ev) {
    let text = '';
    if (ev.hook_event_name === 'PostToolUseFailure' && ev.error) {
      text = ev.error;
    } else {
      const r = ev.tool_response;
      if (typeof r === 'string') {
        text = r;
      } else if (r && typeof r === 'object') {
        if (typeof r.stdout === 'string' || typeof r.stderr === 'string') {
          const parts = [];
          if (r.stdout) parts.push(r.stdout);
          if (r.stderr) parts.push('[stderr]\n' + r.stderr);
          text = parts.join('\n');
        } else {
          text = prettyJSON(r);
        }
      }
    }
    if (ev.is_interrupt) text = (text ? text + '\n' : '') + '[已中断]';
    return truncateText(text, 32 * 1024);
  }

  async function loadTimeline(older) {
    if (!currentKind || !currentKey || timelineLoading) return;
    if (older && timelineBefore <= 0) return;
    const kind = currentKind;
    const key = currentKey;
    const managedId = currentId;
    // currentKey is the DOM key ('o:<claudeSessionId>'). The observed API route
    // takes the bare Claude Session ID, so never send the prefixed key there.
    const observedId = kind === 'observed' && currentObserved
      ? currentObserved.claudeSessionId
      : '';
    if (kind === 'observed' && !observedId) return;
    const seq = ++timelineSeq;
    timelineLoading = true;
    timelineError = '';
    renderTimeline();

    const params = new URLSearchParams({ limit: '100' });
    if (older && timelineBefore > 0) params.set('before', String(timelineBefore));
    const url = kind === 'observed'
      ? '/api/observed/' + encodeURIComponent(observedId) + '/timeline?' + params.toString()
      : '/api/sessions/' + encodeURIComponent(managedId) + '/timeline?' + params.toString();

    try {
      const tl = await api(url);
      if (seq !== timelineSeq || currentKind !== kind || currentKey !== key) return;
      timelineUnavailable = !!tl.unavailable;
      timelineReason = tl.reason || '';
      const items = tl.items || [];
      if (older) {
        timelineItems = mergeItems(timelineItems, items);
        timelineOlderLoaded = true;
        timelineBefore = tl.before || 0;
        timelineHasMore = !!tl.hasMore;
      } else if (timelineOlderLoaded) {
        timelineItems = mergeItems(timelineItems, items);
      } else {
        timelineItems = items;
        timelineBefore = tl.before || 0;
        timelineHasMore = !!tl.hasMore;
        // Keep a locally received event that raced this response.
        liveItems = mergeLiveLists(tl.liveItems || [], liveItems);
      }
    } catch (err) {
      if (seq !== timelineSeq) return;
      if (!handleAuthError(err)) timelineError = err.message;
    } finally {
      if (seq === timelineSeq) {
        timelineLoading = false;
        renderTimeline({ prepend: older });
      }
    }
  }

  function renderTimeline(options) {
    options = options || {};
    const oldHeight = timelineEl.scrollHeight;
    const oldTop = timelineEl.scrollTop;
    const nearBottom = oldHeight - oldTop - timelineEl.clientHeight < 140;

    timelineItemsEl.textContent = '';
    timelineStatusEl.classList.add('hidden');
    timelineStatusEl.textContent = '';
    timelineStatusEl.className = 'timeline-status hidden';

    timelineMoreEl.classList.toggle('hidden',
      !(timelineHasMore && timelineBefore > 0 && !timelineUnavailable));
    timelineMoreEl.disabled = timelineLoading;

    if (timelineError) {
      timelineStatusEl.textContent = '读取时间线失败：' + timelineError;
      timelineStatusEl.classList.remove('hidden');
      timelineStatusEl.classList.add('error');
    } else if (timelineUnavailable) {
      timelineStatusEl.textContent = timelineReason || '暂无时间线';
      timelineStatusEl.classList.remove('hidden');
    } else if (timelineLoading && !timelineItems.length) {
      timelineStatusEl.textContent = '正在读取时间线…';
      timelineStatusEl.classList.remove('hidden');
    }

    if (!timelineItems.length && !liveItems.length) {
      if (!timelineUnavailable) {
        const empty = currentKind === 'observed'
          ? '这个观察会话还没有可读的时间线。'
          : '暂无时间线。Prompt Box 发送的内容会出现在这里。';
        timelineItemsEl.appendChild(make('p', 'timeline-empty', empty));
      }
    } else {
      const frag = document.createDocumentFragment();
      for (const item of mergeTimeline(timelineItems, liveItems)) frag.appendChild(renderItem(item));
      timelineItemsEl.appendChild(frag);
    }

    if (options.prepend) {
      const delta = timelineEl.scrollHeight - oldHeight;
      timelineEl.scrollTop = oldTop + delta;
    } else if (nearBottom || !oldHeight) {
      requestAnimationFrame(() => { timelineEl.scrollTop = timelineEl.scrollHeight; });
    } else {
      // Replacing the list resets scrollTop in most browsers; keep the reader
      // where they were when a background refresh lands.
      timelineEl.scrollTop = oldTop;
    }
  }

  timelineMoreEl.addEventListener('click', () => loadTimeline(true));

  function renderItem(item) {
    switch (item.kind) {
      case 'message': return renderMessage(item);
      case 'thinking': return renderThinking(item);
      case 'tool': return renderTool(item);
      case 'notice': return renderNotice(item);
      default: return make('div', 'notice info', item.text || '');
    }
  }

  function renderMessage(item) {
    const art = make('article', 'msg ' + (item.role === 'user' ? 'user' : 'assistant'));
    const head = make('div', 'msg-head');
    head.appendChild(make('span', 'msg-author', item.role === 'user' ? '你' : 'Claude'));
    if (item.timestamp) head.appendChild(make('time', 'msg-time', formatTimestamp(item.timestamp)));
    art.appendChild(head);
    art.appendChild(markdownBlock(item.text || ''));
    return art;
  }

  function applyDetailsState(details, key, defaultOpen, stateMap) {
    details.dataset.key = key;
    const known = stateMap.get(key);
    details.open = known === undefined ? defaultOpen : known;
    details.addEventListener('toggle', () => stateMap.set(key, details.open));
  }

  function renderThinking(item) {
    const details = make('details', 'thinking');
    applyDetailsState(details, 'thinking:' + itemKey(item), false, thinkingOpenState);
    const summary = make('summary', 'thinking-head');
    summary.appendChild(make('span', 'thinking-label', '思考'));
    const chars = (item.text || '').length;
    if (chars) summary.appendChild(make('span', 'thinking-size', chars + ' 字'));
    details.appendChild(summary);
    details.appendChild(make('div', 'thinking-body', item.text || ''));
    return details;
  }

  function renderNotice(item) {
    const isError = item.level === 'error';
    const notice = make('div', 'notice ' + (isError ? 'error' : 'info'));
    notice.appendChild(make('span', 'notice-mark', isError ? '!' : 'i'));
    notice.appendChild(make('span', 'notice-text', item.text || ''));
    return notice;
  }

  function toolIcon(name) {
    switch (name) {
      case 'Bash': return '$';
      case 'Edit': return '±';
      case 'Write': return '+';
      case 'Read': return '≡';
      case 'Grep': return '⌕';
      case 'Glob': return '*';
      case 'Agent':
      case 'Task': return '◈';
      case 'TodoWrite': return '☑';
      case 'ExitPlanMode': return '▤';
      default: return '·';
    }
  }

  function inputOf(item) {
    return item.input && typeof item.input === 'object' && !Array.isArray(item.input) ? item.input : {};
  }

  function firstLine(text) {
    return String(text || '').split('\n')[0];
  }

  function toolBrief(item) {
    const input = inputOf(item);
    switch (item.name) {
      case 'Bash':
        return input.description || firstLine(input.command);
      case 'Edit':
        return basename(input.file_path || (item.diff && item.diff.filePath));
      case 'Write':
        return basename(input.file_path || (item.diff && item.diff.filePath));
      case 'Read':
        return basename(input.file_path);
      case 'Grep':
        return input.pattern || '';
      case 'Glob':
        return input.pattern || '';
      case 'Agent':
      case 'Task':
        return (item.agent && item.agent.description) || input.description || input.subagent_type || '';
      case 'TodoWrite': {
        const todos = item.todos || [];
        const done = todos.filter((t) => t.status === 'completed').length;
        return todos.length ? done + '/' + todos.length + ' 完成' : '';
      }
      case 'ExitPlanMode':
        return '计划';
      default:
        return '';
    }
  }

  function permissionLabel(p) {
    if (!p) return '';
    const label = p.decision === 'reject' ? '已拒绝' : '已允许';
    return p.source ? label + ' · ' + p.source : label;
  }

  function renderTool(item) {
    // Errors and any permission decision need to be seen; thinking and
    // ordinary tool calls stay collapsed.
    const p = item.permission;
    const notablePermission = !!p;
    const openByDefault = item.status === 'error' ||
      notablePermission || item.name === 'ExitPlanMode' || !!item.plan;
    const details = make('details', 'tool-card tool-' + String(item.name || 'unknown').toLowerCase());
    applyDetailsState(details, 'tool:' + itemKey(item), openByDefault, toolOpenState);

    const summary = make('summary', 'tool-summary');
    summary.appendChild(make('span', 'tool-ico', toolIcon(item.name)));
    summary.appendChild(make('span', 'tool-name', item.name || '工具'));
    summary.appendChild(make('span', 'tool-brief', toolBrief(item)));
    const badges = make('span', 'tool-badges');
    if (item.permission) {
      const bad = item.permission.decision === 'reject';
      badges.appendChild(make('span', 'pill ' + (bad ? 'perm-bad' : 'perm-ok'), permissionLabel(item.permission)));
    }
    if (item.status === 'running') {
      badges.appendChild(make('span', 'pill running', '运行中'));
    } else if (item.status === 'error') {
      badges.appendChild(make('span', 'pill bad', '失败'));
    } else {
      badges.appendChild(make('span', 'pill ok', '完成'));
    }
    summary.appendChild(badges);
    details.appendChild(summary);

    const body = make('div', 'tool-body');
    if (item.plan) {
      body.appendChild(section('计划', markdownBlock(item.plan)));
    }
    const inputNode = renderToolInput(item);
    if (inputNode) body.appendChild(inputNode);
    if (item.diff) body.appendChild(renderDiff(item.diff));
    if (item.todos && item.todos.length) body.appendChild(renderTodos(item.todos));
    if (item.agent) body.appendChild(renderAgent(item.agent));
    if (item.result) {
      body.appendChild(preBlock('结果', item.result));
    } else if (item.status === 'running') {
      body.appendChild(make('p', 'tool-note', '运行中…'));
    }
    if (item.truncated) body.appendChild(make('p', 'tool-note', '内容已截断。'));
    details.appendChild(body);
    return details;
  }

  function section(label, node) {
    const wrap = make('div', 'tool-section');
    wrap.appendChild(make('div', 'section-label', label));
    wrap.appendChild(node);
    return wrap;
  }

  function preText(text) {
    const pre = make('pre', 'tool-result');
    pre.textContent = text;
    return pre;
  }

  function preBlock(label, text) {
    const wrap = make('div', 'tool-section');
    wrap.appendChild(make('div', 'section-label', label));
    wrap.appendChild(preText(text));
    return wrap;
  }

  function prettyJSON(value) {
    try {
      return JSON.stringify(value, null, 2);
    } catch (e) {
      return String(value);
    }
  }

  function renderToolInput(item) {
    const input = inputOf(item);
    switch (item.name) {
      case 'Bash': {
        const wrap = make('div', 'tool-section');
        wrap.appendChild(make('div', 'section-label', '命令'));
        if (input.description) wrap.appendChild(make('p', 'tool-desc', input.description));
        wrap.appendChild(preText(input.command || ''));
        return wrap;
      }
      case 'Edit':
      case 'Write': {
        const wrap = make('div', 'tool-section');
        wrap.appendChild(make('div', 'section-label', '文件'));
        wrap.appendChild(make('p', 'file-path', input.file_path || (item.diff && item.diff.filePath) || ''));
        if (item.diff) return wrap;
        if (item.name === 'Write' && input.content !== undefined) {
          wrap.appendChild(preText(input.content));
          return wrap;
        }
        if (input.old_string !== undefined) {
          wrap.appendChild(make('p', 'tool-desc', '旧内容'));
          wrap.appendChild(preText(input.old_string));
          wrap.appendChild(make('p', 'tool-desc', '新内容'));
          wrap.appendChild(preText(input.new_string || ''));
        }
        return wrap;
      }
      case 'TodoWrite':
      case 'ExitPlanMode':
      case 'Agent':
      case 'Task':
        return null;
      default:
        return preBlock('参数', prettyJSON(input));
    }
  }

  function renderDiff(diff) {
    const wrap = make('div', 'tool-section diff');
    const label = diff.filePath ? '差异 · ' + diff.filePath : '差异';
    wrap.appendChild(make('div', 'section-label', label));
    for (const h of diff.hunks || []) {
      wrap.appendChild(make('div', 'hunk-head',
        '@@ -' + h.oldStart + ',' + h.oldLines + ' +' + h.newStart + ',' + h.newLines + ' @@'));
      const lines = make('div', 'diff-lines');
      for (const line of h.lines || []) {
        const cls = line[0] === '+' ? 'add' : line[0] === '-' ? 'del' : 'ctx';
        lines.appendChild(make('div', 'diff-line ' + cls, line));
      }
      wrap.appendChild(lines);
    }
    if (diff.truncated) wrap.appendChild(make('p', 'tool-note', '差异已截断。'));
    return wrap;
  }

  function renderTodos(todos) {
    const list = make('ul', 'todos');
    for (const t of todos) {
      const status = t.status || 'pending';
      const li = make('li', 'todo ' + status);
      li.appendChild(make('span', 'todo-mark', status === 'completed' ? '✓' : status === 'in_progress' ? '•' : '○'));
      const body = make('div', 'todo-body');
      body.appendChild(make('span', 'todo-content', t.content || ''));
      if (t.activeForm && status === 'in_progress') body.appendChild(make('span', 'todo-active', t.activeForm));
      li.appendChild(body);
      list.appendChild(li);
    }
    return list;
  }

  function renderAgent(agent) {
    const wrap = make('div', 'tool-section agent');
    const meta = [];
    if (agent.subagentType) meta.push(agent.subagentType);
    if (agent.model) meta.push(agent.model);
    if (agent.agentId) meta.push('agent ' + agent.agentId);
    if (agent.status) meta.push(agent.status);
    if (agent.async) meta.push('async');
    if (meta.length) wrap.appendChild(make('div', 'agent-meta', meta.join(' · ')));
    if (agent.description) wrap.appendChild(make('p', 'agent-desc', agent.description));
    if (agent.prompt) wrap.appendChild(preBlock('提示', agent.prompt));
    return wrap;
  }

  // ---------- permission cards ----------

  // setPermissionNote shows a transient result after a decision or a fail-open
  // fallback. It never blocks the shelf, so a second card stays usable, and it
  // keeps the shelf visible when the last card has just been removed.
  function setPermissionNote(text, isError) {
    permissionNoteEl.textContent = text;
    permissionNoteEl.classList.toggle('error', !!isError);
    permissionNoteEl.classList.remove('hidden');
    permissionNoteVisible = true;
    renderPermissions();
    if (permissionNoteTimer) clearTimeout(permissionNoteTimer);
    permissionNoteTimer = setTimeout(() => {
      permissionNoteTimer = null;
      permissionNoteVisible = false;
      permissionNoteEl.classList.add('hidden');
      renderPermissions();
    }, 4000);
  }

  // clearPermissionNote drops a note when leaving the Session; a stale note
  // must not keep the shelf open on the overview or another Session.
  function clearPermissionNote() {
    if (permissionNoteTimer) {
      clearTimeout(permissionNoteTimer);
      permissionNoteTimer = null;
    }
    permissionNoteVisible = false;
    permissionNoteEl.classList.add('hidden');
    permissionNoteEl.textContent = '';
  }

  function upsertPermissionCard(card) {
    if (!card || !card.id) return;
    if (resolvedPermissionIDs.has(card.id)) return;
    const i = permissionCards.findIndex((c) => c.id === card.id);
    if (i >= 0) permissionCards[i] = card;
    else permissionCards.push(card);
    renderPermissions();
  }

  function removePermissionCard(id) {
    if (!id) return;
    if (resolvedPermissionIDs.size > 500) resolvedPermissionIDs.clear();
    resolvedPermissionIDs.add(id);
    const before = permissionCards.length;
    permissionCards = permissionCards.filter((c) => c.id !== id);
    if (permissionCards.length !== before) renderPermissions();
  }

  function renderPermissions() {
    const untrusted = !!(currentSession && currentSession.trusted === false);
    const show = !!currentId &&
      (permissionCards.length > 0 || untrusted || permissionNoteVisible);
    permissionShelf.classList.toggle('hidden', !show);
    if (!show) {
      permissionCardsEl.textContent = '';
      return;
    }
    const frag = document.createDocumentFragment();
    // Hooks do not run before workspace trust is accepted, so no card can
    // arrive here. Say what that means and send the user to the terminal.
    if (untrusted) {
      frag.appendChild(make('p', 'permission-trust',
        '该工作目录尚未接受 workspace trust：权限卡片与 hooks 实时事件暂不可用。' +
        '请打开终端接受信任，并在终端处理权限弹窗。'));
    }
    for (const card of permissionCards) frag.appendChild(renderPermissionCard(card));
    permissionCardsEl.textContent = '';
    permissionCardsEl.appendChild(frag);
  }

  // renderPermissionCard displays the tool call in a form safe for phones.
  // Everything is created with textContent: tool input is untrusted.
  function renderPermissionCard(card) {
    const node = make('article', 'permission-card');
    const head = make('div', 'permission-head');
    head.appendChild(make('span', 'permission-tool', (card.toolName || '工具') + ' 请求权限'));
    if (card.permissionMode) head.appendChild(make('span', 'permission-mode', card.permissionMode));
    node.appendChild(head);
    node.appendChild(make('div', 'section-label', '工具输入'));
    node.appendChild(preText(prettyJSON(card.toolInput === undefined ? {} : card.toolInput)));
    const suggestions = card.permissionSuggestions || card.permission_suggestions;
    if (suggestions && (!Array.isArray(suggestions) || suggestions.length)) {
      const details = make('details', 'permission-suggestions');
      details.appendChild(make('summary', 'section-label', '权限建议'));
      details.appendChild(preText(prettyJSON(suggestions)));
      node.appendChild(details);
    }
    const actions = make('div', 'permission-actions');
    actions.appendChild(permissionButton('允许一次', 'primary', () => decidePermission(card.id, 'allow')));
    actions.appendChild(permissionButton('拒绝', 'danger', () => decidePermission(card.id, 'deny')));
    actions.appendChild(permissionButton('去终端处理', '', () => decidePermission(card.id, 'terminal')));
    node.appendChild(actions);
    return node;
  }

  function permissionButton(label, cls, handler) {
    const button = make('button', cls || '', label);
    button.type = 'button';
    button.addEventListener('click', handler);
    return button;
  }

  function decisionNote(decision) {
    switch (decision) {
      case 'allow': return '已在网页允许一次。';
      case 'deny': return '已在网页拒绝。';
      case 'terminal': return '已交给终端处理，请在终端确认权限弹窗。';
      case 'timeout': return '等待网页审批超时，已回落到终端权限弹窗。';
      default: return '权限请求已处理。';
    }
  }

  async function decidePermission(id, decision) {
    try {
      await api('/api/permissions/' + encodeURIComponent(id), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ decision: decision })
      });
      removePermissionCard(id);
      setPermissionNote(decisionNote(decision), decision === 'timeout');
      if (decision === 'terminal') showTerminal();
      await refreshSessions();
    } catch (err) {
      if (err.status === 404 || err.status === 409) {
        removePermissionCard(id);
        setPermissionNote('这张权限卡片已失效，请在终端确认权限。', true);
        await refreshSessions();
        return;
      }
      if (!handleAuthError(err)) setPermissionNote('处理权限失败：' + err.message, true);
    }
  }

  // loadPermissions restores the shelf after a reload or a WebSocket gap.
  async function loadPermissions(id) {
    if (!id) return;
    try {
      const body = await api('/api/permissions?session=' + encodeURIComponent(id));
      if (currentId !== id) return;
      permissionCards = ((body && body.cards) || [])
        .filter((card) => card && card.id && !resolvedPermissionIDs.has(card.id));
      renderPermissions();
    } catch (err) {
      if (!handleAuthError(err) && currentId === id) {
        setPermissionNote('读取权限卡片失败：' + err.message, true);
      }
    }
  }

  // ---------- prompt box ----------

  function autoGrowPrompt() {
    promptInput.style.height = 'auto';
    promptInput.style.height = Math.min(promptInput.scrollHeight, 180) + 'px';
  }

  promptInput.addEventListener('input', autoGrowPrompt);
  promptInput.addEventListener('keydown', (ev) => {
    if (ev.key === 'Enter' && !ev.shiftKey) {
      ev.preventDefault();
      sendPrompt();
    }
  });
  promptForm.addEventListener('submit', (ev) => {
    ev.preventDefault();
    sendPrompt();
  });

  let sendingPrompt = false;

  async function sendPrompt() {
    if (!currentId || sendingPrompt) return;
    const text = promptInput.value;
    if (!text.trim()) return;
    const id = currentId;
    sendingPrompt = true;
    promptSend.disabled = true;
    promptError.textContent = '';
    try {
      await api('/api/sessions/' + encodeURIComponent(id) + '/input', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ data: encodeText(text + '\r') })
      });
      if (currentId === id) {
        promptInput.value = '';
        drafts.delete(id);
        autoGrowPrompt();
      }
      // The Transcript is written asynchronously; catch it after the TUI has
      // echoed the prompt and the model has started answering.
      setTimeout(() => {
        if (currentId === id && !timelineOlderLoaded) loadTimeline(false);
      }, 800);
      setTimeout(() => {
        if (currentId === id && !timelineOlderLoaded) loadTimeline(false);
      }, 2400);
    } catch (err) {
      if (!handleAuthError(err)) promptError.textContent = err.message;
    } finally {
      sendingPrompt = false;
      promptSend.disabled = false;
      if (currentId === id) promptInput.focus();
    }
  }

  // ---------- terminal adapter ----------

  const fontFamilies = ['jetbrains', 'system', 'cascadia', 'noto'];

  function createTerminalAdapter(container) {
    return window.TerminalPane.create(container, {
      appearance: appearance,
      onData: (data) => sendInput(consumeCtrlLatch(data)),
      onResize: () => scheduleFit(150)
    });
  }

  function ensureTerm() {
    if (termAdapter) return termAdapter;
    termAdapter = createTerminalAdapter(termEl);
    return termAdapter;
  }

  function bufferBytes(bytes) {
    pendingBytes.push(bytes);
    pendingBytesSize += bytes.length;
    while (pendingBytesSize > 2 * 1024 * 1024 && pendingBytes.length > 1) {
      pendingBytesSize -= pendingBytes[0].length;
      pendingBytes.shift();
    }
  }

  function feedPending() {
    if (!termAdapter) return;
    for (const chunk of pendingBytes) termAdapter.feed(chunk);
    pendingBytes = [];
    pendingBytesSize = 0;
  }

  function scheduleFit(delay) {
    if (fitTimer) clearTimeout(fitTimer);
    fitTimer = setTimeout(doFit, delay);
  }

  function doFit() {
    fitTimer = null;
    if (!termAdapter || !terminalOpen) return;
    const size = termAdapter.fit();
    if (!size) return;
    if (size.cols !== lastCols || size.rows !== lastRows) {
      lastCols = size.cols;
      lastRows = size.rows;
      if (socket && socket.readyState === WebSocket.OPEN) {
        socket.send(JSON.stringify({ type: 'resize', cols: size.cols, rows: size.rows }));
      }
    }
  }

  // ---------- key bar ----------

  const keyBytes = {
    esc: '\x1b',
    tab: '\t',
    'shift-tab': '\x1b[Z',
    enter: '\r',
    left: '\x1b[D',
    up: '\x1b[A',
    down: '\x1b[B',
    right: '\x1b[C',
    'ctrl-a': '\x01',
    'ctrl-c': '\x03',
    'ctrl-d': '\x04',
    'ctrl-e': '\x05',
    'ctrl-l': '\x0c',
    'ctrl-r': '\x12',
    'ctrl-u': '\x15'
  };

  function setCtrlLatch(on) {
    ctrlLatch.setAttribute('aria-pressed', on ? 'true' : 'false');
  }

  function setKeybarEnabled(on) {
    keybar.classList.toggle('enabled', on);
  }

  function ctrlByteFor(ch) {
    const code = ch.charCodeAt(0);
    if (code >= 0x61 && code <= 0x7a) return String.fromCharCode(code - 0x60);
    if (code >= 0x41 && code <= 0x5a) return String.fromCharCode(code - 0x40);
    if (code === 0x20) return '\x00';
    if (code === 0x3f) return '\x7f';
    return null;
  }

  function consumeCtrlLatch(text) {
    if (ctrlLatch.getAttribute('aria-pressed') !== 'true') return text;
    if (text.length !== 1 || /[\x00-\x1f]/.test(text)) {
      setCtrlLatch(false);
      return text;
    }
    setCtrlLatch(false);
    const b = ctrlByteFor(text);
    return b === null ? text : b;
  }

  keybar.addEventListener('pointerdown', (ev) => {
    if (ev.target.closest('button')) ev.preventDefault();
  });

  ctrlLatch.addEventListener('click', () => {
    setCtrlLatch(ctrlLatch.getAttribute('aria-pressed') !== 'true');
  });

  keybar.addEventListener('click', (ev) => {
    const btn = ev.target.closest('button[data-key]');
    if (!btn) return;
    ev.preventDefault();
    const bytes = keyBytes[btn.dataset.key];
    if (!bytes) return;
    sendInput(consumeCtrlLatch(bytes));
  });

  // Terminal search.
  termSearch.addEventListener('input', () => {
    if (termAdapter) termAdapter.search(termSearch.value, 1);
  });
  termSearch.addEventListener('keydown', (ev) => {
    if (ev.key === 'Enter') {
      ev.preventDefault();
      if (termAdapter) termAdapter.search(termSearch.value, ev.shiftKey ? -1 : 1);
    } else if (ev.key === 'Escape') {
      termSearch.value = '';
      if (termAdapter) termAdapter.search('', 1);
    }
  });
  termSearchPrev.addEventListener('click', () => {
    if (termAdapter) termAdapter.search(termSearch.value, -1);
  });
  termSearchNext.addEventListener('click', () => {
    if (termAdapter) termAdapter.search(termSearch.value, 1);
  });

  // ---------- websocket ----------

  function sendInput(text) {
    if (socket && socket.readyState === WebSocket.OPEN) {
      socket.send(JSON.stringify({ type: 'input', data: encodeText(text) }));
    }
  }

  function connect(id) {
    disconnect();
    attachEnded = false;
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    const url = proto + '://' + location.host + '/api/ws?session=' + encodeURIComponent(id);
    const ws = new WebSocket(url);
    socket = ws;
    inReplay = true;
    setConn('连接中…', 'wait');

    ws.onopen = () => {
      if (socket !== ws) return;
      reconnectAttempt = 0;
      setConn('已连接', 'ok');
      if (terminalOpen) doFit();
    };

    ws.onmessage = (ev) => {
      if (socket !== ws) return;
      let msg;
      try { msg = JSON.parse(ev.data); } catch (e) { return; }
      handleFrame(msg);
    };

    ws.onclose = () => {
      if (socket !== ws) return;
      socket = null;
      setConn('已断开', 'bad');
      scheduleReconnect(id);
    };

    ws.onerror = () => {
      if (socket !== ws) return;
      setConn('连接错误', 'bad');
    };
  }

  function disconnect() {
    if (reconnectTimer) {
      clearTimeout(reconnectTimer);
      reconnectTimer = null;
    }
    reconnectAttempt = 0;
    if (socket) {
      const ws = socket;
      socket = null;
      try { ws.close(); } catch (e) { /* ignore */ }
    }
    setConn('未连接', '');
  }

  function scheduleReconnect(id) {
    if (currentId !== id || reconnectTimer || attachEnded) return;
    const delay = Math.min(30000, 1000 * Math.pow(2, reconnectAttempt));
    reconnectAttempt++;
    setConn('重连中（' + Math.round(delay / 1000) + ' 秒）', 'wait');
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null;
      if (currentId === id) connect(id);
    }, delay);
  }

  function setConn(text, cls) {
    connEl.textContent = text;
    connEl.className = 'conn' + (cls ? ' ' + cls : '');
    connEl.title = claudePath ? ('claude: ' + claudePath) : text;
  }

  function handleFrame(msg) {
    switch (msg.type) {
      case 'scrollback': {
        const bytes = b64decode(msg.data);
        if (termAdapter) {
          termAdapter.reset();
          termAdapter.feed(bytes);
          pendingBytes = [];
          pendingBytesSize = 0;
          if (terminalOpen) termAdapter.scrollToBottom();
        } else {
          pendingBytes = [bytes];
          pendingBytesSize = bytes.length;
        }
        inReplay = false;
        break;
      }
      case 'output': {
        const bytes = b64decode(msg.data);
        inReplay = false;
        if (termAdapter) termAdapter.feed(bytes);
        else bufferBytes(bytes);
        break;
      }
      case 'exit':
        attachEnded = true;
        setConn('会话已退出', 'bad');
        if (reconnectTimer) {
          clearTimeout(reconnectTimer);
          reconnectTimer = null;
        }
        if (termAdapter) termAdapter.feed(new TextEncoder().encode('\r\n[会话已退出]\r\n'));
        setKeybarEnabled(false);
        refreshSessions();
        if (currentId && !timelineOlderLoaded) loadTimeline(false);
        break;
      default:
        break;
    }
  }

  // ---------- realtime events ----------

  function connectEvents() {
    if (eventsSocket) return;
    if (eventsReconnectTimer) {
      clearTimeout(eventsReconnectTimer);
      eventsReconnectTimer = null;
    }
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    const ws = new WebSocket(proto + '://' + location.host + '/api/events');
    eventsSocket = ws;

    ws.onopen = () => {
      if (eventsSocket === ws) eventsReconnectAttempt = 0;
    };

    ws.onmessage = (ev) => {
      if (eventsSocket !== ws) return;
      let msg;
      try { msg = JSON.parse(ev.data); } catch (e) { return; }
      if (msg.type === 'hook') handleHookFrame(msg);
      else if (msg.type === 'permission') handlePermissionFrame(msg);
      else if (msg.type === 'permission_resolved') handlePermissionResolvedFrame(msg);
    };

    ws.onclose = () => {
      if (eventsSocket !== ws) return;
      eventsSocket = null;
      scheduleEventsReconnect();
    };

    ws.onerror = () => {
      // onclose follows and schedules the retry.
    };
  }

  function scheduleEventsReconnect() {
    if (eventsReconnectTimer || !appEl || appEl.classList.contains('hidden')) return;
    const delay = Math.min(30000, 1000 * Math.pow(2, eventsReconnectAttempt));
    eventsReconnectAttempt++;
    eventsReconnectTimer = setTimeout(() => {
      eventsReconnectTimer = null;
      connectEvents();
    }, delay);
  }

  function disconnectEvents() {
    if (eventsReconnectTimer) {
      clearTimeout(eventsReconnectTimer);
      eventsReconnectTimer = null;
    }
    eventsReconnectAttempt = 0;
    if (eventsSocket) {
      const ws = eventsSocket;
      eventsSocket = null;
      try { ws.close(); } catch (e) { /* ignore */ }
    }
  }

  function handleHookFrame(msg) {
    if (!msg || !msg.event) return;
    const sid = msg.sessionId;
    const s = sessions.find((x) => x.id === sid);
    const prevActivity = s ? s.activity : '';
    if (s) {
      s.activity = msg.activity || s.activity;
      s.hooksActive = true;
    } else {
      // A Session created elsewhere: fetch the list so it appears.
      refreshSessions();
    }

    if (sid === currentId) {
      applyTimelineEvent(msg.event);
      if (currentSession && currentSession.id === sid) {
        currentSession.activity = s ? s.activity : currentSession.activity;
        currentSession.hooksActive = true;
        updateHeader(currentSession);
      }
      renderTimeline();
    }

    if (prevActivity !== (s && s.activity)) {
      renderSidebar();
      renderOverview();
      updateDocumentTitle();
    }
  }

  // handlePermissionFrame shows a card as soon as Claude asks for approval. It
  // also turns the Session's Activity to 需要你 for the sidebar and title.
  function handlePermissionFrame(msg) {
    if (!msg || !msg.card) return;
    const sid = msg.sessionId;
    const s = sessions.find((x) => x.id === sid);
    if (s) {
      if (msg.activity) s.activity = msg.activity;
      s.hooksActive = true;
    } else {
      refreshSessions();
    }
    if (sid === currentId) {
      if (currentSession && currentSession.id === sid) {
        if (msg.activity) currentSession.activity = msg.activity;
        currentSession.hooksActive = true;
        updateHeader(currentSession);
      }
      upsertPermissionCard(msg.card);
    }
    if (s) {
      renderSidebar();
      renderOverview();
      updateDocumentTitle();
    }
  }

  // handlePermissionResolvedFrame removes a card resolved by another client,
  // the terminal fallback, or the timeout.
  function handlePermissionResolvedFrame(msg) {
    if (!msg) return;
    const sid = msg.sessionId;
    const s = sessions.find((x) => x.id === sid);
    if (s && msg.activity) s.activity = msg.activity;
    if (sid === currentId) {
      const wasPresent = permissionCards.some((c) => c.id === msg.cardId);
      removePermissionCard(msg.cardId);
      // The acting tab already showed its own note; avoid a duplicate.
      if (wasPresent && msg.decision && msg.decision !== 'cancel') {
        setPermissionNote(decisionNote(msg.decision), msg.decision === 'timeout');
      }
      if (currentSession && currentSession.id === sid && msg.activity) {
        currentSession.activity = msg.activity;
        updateHeader(currentSession);
      }
    }
    if (s) {
      renderSidebar();
      renderOverview();
      updateDocumentTitle();
    }
  }

  // applyTimelineEvent mirrors a hook event into the live Timeline. It runs
  // before the Transcript poll so tool calls appear as they happen.
  function applyTimelineEvent(ev) {
    switch (ev.hook_event_name) {
      case 'PreToolUse':
        upsertLiveTool(ev, 'running', '', false);
        break;
      case 'PostToolUse':
        upsertLiveTool(ev, 'ok', hookResultText(ev), false);
        break;
      case 'PostToolUseFailure':
        upsertLiveTool(ev, 'error', hookResultText(ev), false);
        break;
      case 'UserPromptSubmit':
        if ((ev.prompt || '').trim()) {
          liveItems.push({
            kind: 'message',
            role: 'user',
            text: ev.prompt,
            offset: nextLiveOffset(),
            timestamp: new Date().toISOString()
          });
        }
        break;
      case 'SessionEnd': {
        let text = '会话已结束';
        if (ev.reason) text += '（' + ev.reason + '）';
        liveItems.push({
          kind: 'notice',
          level: 'info',
          text: text,
          offset: nextLiveOffset(),
          timestamp: new Date().toISOString()
        });
        break;
      }
      default:
        break;
    }
    liveItems = mergeLiveLists(liveItems, []);
  }

  function upsertLiveTool(ev, status, result, truncated) {
    const id = ev.tool_use_id || '';
    const input = ev.tool_input && typeof ev.tool_input === 'object' ? ev.tool_input : null;
    if (id) {
      for (const item of liveItems) {
        if (item.kind === 'tool' && item.id === id) {
          if (ev.tool_name) item.name = ev.tool_name;
          if (input) item.input = input;
          if (statusRank(status) >= statusRank(item.status)) {
            item.status = status;
            if (result) item.result = result;
            if (truncated) item.truncated = true;
          }
          return;
        }
      }
      for (const item of timelineItems) {
        if (item.kind === 'tool' && item.id === id) {
          Object.assign(item, mergeToolItem(item, {
            status, result, input, name: ev.tool_name, truncated
          }));
          return;
        }
      }
    }
    liveItems.push({
      id: id,
      kind: 'tool',
      name: ev.tool_name || '工具',
      input: input || {},
      result: result || '',
      status: status,
      truncated: !!truncated,
      offset: nextLiveOffset(),
      timestamp: new Date().toISOString()
    });
  }

  // ---------- appearance ----------

  const settingsKey = 'cms.appearance.v1';
  const fontSizeMin = 12;
  const fontSizeMax = 28;
  let appearance = loadAppearance();

  function loadAppearance() {
    const defaults = { theme: 'light', fontSize: 14, cursorBlink: true, fontFamily: 'jetbrains' };
    let saved = {};
    try {
      saved = JSON.parse(localStorage.getItem(settingsKey)) || {};
    } catch (e) { /* storage unavailable or corrupt: use defaults */ }
    const fontSize = Number(saved.fontSize);
    return {
      theme: saved.theme === 'dark' ? 'dark' : defaults.theme,
      fontSize: Number.isInteger(fontSize) && fontSize >= fontSizeMin && fontSize <= fontSizeMax
        ? fontSize : defaults.fontSize,
      cursorBlink: saved.cursorBlink !== false,
      fontFamily: fontFamilies.indexOf(saved.fontFamily) >= 0
        ? saved.fontFamily : defaults.fontFamily
    };
  }

  function saveAppearance() {
    try {
      localStorage.setItem(settingsKey, JSON.stringify(appearance));
    } catch (e) { /* private mode or full storage: settings last for this page only */ }
  }

  function applyAppearance() {
    document.documentElement.dataset.theme = appearance.theme;
    fontSizeEl.textContent = String(appearance.fontSize);
    cursorBlinkEl.checked = appearance.cursorBlink;
    for (const b of settingsEl.querySelectorAll('[data-theme-choice]')) {
      b.setAttribute('aria-pressed', b.dataset.themeChoice === appearance.theme ? 'true' : 'false');
    }
    for (const b of settingsEl.querySelectorAll('[data-font-choice]')) {
      b.setAttribute('aria-pressed', b.dataset.fontChoice === appearance.fontFamily ? 'true' : 'false');
    }
    document.getElementById('font-dec').disabled = appearance.fontSize <= fontSizeMin;
    document.getElementById('font-inc').disabled = appearance.fontSize >= fontSizeMax;
    if (termAdapter) {
      termAdapter.setAppearance(appearance);
      scheduleFit(0);
    }
  }

  function setAppearance(patch) {
    appearance = Object.assign({}, appearance, patch);
    saveAppearance();
    applyAppearance();
  }

  function openSettings() {
    settingsEl.classList.remove('hidden');
    settingsBackdrop.classList.remove('hidden');
  }

  function closeSettings() {
    settingsEl.classList.add('hidden');
    settingsBackdrop.classList.add('hidden');
  }

  for (const b of settingsEl.querySelectorAll('[data-theme-choice]')) {
    b.addEventListener('click', () => setAppearance({ theme: b.dataset.themeChoice }));
  }
  for (const b of settingsEl.querySelectorAll('[data-font-choice]')) {
    b.addEventListener('click', () => setAppearance({ fontFamily: b.dataset.fontChoice }));
  }
  document.getElementById('font-dec').addEventListener('click', () => {
    setAppearance({ fontSize: Math.max(fontSizeMin, appearance.fontSize - 1) });
  });
  document.getElementById('font-inc').addEventListener('click', () => {
    setAppearance({ fontSize: Math.min(fontSizeMax, appearance.fontSize + 1) });
  });
  cursorBlinkEl.addEventListener('change', () => {
    setAppearance({ cursorBlink: cursorBlinkEl.checked });
  });
  settingsBackdrop.addEventListener('click', closeSettings);

  // ---------- viewport ----------

  if ('visualViewport' in window) {
    window.visualViewport.addEventListener('resize', () => {
      scheduleFit(100);
      if (terminalOpen && termAdapter) termAdapter.scrollToBottom();
    });
  }

  window.addEventListener('resize', () => {
    scheduleFit(150);
    if (window.innerWidth > 720) closeDrawer();
  });

  if ('matchMedia' in window) {
    const narrow = window.matchMedia('(max-width: 720px)');
    const onChange = () => { if (!narrow.matches) closeDrawer(); };
    if (narrow.addEventListener) narrow.addEventListener('change', onChange);
  }

  // ---------- boot ----------

  applyAppearance();
  showOverview();
  boot();
})();
