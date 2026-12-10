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
  const workspaceEl = document.querySelector('.workspace');
  const scrim = el('scrim');
  const btnCloseSidebar = el('btn-close-sidebar');
  const btnEmptyNew = el('btn-empty-new');
  const btnEmptyTerminal = el('btn-empty-terminal');
  const emptyStateEl = el('empty-state');
  const taskboardEl = el('taskboard');
  const btnViewSessions = el('btn-view-sessions');
  const btnViewTasks = el('btn-view-tasks');
  const newCwdList = el('new-cwd-list');
  const newModal = el('new-modal');
  const newModalBackdrop = el('new-modal-backdrop');
  const nmName = el('nm-name');
  const nmPath = el('nm-path');
  const nmRoots = el('nm-roots');
  const nmUp = el('nm-up');
  const nmDir = el('nm-dir');
  const nmTruncated = el('nm-truncated');
  const nmFolders = el('nm-folders');
  const nmMode = el('nm-mode');
  const nmModel = el('nm-model');
  const nmModelCustom = el('nm-model-custom');
  const nmError = el('nm-error');
  const nmSelected = el('nm-selected');
  const nmCreate = el('nm-create');
  const sessionError = el('session-error');
  const sessionGroups = el('session-groups');
  const rpTerminalTabs = el('rp-terminal-tabs');
  const rpTerminalHost = el('rp-terminal-host');
  const rpTerminalEmpty = el('rp-terminal-empty');
  const rpTermCount = el('rp-term-count');
  const rpNewTerminal = el('rp-new-terminal');
  const connEl = el('conn');

  const btnMenu = el('btn-menu');
  const btnNewTerminal = el('btn-new-terminal');
  const btnCloseTerminal = el('btn-close-terminal');
  const titleEl = el('title');
  const subtitleEl = el('subtitle');
  const badgeEl = el('badge');
  const btnSessionMenu = el('btn-session-menu');
  const sessionMenu = el('session-menu');
  const sessionRename = el('session-rename');
  const sessionRestart = el('session-restart');
  const sessionFresh = el('session-fresh');
  const sessionClose = el('session-close');
  const settingsVersionEl = el('settings-version');
  const settingsUpdateBtn = el('settings-update');
  const settingsUpdateStatus = el('settings-update-status');
  const settingsUpdateOutput = el('settings-update-output');

  const chipMode = el('chip-mode');
  const chipModeLabel = el('chip-mode-label');
  const chipModel = el('chip-model');
  const chipModelLabel = el('chip-model-label');
  const ctxMeter = el('ctx-meter');
  const composerBranch = el('composer-branch');
  const composerAdd = el('composer-add');
  const composerDel = el('composer-del');
  const commandPop = el('command-pop');
  const commandList = el('command-list');

  const settingsEl = el('settings');
  const settingsBackdrop = el('settings-backdrop');
  const fontSizeEl = el('font-size');
  const cursorBlinkEl = el('cursor-blink');

  // Right panel restored from 1ab2beb (removed in #49): changes/files/graph.
  const rpSplitter = el('rp-splitter');
  const rightPanel = el('right-panel');
  const btnPanelClose = el('btn-panel-close');
  const rpChangesCount = el('rp-changes-count');
  const rpChangesStat = el('rp-changes-stat');
  const rpRefresh = el('rp-refresh');
  const changesFilter = el('changes-filter');
  const changesFilesEl = el('changes-files');
  const diffHeadEl = el('diff-head');
  const diffCodeEl = el('diff-code');
  const rpFilesRefresh = el('rp-files-refresh');
  const filesFilter = el('files-filter');
  const fileTreeEl = el('file-tree');
  const editorTabEl = el('editor-tab');
  const editorCrumbEl = el('editor-crumb');
  const editorCodeEl = el('editor-code');
  const rpGraphRefresh = el('rp-graph-refresh');
  const graphStatEl = el('graph-stat');
  const graphBodyEl = el('graph-body');
  const termMenu = el('term-menu');
  const termMenuCopy = el('term-menu-copy');

  const stageEl = el('stage');
  const sessionTabs = el('session-tabs');
  const btnTabNew = el('btn-tab-new');
  const btnTheme = el('btn-theme');
  const sessionSearch = el('session-search');
  const btnSideSettings = el('btn-side-settings');
  const btnPanel = el('btn-panel');
  const btnToggleGroups = el('btn-toggle-groups');
  const toggleGroupsIcon = el('toggle-groups-icon');
  const closedSection = el('closed-section');
  const closedToggle = el('closed-toggle');
  const closedCount = el('closed-count');
  const closedList = el('closed-list');
  const closedChevron = el('closed-chevron');
  const chatAvatar = el('chat-avatar');

  const sessionView = el('session-view');
  const permissionShelf = el('permission-shelf');
  const permissionCardsEl = el('permission-cards');
  const permissionNoteEl = el('permission-note');

  const promptForm = el('prompt-form');
  const promptInput = el('prompt-input');
  const promptSend = el('prompt-send');
  const promptError = el('prompt-error');
  const btnAttach = el('btn-attach');
  const imageInput = el('image-input');
  const attachmentsEl = el('attachments');

  const terminalPane = el('terminal-pane');
  const termEl = el('terminal');
  const terminalLabel = el('terminal-label');
  const termSearch = el('term-search');
  const termSearchPrev = el('term-search-prev');
  const termSearchNext = el('term-search-next');
  const keybar = el('keybar');
  const ctrlLatch = el('key-ctrl');
  const btnCopyTerm = el('btn-copy-term');
  const copyStatus = el('copy-status');
  const btnTuiInput = el('btn-tui-input');
  const imageStrip = el('image-strip');
  const imageStripToggle = el('image-strip-toggle');
  const imageStripCount = el('image-strip-count');
  const imageThumbs = el('image-thumbs');
  const imageViewer = el('image-viewer');
  const imageViewerImg = el('image-viewer-img');
  const imageViewerCaption = el('image-viewer-caption');
  const imageViewerClose = el('image-viewer-close');
  const imageViewerPrev = el('image-viewer-prev');
  const imageViewerNext = el('image-viewer-next');

  // ---------- state ----------

  let sessions = [];
  // terminals are plain shell panes; they have their own list and never appear
  // in sessions or the permission shelf.
  let terminals = [];
  // closed is the server's "最近关闭" list: metadata kept after an explicit
  // close so the conversation can be resumed (or started fresh) for 7 days.
  let closed = [];
  let roots = [];
  let currentId = null;
  let currentSession = null;
  let currentTerminal = null;
  // currentKind is 'managed' or 'terminal'; currentKey is 'm:<id>' or 't:<id>'.
  let currentKind = null;
  let currentKey = null;
  // sessionQuery filters the sidebar rows; the workspace tabs always show all
  // managed Sessions.
  let sessionQuery = '';
  let panelVisible = true;
  // currentView is 'sessions' or 'tasks'. The task board is the default when
  // no Session is selected; selecting a Session switches back to sessions.
  let currentView = 'tasks';

  // Composer cover hides the TUI's own input box behind the composer dock.
  // It is a per-browser preference; the header toggle reveals the TUI input
  // temporarily for dialogs that only exist there (AskUserQuestion).
  const COMPOSER_COVER_KEY = 'cms.composerCover.v1';
  // The Composer is hidden while its input UX is reworked (#70). The code is
  // kept for a later ticket, but the TUI's own input box is the only prompt
  // surface for now, so it must not be clipped.
  const COMPOSER_ENABLED = false;
  // The image strip remembers whether the user folded it away.
  const IMAGE_STRIP_COLLAPSED_KEY = 'cms.imageStripCollapsed.v1';
  let imageStripCollapsed = loadStoredBool(IMAGE_STRIP_COLLAPSED_KEY);
  // Rows of the TUI grid kept below the pane: the input box and its status
  // line, so the composer can replace them without covering the transcript.
  const TUI_CLIP_ROWS = 5;
  let composerCover = loadComposerCover();
  // Sent prompts, keyed by currentKey, for ↑/↓ recall in the composer.
  const promptHistory = new Map();
  let historyIndex = -1;
  let historyDraft = '';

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
  let panelFitTimer = null;
  let pollTimer = null;
  let claudePath = '';

  let termAdapter = null;
  let pendingBytes = [];
  let pendingBytesSize = 0;

  // The right panel owns standalone shell Terminals. Sessions keep the main
  // xterm; a selected Session's terminal never appears in this panel.
  let rpTermId = null;
  let rpTermAttachedId = null;
  let rpTermAdapter = null;
  let rpTermSocket = null;
  let rpTermReconnectTimer = null;
  let rpTermReconnectAttempt = 0;
  let rpTermAttachEnded = false;
  let rpTermLastCols = 0;
  let rpTermLastRows = 0;

  // The events stream is global: it also updates status badges for Sessions
  // that are not currently open.
  let eventsSocket = null;
  let eventsReconnectTimer = null;
  let eventsReconnectAttempt = 0;

  // Workspace panel state (restored from 1ab2beb). workspaceSeq invalidates
  // in-flight Git/files/graph responses when the selection changes.
  let workspaceSeq = 0;
  let gitStatus = null;
  let gitStatusSeq = 0;
  let filesList = [];
  let filesTruncated = false;
  let filesAvailable = true;
  let filesReason = '';
  let filesLoadedFor = null;
  let gitLog = null;
  let gitLogLimit = 200;
  let gitLogLoading = false;
  let gitSelectedPath = '';
  let gitSelectedDiff = null;
  let diffLoading = false;
  let changesQuery = '';
  let filesQuery = '';
  let openDirs = new Set();
  let openDirsFor = null;
  let editorPath = '';
  let editorFile = null;
  let editorLoading = false;

  // Layout sizes are browser-local, like the appearance settings.
  const layoutKey = 'cms.layout.v1';
  let layout = loadLayout();

  // Slash-command completion state.
  let commandsList = [];
  let commandMatches = [];
  let commandIndex = 0;
  // composerMeta mirrors the newest values the transcript reported.
  let composerMeta = { model: '', permissionMode: '', contextTokens: 0, contextWindow: 0 };
  // tuiPickerOpen marks a native TUI selector opened from the Composer (the
  // model chip). The terminal owns the keyboard while it is open so arrows and
  // Enter drive the picker; Enter/Escape hand focus back to the Composer.
  let tuiPickerOpen = false;

  // Sidebar UI state is browser-local: whether the whole panel is collapsed,
  // which project groups are collapsed, and which show every session instead
  // of the newest three.
  const sidebarHiddenKey = 'cms.sidebar.v1';
  const collapsedGroupsKey = 'cms.collapsedGroups.v1';
  const expandedGroupsKey = 'cms.expandedGroups.v1';
  let sidebarHidden = loadStoredBool(sidebarHiddenKey);
  let collapsedGroups = loadStoredSet(collapsedGroupsKey);
  let expandedGroups = loadStoredSet(expandedGroupsKey);
  let closedOpen = false;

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

  // Image attachments are uploaded as soon as they are chosen; the prompt only
  // carries their absolute paths. The preview URL is local to this page.
  const allowedImageTypes = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp']);
  const maxImageBytes = 10 << 20;
  let attachments = [];
  let attachmentSeq = 0;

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
    const t = typeof iso === 'number' ? iso : Date.parse(iso);
    if (!t || t < 1000) return '';
    const seconds = Math.floor((Date.now() - t) / 1000);
    if (seconds < 60) return '刚刚';
    if (seconds < 3600) return Math.floor(seconds / 60) + ' 分钟前';
    if (seconds < 86400) return Math.floor(seconds / 3600) + ' 小时前';
    return Math.floor(seconds / 86400) + ' 天前';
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
    if (currentView === 'tasks') title = '任务看板 · ' + title;
    document.title = title;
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
      const [list, closedList, termList, rootInfo] = await Promise.all([
        api('/api/sessions'),
        api('/api/closed'),
        api('/api/terminals').catch(() => []),
        api('/api/roots').catch(() => ({ roots: [] }))
      ]);
      roots = (rootInfo && rootInfo.roots) || [];
      showApp();
      sessions = list || [];
      closed = closedList || [];
      terminals = termList || [];
      updateCwdOptions();
      // Render the sidebar from this first response. Without this call the
      // list stayed empty until the 5-second polling refresh, which made the
      // first visit look like a slow Session load.
      renderSidebar();
      renderClosed();
      renderTerminals();
      showBoardView();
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
    if (settingsVersionEl) settingsVersionEl.textContent = label;
    const unknown = !(info && info.version);
    if (settingsVersionEl) settingsVersionEl.classList.toggle('unknown', unknown);
    if (info && info.path !== undefined) claudePath = info.path || '';
    if (settingsVersionEl) settingsVersionEl.title = unknown ? ((info && info.error) || '') : claudePath;
  }

  function showUpdateResult(status, output) {
    if (settingsUpdateStatus) settingsUpdateStatus.textContent = status || '';
    if (settingsUpdateOutput) {
      settingsUpdateOutput.textContent = output || '';
      settingsUpdateOutput.classList.toggle('hidden', !output);
    }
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
    if (!settingsUpdateBtn) return;
    settingsUpdateBtn.disabled = true;
    settingsUpdateBtn.textContent = '更新中…';
    showUpdateResult('正在运行 claude update…', '');
    try {
      const result = await api('/api/claude/update', { method: 'POST' });
      const version = (result && result.version) || '';
      if (version) showClaudeVersion({ version: version });
      const running = sessions.filter((s) => s.state !== 'exited').length;
      let status = version ? '现在安装的是 v' + version + '。' : '';
      if (running) status += '运行中的 ' + running + ' 个会话要重启后才使用新版本。';
      const output = (result && result.output) || '（claude update 没有输出）';
      showUpdateResult('claude update 完成。' + status, output);
    } catch (err) {
      if (handleAuthError(err)) return;
      const body = err.body || {};
      let status = '更新失败：' + err.message;
      const running = sessions.filter((s) => s.state !== 'exited').length;
      if (running) status += '\n运行中的会话仍在用旧版本，未受影响。';
      showUpdateResult(status, body.output || '（没有输出）');
    } finally {
      settingsUpdateBtn.disabled = false;
      settingsUpdateBtn.textContent = '更新 claude';
    }
  }

  // ---------- sessions ----------

  function updateCwdOptions() {
    const seen = new Set();
    newCwdList.textContent = '';
    for (const dir of roots.concat(sessions.map((s) => s.cwd))) {
      if (!dir || seen.has(dir)) continue;
      seen.add(dir);
      const option = document.createElement('option');
      option.value = dir;
      newCwdList.appendChild(option);
    }
    if (!nmRoots) return;
    nmRoots.textContent = '';
    for (const dir of roots) {
      const chip = make('button', 'cwd-chip', dir);
      chip.type = 'button';
      chip.title = dir;
      chip.addEventListener('click', () => {
        nmPath.value = dir.replace(/\/$/, '') + '/';
        loadFolders(dir);
        nmPath.focus();
      });
      nmRoots.appendChild(chip);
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
        // Newest activity first, so "show 3" really means the latest three,
        // and name order keeps the tree stable across the 5-second refresh.
        const at = Date.parse(a.updatedAt || '') || 0;
        const bt = Date.parse(b.updatedAt || '') || 0;
        if (at !== bt) return bt - at;
        return a.name.localeCompare(b.name);
      })]);
  }

  // SIDEBAR_INITIAL_ROWS is how many sessions a project lists before "more".
  // Search ignores it and the collapse state so a query can always find an old
  // session without expanding every group by hand.
  const SIDEBAR_INITIAL_ROWS = 3;

  function renderSidebar() {
    sessionGroups.textContent = '';
    const q = sessionQuery.trim().toLowerCase();
    const searching = !!q;
    const entries = allEntries().filter((e) =>
      !q || e.name.toLowerCase().includes(q) || (e.cwd || '').toLowerCase().includes(q));
    if (!entries.length) {
      const empty = make('p', 'sidebar-empty',
        sessions.length ? '没有匹配的会话。' : '还没有会话。点击标题栏 + 新建会话。');
      sessionGroups.appendChild(empty);
    } else {
      for (const [cwd, list] of groupSessions(entries)) {
        const collapsed = !searching && collapsedGroups.has(cwd);
        const expanded = expandedGroups.has(cwd) || searching;
        const shown = expanded ? list : list.slice(0, SIDEBAR_INITIAL_ROWS);
        const hiddenCount = list.length - shown.length;

        const group = make('div', 'cwd-group');
        const head = make('button', 'cwd-head');
        head.type = 'button';
        head.title = cwd;
        head.setAttribute('aria-expanded', collapsed ? 'false' : 'true');
        head.appendChild(make('span', 'cwd-chevron' + (collapsed ? ' collapsed' : ''), '›'));
        head.appendChild(makeAvatar(cwd));
        head.appendChild(make('span', 'cwd-name', basename(cwd)));
        head.appendChild(make('span', 'cwd-count', String(list.length)));
        head.addEventListener('click', () => {
          if (collapsedGroups.has(cwd)) collapsedGroups.delete(cwd);
          else collapsedGroups.add(cwd);
          saveStoredSet(collapsedGroupsKey, collapsedGroups);
          renderSidebar();
        });
        group.appendChild(head);

        if (!collapsed) {
          const ul = make('ul', 'session-rows');
          for (const e of shown) {
            ul.appendChild(renderSessionRow(e.session));
          }
          group.appendChild(ul);
          if (hiddenCount > 0) {
            const more = make('button', 'cwd-more', '还有 ' + hiddenCount + ' 个 · 显示更多');
            more.type = 'button';
            more.title = '展开这个项目的全部会话';
            more.addEventListener('click', () => {
              expandedGroups.add(cwd);
              saveStoredSet(expandedGroupsKey, expandedGroups);
              renderSidebar();
            });
            group.appendChild(more);
          } else if (!searching && expanded && list.length > SIDEBAR_INITIAL_ROWS) {
            const less = make('button', 'cwd-more', '收起');
            less.type = 'button';
            less.title = '只显示最近 ' + SIDEBAR_INITIAL_ROWS + ' 个会话';
            less.addEventListener('click', () => {
              expandedGroups.delete(cwd);
              saveStoredSet(expandedGroupsKey, expandedGroups);
              renderSidebar();
            });
            group.appendChild(less);
          }
        }
        sessionGroups.appendChild(group);
      }
    }
    renderTabs();
    renderTerminals();
    updateGroupToggle();
  }

  // updateGroupToggle keeps the single batch-collapse button in sync with the
  // stored group state: right arrow when every project is collapsed, down
  // arrow otherwise. Search temporarily forces groups open.
  function updateGroupToggle() {
    if (!btnToggleGroups) return;
    const cwds = allProjectCwds();
    const searching = !!sessionQuery.trim();
    const allCollapsed = cwds.length > 0 && !searching &&
      cwds.every((cwd) => collapsedGroups.has(cwd));
    if (toggleGroupsIcon) toggleGroupsIcon.classList.toggle('collapsed', allCollapsed);
    btnToggleGroups.disabled = cwds.length === 0;
    const label = allCollapsed ? '全部展开' : '全部收起';
    btnToggleGroups.title = label;
    btnToggleGroups.setAttribute('aria-label', label);
    btnToggleGroups.setAttribute('aria-expanded', allCollapsed ? 'false' : 'true');
  }

  // renderTabs draws the workspace tab strip. Every managed Session gets a tab.
  function renderTabs() {
    if (!sessionTabs) return;
    sessionTabs.textContent = '';
    for (const s of sessions) {
      const active = currentKind === 'managed' && s.id === currentId;
      const tab = make('div', 'session-tab' + (active ? ' active' : ''));
      tab.setAttribute('role', 'tab');
      tab.setAttribute('aria-selected', active ? 'true' : 'false');
      tab.tabIndex = 0;
      tab.title = s.name + ' — ' + s.cwd;
      tab.appendChild(makeAvatar(s.cwd));
      tab.appendChild(make('span', 'tab-name', s.name));
      const x = make('span', 'tab-close', '×');
      x.title = '关闭会话';
      x.addEventListener('click', (ev) => { ev.stopPropagation(); closeSession(s); });
      tab.appendChild(x);
      tab.addEventListener('click', () => selectSession(s));
      tab.addEventListener('keydown', (ev) => {
        if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); tab.click(); }
      });
      sessionTabs.appendChild(tab);
    }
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

  function miniButton(text, handler) {
    const b = make('button', 'mini', text);
    b.type = 'button';
    b.addEventListener('click', (ev) => {
      ev.stopPropagation();
      handler();
    });
    return b;
  }

  async function reopenClosed(c) {
    sessionError.textContent = '';
    try {
      const created = await api('/api/closed/' + encodeURIComponent(c.id) + '/reopen', { method: 'POST' });
      await refreshSessions();
      const picked = sessions.find((s) => s.id === created.id) || created;
      selectSession(picked);
    } catch (err) {
      if (!handleAuthError(err)) sessionError.textContent = '恢复失败：' + err.message;
    }
  }

  async function deleteClosed(c) {
    sessionError.textContent = '';
    if (!window.confirm('彻底删除「' + (c.name || c.cwd) + '」的记录？之后无法再从这里恢复。')) return;
    try {
      await api('/api/closed/' + encodeURIComponent(c.id), { method: 'DELETE' });
      await refreshSessions();
    } catch (err) {
      if (!handleAuthError(err)) sessionError.textContent = err.message;
    }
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
    const recover = s.adopted || !s.claudeSessionId
      ? '它会进入「最近关闭」，7 天内只能以「新对话」恢复。'
      : '它会进入「最近关闭」，7 天内可以用 --resume 恢复对话。';
    if (!window.confirm('关闭会话 “' + s.name + '”？\n\ntmux 会被终止。' + recover)) return;
    try {
      await api('/api/sessions/' + encodeURIComponent(s.id), { method: 'DELETE' });
      if (s.id === currentId) showEmptyState();
      await refreshSessions();
    } catch (err) {
      if (!handleAuthError(err)) sessionError.textContent = err.message;
    }
  }

  async function refreshSessions() {
    try {
      const [list, closedList, termList] = await Promise.all([
        api('/api/sessions'),
        api('/api/closed'),
        api('/api/terminals').catch(() => [])
      ]);
      sessions = list || [];
      closed = closedList || [];
      terminals = termList || [];
      updateCwdOptions();
      renderSidebar();
      renderTerminals();
      renderClosed();
      if (currentKind === 'managed' && currentId) {
        const cur = sessions.find((s) => s.id === currentId);
        if (!cur) {
          showEmptyState();
        } else {
          currentSession = cur;
          updateHeader(cur);
          // If a card is waiting but this page missed its event, restore it.
          if (cur.activity === 'needs_you' && !permissionCards.length) loadPermissions(cur.id);
        }
      } else if (currentKind === 'terminal' && currentTerminal) {
        const cur = terminals.find((t) => t.id === currentTerminal.id);
        if (!cur) {
          showEmptyState();
        } else {
          currentTerminal = cur;
          updateTerminalHeader(cur);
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
      if (currentId) {
        refreshSessionMeta(currentId);
        loadGitStatus(currentId);
      }
    }, 5000);
  }

  function stopPolling() {
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
  }

  function loadComposerCover() {
    try {
      const saved = localStorage.getItem(COMPOSER_COVER_KEY);
      return saved === null ? true : saved === '1';
    } catch (e) {
      return true;
    }
  }

  // updateClipHeight sizes the hidden strip from the terminal's measured row
  // height, so the offset follows the font-size setting.
  function updateClipHeight() {
    if (!sessionView.classList.contains('composer-overlay') || !termAdapter) {
      terminalPane.style.removeProperty('--term-clip');
      return;
    }
    const cell = termAdapter.cellHeight();
    if (!cell) return;
    terminalPane.style.setProperty('--term-clip', (cell * TUI_CLIP_ROWS).toFixed(1) + 'px');
  }

  // applyComposerCover hides the TUI's input area below the pane. The dock
  // carries the composer, Key Bar and permission cards; revealing restores the
  // normal fit so the TUI's own input box and dialogs are visible. While the
  // Composer is disabled the TUI input is always the visible input surface.
  function applyComposerCover() {
    const want = COMPOSER_ENABLED && currentKind === 'managed' && composerCover;
    const had = sessionView.classList.contains('composer-overlay');
    sessionView.classList.toggle('composer-overlay', want);
    btnTuiInput.classList.toggle('hidden', !COMPOSER_ENABLED || currentKind !== 'managed');
    btnTuiInput.textContent = composerCover ? '显示输入区' : '覆盖输入区';
    btnTuiInput.title = composerCover
      ? '显示 TUI 输入框（权限弹窗 / 选项界面）'
      : '用 Composer 覆盖 TUI 输入框';
    updateClipHeight();
    if (had !== want && terminalVisible()) {
      requestAnimationFrame(doFit);
    }
  }

  function updateHeader(s) {
    sessionView.classList.remove('terminal-mode');
    applyComposerCover();
    btnCloseTerminal.classList.add('hidden');
    terminalLabel.textContent = 'claude';
    titleEl.textContent = s.name;
    subtitleEl.textContent = s.cwd;
    subtitleEl.title = s.cwd;
    badgeEl.classList.remove('hidden');
    badgeEl.textContent = metaLabel(s);
    badgeEl.className = 'badge ' + s.state;

    btnSessionMenu.classList.remove('hidden');
    sessionRename.classList.remove('hidden');
    sessionClose.classList.remove('hidden');
    // adopted is omitted from the JSON when false, so force a boolean:
    // toggle(token, undefined) flips the class on every header refresh.
    sessionRestart.classList.toggle('hidden', s.state !== 'exited' || !!s.adopted);
    sessionFresh.classList.toggle('hidden', s.state !== 'exited');
    if (COMPOSER_ENABLED) promptForm.classList.remove('hidden');
    renderPermissions();
    updateDocumentTitle();
  }

  // ---------- views ----------

  function saveDraft() {
    if (currentId) drafts.set(currentId, promptInput.value);
  }

  function restoreDraft(id) {
    promptInput.value = drafts.get(id) || '';
    autoGrowPrompt();
  }

  // ---------- sessions / tasks view switch ----------

  function updateViewSwitch() {
    const tasks = currentView === 'tasks';
    if (btnViewSessions) {
      btnViewSessions.classList.toggle('active', !tasks);
      btnViewSessions.setAttribute('aria-selected', String(!tasks));
    }
    if (btnViewTasks) {
      btnViewTasks.classList.toggle('active', tasks);
      btnViewTasks.setAttribute('aria-selected', String(tasks));
    }
  }

  function enterSessionsView() {
    currentView = 'sessions';
    const bar = document.querySelector('.titlebar');
    if (bar) bar.classList.remove('taskboard-mode');
    taskboardEl.classList.add('hidden');
    if (window.Taskboard) window.Taskboard.hide();
    updateViewSwitch();
  }

  function showBoardView() {
    if (!taskboardEl) return;
    currentView = 'tasks';
    const bar = document.querySelector('.titlebar');
    if (bar) bar.classList.add('taskboard-mode');
    closeMenus();
    closeDrawer();
    taskboardEl.classList.remove('hidden');
    emptyStateEl.classList.add('hidden');
    stageEl.classList.add('hidden');
    detachPanelTerminal();
    if (document.activeElement && document.activeElement.closest && document.activeElement.closest('.stage')) {
      document.activeElement.blur();
    }
    updateViewSwitch();
    updateDocumentTitle();
    if (window.Taskboard) window.Taskboard.show();
  }

  function showSessionsView() {
    enterSessionsView();
    if (currentSession || currentTerminal) {
      emptyStateEl.classList.add('hidden');
      stageEl.classList.remove('hidden');
      requestAnimationFrame(() => {
        doFit();
        focusTerminal();
      });
    } else {
      showEmptyState();
    }
    updateDocumentTitle();
  }

  // handleBoardSession is the Task Board's crossing point back into app.js:
  // it refreshes the Session list, offers Restart for an exited Linked Session
  // and selects the Session, which switches the view back to sessions.
  async function handleBoardSession(result) {
    const info = result && result.session;
    if (!info || !info.id) return;
    await refreshSessions();
    let s = sessions.find((x) => x.id === info.id);
    if (result.action === 'exited') {
      if (!window.confirm('任务绑定的会话已退出，是否重启？')) {
        if (s) selectSession(s);
        return;
      }
      try {
        await api('/api/sessions/' + encodeURIComponent(info.id) + '/restart', { method: 'POST' });
        await refreshSessions();
        s = sessions.find((x) => x.id === info.id);
      } catch (err) {
        sessionError.textContent = '重启失败：' + err.message;
      }
    }
    if (s) selectSession(s);
  }

  // resetSessionState clears everything that belongs to the selected Session
  // except its draft. The terminal itself is reset by the WebSocket scrollback
  // frame, so switching Sessions cannot mix output.
  function resetSessionState() {
    resetWorkspaceState();
    commandsList = [];
    commandMatches = [];
    commandIndex = 0;
    composerMeta = { model: '', permissionMode: '', contextTokens: 0, contextWindow: 0 };
    tuiPickerOpen = false;
    permissionCards = [];
    resolvedPermissionIDs = new Set();
    clearPermissionNote();
    hideCommandPopup();
    clearAttachments();
    promptError.textContent = '';
    updateComposerMeta();
    updateComposerFoot();
    renderPermissions();
    resetImageState();
  }

  function showEmptyState() {
    saveDraft();
    currentId = null;
    currentSession = null;
    currentTerminal = null;
    currentKind = null;
    currentKey = null;
    resetSessionState();
    disconnect();
    closeMenus();
    emptyStateEl.classList.remove('hidden');
    stageEl.classList.add('hidden');
    detachPanelTerminal();
    sessionView.classList.add('hidden');
    sessionView.classList.remove('terminal-mode');
    sessionView.classList.remove('composer-overlay');
    btnTuiInput.classList.add('hidden');
    setChatAvatar('claude-multi-session');
    btnSessionMenu.classList.add('hidden');
    btnCloseTerminal.classList.add('hidden');
    terminalLabel.textContent = 'claude';
    badgeEl.classList.add('hidden');
    subtitleEl.textContent = '';
    titleEl.textContent = '会话';
    promptError.textContent = '';
    setKeybarEnabled(false);
    if (currentView === 'tasks') {
      emptyStateEl.classList.add('hidden');
      taskboardEl.classList.remove('hidden');
    } else if (terminals.length) {
      // Standalone shells outlive the last Session. Keep the right panel
      // reachable instead of hiding every terminal behind the empty state.
      emptyStateEl.classList.add('hidden');
      taskboardEl.classList.add('hidden');
      stageEl.classList.remove('hidden');
      sessionView.classList.add('hidden');
    } else {
      emptyStateEl.classList.remove('hidden');
      taskboardEl.classList.add('hidden');
    }
    renderSidebar();
    renderTerminals();
    renderClosed();
  }

  function selectSession(s) {
    if (!s) return;
    enterSessionsView();
    if (currentKind === 'managed' && currentId && currentId !== s.id) saveDraft();
    const changed = currentKind !== 'managed' || currentId !== s.id;
    currentKind = 'managed';
    currentKey = managedKey(s);
    currentId = s.id;
    currentSession = s;
    currentTerminal = null;
    if (changed) {
      resetSessionState();
      restoreDraft(s.id);
      historyIndex = -1;
      historyDraft = '';
    }
    emptyStateEl.classList.add('hidden');
    stageEl.classList.remove('hidden');
    sessionView.classList.remove('hidden');
    sessionView.classList.remove('terminal-mode');
    setChatAvatar(s.cwd);
    updateHeader(s);
    renderSidebar();
    renderTerminals();
    ensureTerm();
    setKeybarEnabled(true);
    connect('managed', s.id);
    loadPermissions(s.id);
    loadWorkspace();
    refreshSessionMeta(s.id);
    requestAnimationFrame(() => {
      focusTerminal();
      // With the TUI input covered, keys must land in the composer; otherwise
      // the user would type into something they cannot see.
      if (sessionView.classList.contains('composer-overlay')) promptInput.focus();
    });
    closeDrawer();
    closePanelDrawer();
  }

  // openTerminal shows a standalone shell in the right panel. It does not
  // replace the main Session view: the panel tab keeps the Session terminal
  // and the shell separate.
  function openTerminal(t) {
    if (!t) return;
    enterSessionsView();
    if (!currentSession) {
      // A Terminal can be opened without a Session, but the stage owns the
      // right panel, so reveal the stage even when the main view is empty.
      emptyStateEl.classList.add('hidden');
      stageEl.classList.remove('hidden');
      sessionView.classList.add('hidden');
    }
    rpTermId = t.id;
    showRightPanel();
    activateRightTab('terminal');
    renderTerminals();
    attachPanelTerminal(t);
    requestAnimationFrame(() => {
      fitPanelTerminal();
      if (rpTermAdapter) rpTermAdapter.focus();
    });
    closeDrawer();
  }

  function updateTerminalHeader(t) {
    titleEl.textContent = t.name;
    subtitleEl.textContent = t.cwd;
    subtitleEl.title = t.cwd;
    badgeEl.classList.remove('hidden');
    badgeEl.textContent = t.state === 'exited' ? '已退出' : '运行中';
    badgeEl.className = 'badge ' + (t.state === 'exited' ? 'exited' : 'running');
    btnSessionMenu.classList.add('hidden');
    closeMenus();
    btnCloseTerminal.classList.remove('hidden');
    sessionView.classList.add('terminal-mode');
    applyComposerCover();
    terminalLabel.textContent = 'shell';
    permissionCards = [];
    clearPermissionNote();
    renderPermissions();
  }

  // ---------- recently closed ----------

  function renderClosed() {
    if (!closedSection) return;
    closedSection.classList.toggle('hidden', !closed.length);
    closedCount.textContent = String(closed.length);
    closedList.textContent = '';
    closedList.classList.toggle('hidden', !closedOpen || !closed.length);
    closedToggle.setAttribute('aria-expanded', closedOpen ? 'true' : 'false');
    closedChevron.classList.toggle('collapsed', !closedOpen);
    if (!closedOpen) return;
    for (const c of closed) closedList.appendChild(renderClosedRow(c));
  }

  function renderClosedRow(c) {
    const row = make('div', 'closed-item');
    const main = make('div', 'closed-main');
    main.appendChild(make('span', 'closed-name', c.name || basename(c.cwd) || '已关闭会话'));
    main.appendChild(make('span', 'closed-meta',
      (c.cwd || '未知目录') + ' · ' + (relativeTime(c.closedAt) || '刚刚')));
    const actions = make('div', 'closed-actions');
    actions.appendChild(miniButton(c.claudeSessionId && !c.adopted ? '恢复' : '新对话',
      () => reopenClosed(c)));
    const del = miniButton('删除', () => deleteClosed(c));
    del.classList.add('danger');
    actions.appendChild(del);
    row.appendChild(main);
    row.appendChild(actions);
    return row;
  }

  // ---------- shell terminals (right panel) ----------

  // nextTerminalName keeps standalone shells clearly apart from Sessions.
  // The server would fall back to the directory name, which looks like a
  // Session in the panel; "Terminal N" is the tab label the reference UI uses.
  function nextTerminalName() {
    const used = new Set(terminals.map((t) => t.name));
    for (let i = 1; ; i++) {
      const name = 'Terminal ' + i;
      if (!used.has(name)) return name;
    }
  }

  function renderTerminals() {
    if (!rpTerminalTabs) return;
    if (rpTermCount) rpTermCount.textContent = String(terminals.length);
    rpTerminalTabs.textContent = '';
    if (!terminals.length) {
      rpTermId = null;
      detachPanelTerminal();
      if (rpTerminalEmpty) rpTerminalEmpty.classList.remove('hidden');
      if (rpTerminalHost) rpTerminalHost.classList.add('hidden');
      return;
    }
    if (rpTerminalEmpty) rpTerminalEmpty.classList.add('hidden');
    if (rpTerminalHost) rpTerminalHost.classList.remove('hidden');
    if (!terminals.some((t) => t.id === rpTermId)) rpTermId = terminals[0].id;

    for (const t of terminals) {
      const active = t.id === rpTermId;
      const tab = make('div', 'rp-term-tab' + (active ? ' active' : ''));
      tab.setAttribute('role', 'tab');
      tab.setAttribute('aria-selected', active ? 'true' : 'false');
      tab.title = (t.cwd || '未知目录') + (t.state === 'exited' ? '（已退出）' : '');
      const main = make('button', 'rp-term-main');
      main.type = 'button';
      main.appendChild(make('span', 'dot ' + (t.state === 'exited' ? 'exited' : 'running')));
      main.appendChild(make('span', 'rp-term-name', t.name));
      main.addEventListener('click', () => openTerminal(t));
      tab.appendChild(main);
      const close = miniButton('✕', () => closeTerminalEntity(t));
      close.classList.add('rp-term-close', 'danger');
      tab.appendChild(close);
      rpTerminalTabs.appendChild(tab);
      if (active) {
        requestAnimationFrame(() => {
          if (!tab.isConnected) return;
          tab.scrollIntoView({ block: 'nearest', inline: 'nearest' });
        });
      }
    }
    syncPanelTerminal();
  }

  function activePanelTerminal() {
    return terminals.find((t) => t.id === rpTermId) || null;
  }

  function panelTerminalVisible() {
    if (!stageEl || !rightPanel || !rpTerminalHost) return false;
    if (stageEl.classList.contains('hidden')) return false;
    const view = document.getElementById('rp-terminal');
    if (!view || view.classList.contains('hidden')) return false;
    if (window.innerWidth <= 1023) return rightPanel.classList.contains('open');
    return !stageEl.classList.contains('panel-hidden');
  }

  function ensurePanelTerm() {
    if (rpTermAdapter) return rpTermAdapter;
    if (!rpTerminalHost) return null;
    rpTermAdapter = window.TerminalPane.create(rpTerminalHost, {
      appearance: appearance,
      // A shell treats Ctrl+Enter like Enter; only the Claude TUI maps it to
      // a newline (see createTerminalAdapter).
      ctrlEnterNewline: false,
      onData: (data) => sendPanelInput(data),
      onResize: () => schedulePanelFit(120),
      onCopy: (text) => copyTextToClipboard(text)
    });
    return rpTermAdapter;
  }

  function sendPanelInput(data) {
    if (rpTermSocket && rpTermSocket.readyState === WebSocket.OPEN) {
      rpTermSocket.send(JSON.stringify({ type: 'input', data: encodeText(data) }));
    }
  }

  function syncPanelTerminal() {
    const t = activePanelTerminal();
    if (!t) {
      detachPanelTerminal();
      return;
    }
    if (!panelTerminalVisible()) return;
    attachPanelTerminal(t);
  }

  function attachPanelTerminal(t) {
    if (!t) return;
    const switching = rpTermAttachedId !== t.id;
    if (switching) {
      detachPanelTerminal();
      rpTermAttachedId = t.id;
      const adapter = ensurePanelTerm();
      if (adapter) adapter.reset();
    }
    if (rpTermAttachEnded) {
      fitPanelTerminal();
      return;
    }
    if (rpTermSocket &&
        (rpTermSocket.readyState === WebSocket.CONNECTING || rpTermSocket.readyState === WebSocket.OPEN)) {
      fitPanelTerminal();
      return;
    }
    connectPanelTerminal(t.id);
  }

  function detachPanelTerminal() {
    if (rpTermReconnectTimer) {
      clearTimeout(rpTermReconnectTimer);
      rpTermReconnectTimer = null;
    }
    rpTermReconnectAttempt = 0;
    rpTermAttachEnded = false;
    rpTermLastCols = 0;
    rpTermLastRows = 0;
    if (rpTermSocket) {
      const ws = rpTermSocket;
      rpTermSocket = null;
      try { ws.close(); } catch (e) { /* ignore */ }
    }
    rpTermAttachedId = null;
  }

  function connectPanelTerminal(id) {
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    const ws = new WebSocket(proto + '://' + location.host +
      '/api/terminals/' + encodeURIComponent(id) + '/ws');
    rpTermSocket = ws;
    rpTermAttachEnded = false;
    rpTermLastCols = 0;
    rpTermLastRows = 0;

    ws.onopen = () => {
      if (rpTermSocket !== ws) return;
      rpTermReconnectAttempt = 0;
      fitPanelTerminal();
    };
    ws.onmessage = (ev) => {
      if (rpTermSocket !== ws) return;
      let msg;
      try { msg = JSON.parse(ev.data); } catch (e) { return; }
      handlePanelFrame(msg);
    };
    ws.onclose = () => {
      if (rpTermSocket !== ws) return;
      rpTermSocket = null;
      if (!rpTermAttachEnded && rpTermId === id) schedulePanelReconnect(id);
    };
  }

  function schedulePanelReconnect(id) {
    if (rpTermReconnectTimer || rpTermId !== id) return;
    const delay = Math.min(30000, 1000 * Math.pow(2, rpTermReconnectAttempt));
    rpTermReconnectAttempt++;
    rpTermReconnectTimer = setTimeout(() => {
      rpTermReconnectTimer = null;
      if (rpTermId === id && panelTerminalVisible()) connectPanelTerminal(id);
    }, delay);
  }

  function handlePanelFrame(msg) {
    switch (msg.type) {
      case 'scrollback': {
        const bytes = b64decode(msg.data);
        const adapter = ensurePanelTerm();
        if (adapter) {
          adapter.reset();
          adapter.feed(bytes);
          adapter.scrollToBottom();
        }
        break;
      }
      case 'output': {
        const adapter = ensurePanelTerm();
        if (adapter) adapter.feed(b64decode(msg.data));
        break;
      }
      case 'exit': {
        rpTermAttachEnded = true;
        const adapter = ensurePanelTerm();
        if (adapter) adapter.feed(new TextEncoder().encode('\r\n[终端已退出]\r\n'));
        refreshSessions();
        break;
      }
      default:
        break;
    }
  }

  function fitPanelTerminal() {
    if (!rpTermAdapter || !panelTerminalVisible()) return;
    const size = rpTermAdapter.fit();
    if (!size) return;
    if (size.cols === rpTermLastCols && size.rows === rpTermLastRows) return;
    rpTermLastCols = size.cols;
    rpTermLastRows = size.rows;
    if (rpTermSocket && rpTermSocket.readyState === WebSocket.OPEN) {
      rpTermSocket.send(JSON.stringify({ type: 'resize', cols: size.cols, rows: size.rows }));
    }
  }

  function schedulePanelFit(delay) {
    if (panelFitTimer) clearTimeout(panelFitTimer);
    panelFitTimer = setTimeout(fitPanelTerminal, delay || 0);
  }

  async function createTerminal() {
    sessionError.textContent = '';
    const cwd = (currentSession && currentSession.cwd)
      || (currentTerminal && currentTerminal.cwd)
      || roots[0]
      || '';
    if (!cwd) {
      sessionError.textContent = '先打开一个会话，或在配置里设置 roots';
      return;
    }
    try {
      const created = await api('/api/terminals', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: nextTerminalName(), cwd })
      });
      // Select the new tab before the list refresh renders, so the panel
      // attaches it instead of flashing the previous terminal.
      rpTermId = created.id;
      await refreshSessions();
      const picked = terminals.find((t) => t.id === created.id) || created;
      openTerminal(picked);
    } catch (err) {
      if (!handleAuthError(err)) sessionError.textContent = '新建终端失败：' + err.message;
    }
  }

  async function closeTerminalEntity(t) {
    if (!t) return;
    if (!window.confirm('关闭终端 “' + t.name + '”？\n\nshell 会被终止。')) return;
    sessionError.textContent = '';
    try {
      await api('/api/terminals/' + encodeURIComponent(t.id), { method: 'DELETE' });
      if (rpTermId === t.id) {
        detachPanelTerminal();
        rpTermId = null;
      }
      await refreshSessions();
    } catch (err) {
      if (!handleAuthError(err)) sessionError.textContent = '关闭终端失败：' + err.message;
    }
  }

  closedToggle.addEventListener('click', () => {
    closedOpen = !closedOpen;
    renderClosed();
  });
  btnEmptyNew.addEventListener('click', openNewModal);
  btnEmptyTerminal.addEventListener('click', createTerminal);
  btnNewTerminal.addEventListener('click', createTerminal);
  btnCloseTerminal.addEventListener('click', () => {
    if (currentTerminal) closeTerminalEntity(currentTerminal);
  });

  // ---------- workspace chrome ----------

  btnTheme.addEventListener('click', () => {
    setAppearance({ theme: appearance.theme === 'light' ? 'dark' : 'light' });
  });
  btnSideSettings.addEventListener('click', openSettings);

  // Expand/collapse every project group at once. "Expand" also clears the
  // per-group "show only three" state, so one click really shows every Session.
  function allProjectCwds() {
    return groupSessions(allEntries()).map(([cwd]) => cwd);
  }
  if (btnToggleGroups) {
    btnToggleGroups.addEventListener('click', () => {
      const cwds = allProjectCwds();
      const allCollapsed = cwds.length > 0 &&
        cwds.every((cwd) => collapsedGroups.has(cwd));
      if (allCollapsed) {
        for (const cwd of cwds) {
          collapsedGroups.delete(cwd);
          expandedGroups.add(cwd);
        }
      } else {
        for (const cwd of cwds) collapsedGroups.add(cwd);
        expandedGroups.clear();
      }
      saveStoredSet(collapsedGroupsKey, collapsedGroups);
      saveStoredSet(expandedGroupsKey, expandedGroups);
      renderSidebar();
    });
  }
  btnTabNew.addEventListener('click', openNewModal);
  if (btnViewSessions) btnViewSessions.addEventListener('click', showSessionsView);
  if (btnViewTasks) btnViewTasks.addEventListener('click', showBoardView);
  sessionSearch.addEventListener('input', () => {
    sessionQuery = sessionSearch.value;
    renderSidebar();
  });
  // ---------- drawer and menus ----------

  function openDrawer() {
    sidebar.classList.add('open');
    scrim.classList.add('show');
    applySidebarVisibility();
  }

  function closeDrawer() {
    sidebar.classList.remove('open');
    scrim.classList.remove('show');
    applySidebarVisibility();
  }

  btnMenu.addEventListener('click', toggleSidebar);
  btnCloseSidebar.addEventListener('click', closeDrawer);
  scrim.addEventListener('click', closeDrawer);

  function closeMenus() {
    sessionMenu.classList.add('hidden');
    btnSessionMenu.setAttribute('aria-expanded', 'false');
    hideCommandPopup();
  }

  btnSessionMenu.addEventListener('click', (ev) => {
    ev.stopPropagation();
    const willOpen = sessionMenu.classList.contains('hidden');
    closeMenus();
    if (willOpen) {
      sessionMenu.classList.remove('hidden');
      btnSessionMenu.setAttribute('aria-expanded', 'true');
    }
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
    if (chipMenu && !ev.target.closest('.chip-menu') &&
        !ev.target.closest('#chip-mode') && !ev.target.closest('#chip-model')) {
      closeChipMenu();
    }
    if (!commandPop.classList.contains('hidden') && !ev.target.closest('#prompt-form')) {
      hideCommandPopup();
    }
    if (!sessionMenu.classList.contains('hidden')) {
      if (ev.target.closest('.dropdown')) return;
      closeMenus();
    }
    if (settingsEl.classList.contains('hidden')) return;
    if (settingsEl.contains(ev.target)) return;
    // The sidebar button opens the sheet on the same click. Without this
    // guard the document handler would close it again immediately.
    if (ev.target.closest('#btn-side-settings')) return;
    closeSettings();
  });

  document.addEventListener('keydown', (ev) => {
    // Ctrl+B / Cmd+B mirrors claude-code-ui's sidebar toggle. It works on the
    // overview and in a session, but not while typing in the prompt or a form.
    if ((ev.ctrlKey || ev.metaKey) && !ev.altKey && !ev.shiftKey && ev.key.toLowerCase() === 'b') {
      const tag = (ev.target && ev.target.tagName) || '';
      if (tag !== 'INPUT' && tag !== 'TEXTAREA') {
        ev.preventDefault();
        toggleSidebar();
        return;
      }
    }
    // The image viewer owns Escape and the arrow keys while it is open, and
    // other keys must not reach the TUI behind it.
    if (!imageViewer.classList.contains('hidden')) {
      if (ev.key === 'Escape') {
        ev.preventDefault();
        closeImageViewer();
      } else if (ev.key === 'ArrowLeft') {
        ev.preventDefault();
        stepImageViewer(-1);
      } else if (ev.key === 'ArrowRight') {
        ev.preventDefault();
        stepImageViewer(1);
      }
      return;
    }
    if (ev.key !== 'Escape') return;
    // The terminal owns Escape: clearing the selection from under a focused
    // TUI would be a surprising way to lose the session view.
    if (document.activeElement && document.activeElement.closest('#terminal')) return;
    if (chipMenu) {
      closeChipMenu();
      return;
    }
    if (!newModal.classList.contains('hidden')) {
      closeNewModal();
      return;
    }
    if (!commandPop.classList.contains('hidden')) {
      hideCommandPopup();
      return;
    }
    if (!sessionMenu.classList.contains('hidden')) {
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
    // The task board owns Escape for its own dialogs; a session selected
    // before switching boards must not be deselected here.
    if (currentView === 'tasks') return;
    // Escape is the TUI's interrupt key. Forward it to the managed Session
    // instead of leaving the view: clearing the workspace from under a focused
    // Composer looked like closing the tab. A shell has nothing to interrupt,
    // so Escape there simply does nothing.
    if (currentKind === 'managed') {
      ev.preventDefault();
      tuiPickerOpen = false;
      sendInput('\x1b');
    } else if (currentKind === 'terminal') {
      ev.preventDefault();
    }
  });

  // ---------- new session ----------

  // nmCwd is the directory Create will use: the directory listed in the
  // browser, or the exact folder the typed path names. Clicking a row descends
  // into it and makes it the selection, matching claude-code-ui's picker.
  let nmCwd = '';
  let nmEntries = [];
  let nmParent = '';
  let nmSeq = 0;

  function openNewModal() {
    newModal.classList.remove('hidden');
    newModalBackdrop.classList.remove('hidden');
    nmError.textContent = '';
    nmTruncated.classList.add('hidden');
    nmModelCustom.classList.toggle('hidden', nmModel.value !== '__custom');
    const initial = nmCwd || roots[0] || (sessions[0] && sessions[0].cwd) || '';
    if (initial) {
      nmPath.value = initial.replace(/\/$/, '') + '/';
      loadFolders(initial);
    } else {
      nmPath.value = '';
      loadFolders('');
    }
    if (window.innerWidth <= 1023) closeDrawer();
    nmName.focus();
  }

  function closeNewModal() {
    newModal.classList.add('hidden');
    newModalBackdrop.classList.add('hidden');
    nmError.textContent = '';
  }

  // splitBrowse splits a typed POSIX path into the directory to list and the
  // last segment used to filter its folders.
  function splitBrowse(value) {
    const v = String(value || '');
    if (v === '' || v[0] !== '/') return { dir: '', prefix: v };
    const cut = v.lastIndexOf('/');
    if (cut === 0) return { dir: '/', prefix: v.slice(1) };
    return { dir: v.slice(0, cut), prefix: v.slice(cut + 1) };
  }

  async function loadFolders(dir) {
    const seq = ++nmSeq;
    const params = dir ? '?path=' + encodeURIComponent(dir) : '';
    try {
      const res = await api('/api/fs' + params);
      if (seq !== nmSeq) return;
      nmParent = res.parent || '';
      const path = res.path || dir || '';
      nmEntries = res.entries || [];
      nmCwd = path;
      nmDir.textContent = path || '常用目录';
      nmTruncated.classList.toggle('hidden', !res.truncated);
      nmFolders.textContent = '';
      nmError.textContent = '';
      updateSelectedDir();
      renderFolderList();
    } catch (err) {
      if (seq !== nmSeq) return;
      nmEntries = [];
      nmParent = '';
      nmCwd = '';
      nmDir.textContent = dir || '目录不可访问';
      nmFolders.textContent = '';
      nmFolders.appendChild(make('p', 'folder-empty', err.message));
      updateSelectedDir();
      if (!handleAuthError(err)) nmError.textContent = err.message;
    }
  }

  function renderFolderList() {
    const { prefix } = splitBrowse(nmPath.value);
    const q = prefix.toLowerCase();
    const dirs = nmEntries.filter((e) => e.isDir);
    const starts = dirs.filter((e) => e.name.toLowerCase().startsWith(q));
    const rest = dirs.filter((e) => !starts.includes(e) && e.name.toLowerCase().includes(q));
    const shown = q ? starts.concat(rest) : dirs;

    // A typed complete path (/tmp/proj-a, no trailing slash) names the folder
    // even before the user clicks it: select an exact match so Create uses it.
    if (prefix && !nmPath.value.endsWith('/')) {
      const exact = dirs.find((e) => e.name === prefix) ||
        dirs.find((e) => e.name.toLowerCase() === q);
      if (exact) nmCwd = exact.path;
    }
    updateSelectedDir();

    nmFolders.textContent = '';
    if (!shown.length) {
      nmFolders.appendChild(make('p', 'folder-empty',
        q ? '没有匹配的目录' : (dirs.length ? '已列出全部子目录' : '这个目录下没有子目录')));
      return;
    }
    for (const e of shown) {
      const row = make('button', 'folder-row');
      row.type = 'button';
      row.title = e.path;
      row.setAttribute('role', 'option');
      row.appendChild(make('span', 'folder-icon', '▸'));
      row.appendChild(make('span', 'folder-name', e.name));
      row.addEventListener('click', () => {
        nmPath.value = e.path.replace(/\/$/, '') + '/';
        nmPath.focus();
        loadFolders(e.path);
      });
      nmFolders.appendChild(row);
    }
  }

  function updateSelectedDir() {
    if (!nmSelected) return;
    nmSelected.textContent = nmCwd ? '将使用: ' + nmCwd : '选择一个目录';
    nmSelected.title = nmCwd || '';
    nmCreate.disabled = !nmCwd;
  }

  nmPath.addEventListener('input', () => {
    const { dir, prefix } = splitBrowse(nmPath.value);
    if (!dir) {
      // Typing before the first "/" is not a directory yet; keep the roots list
      // and filter it by the text.
      nmPath.dataset.pending = '1';
      renderFolderList();
      return;
    }
    delete nmPath.dataset.pending;
    loadFolders(dir);
  });
  nmPath.addEventListener('keydown', (ev) => {
    if (ev.key !== 'Enter') return;
    ev.preventDefault();
    const { dir } = splitBrowse(nmPath.value);
    if (dir) loadFolders(dir);
  });
  nmUp.addEventListener('click', () => {
    if (!nmParent) return;
    nmPath.value = nmParent.replace(/\/$/, '') + '/';
    loadFolders(nmParent);
    nmPath.focus();
  });
  nmModel.addEventListener('change', () => {
    nmModelCustom.classList.toggle('hidden', nmModel.value !== '__custom');
    if (nmModel.value === '__custom') nmModelCustom.focus();
  });
  nmCreate.addEventListener('click', async () => {
    nmError.textContent = '';
    if (!nmCwd) {
      nmError.textContent = '请先选择一个工作目录';
      return;
    }
    let model = nmModel.value;
    if (model === '__custom') model = nmModelCustom.value.trim();
    nmCreate.disabled = true;
    try {
      const created = await api('/api/sessions', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          name: nmName.value.trim(),
          cwd: nmCwd,
          permissionMode: nmMode.value || 'manual',
          model: model
        })
      });
      nmName.value = '';
      closeNewModal();
      await refreshSessions();
      const picked = sessions.find((x) => x.id === created.id) || created;
      selectSession(picked);
    } catch (err) {
      if (!handleAuthError(err)) nmError.textContent = err.message;
    } finally {
      nmCreate.disabled = !nmCwd;
    }
  });
  el('new-modal-close').addEventListener('click', closeNewModal);
  el('nm-cancel').addEventListener('click', closeNewModal);
  newModalBackdrop.addEventListener('click', closeNewModal);




  function preText(text) {
    const pre = make('pre', 'tool-result');
    pre.textContent = text;
    return pre;
  }

  function prettyJSON(value) {
    try {
      return JSON.stringify(value, null, 2);
    } catch (e) {
      return String(value);
    }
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
        '请点上方「显示输入区」，在终端接受信任并处理权限弹窗。'));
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
      if (decision === 'terminal') {
        // The native dialog lives in the TUI input area, which the overlay
        // keeps clipped; reveal it before focusing the grid.
        if (composerCover) {
          composerCover = false;
          saveStoredBool(COMPOSER_COVER_KEY, composerCover);
          applyComposerCover();
        }
        focusTerminal();
      }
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






  // ---------- composer metadata and actions ----------

  // ---------- workspace panels: Git, files, graph ----------

  function resetWorkspaceState() {
    workspaceSeq++;
    gitStatus = null;
    gitStatusSeq++;
    filesList = [];
    filesTruncated = false;
    filesAvailable = true;
    filesReason = '';
    filesLoadedFor = null;
    gitLog = null;
    gitLogLimit = 200;
    gitLogLoading = false;
    gitSelectedPath = '';
    gitSelectedDiff = null;
    diffLoading = false;
    changesQuery = '';
    filesQuery = '';
    if (changesFilter) changesFilter.value = '';
    if (filesFilter) filesFilter.value = '';
    openDirs = new Set();
    openDirsFor = null;
    editorPath = '';
    editorFile = null;
    editorLoading = false;
    commandsList = [];
    commandMatches = [];
    commandIndex = 0;
    composerMeta = { model: '', permissionMode: '', contextTokens: 0, contextWindow: 0 };
    hideCommandPopup();
    if (changesFilesEl) renderChanges();
    if (fileTreeEl) renderFiles();
    if (graphBodyEl) renderGraph();
    updateComposerMeta();
    updateComposerFoot();
  }

  function currentWorkspaceId() {
    return currentKind === 'managed' ? currentId : null;
  }

  function activeRightTab() {
    const on = document.querySelector('.rp-tab.active');
    return on ? on.dataset.rp : 'changes';
  }

  function loadWorkspace() {
    const id = currentWorkspaceId();
    if (!id) return;
    const seq = workspaceSeq;
    loadCommands(id, seq);
    loadGitStatus(id, seq);
    if (activeRightTab() === 'files') loadFiles(id, seq);
    else if (activeRightTab() === 'graph') loadGraph(id, seq, false);
  }

  async function loadCommands(id, seq) {
    try {
      const res = await api('/api/sessions/' + encodeURIComponent(id) + '/commands');
      if (currentWorkspaceId() !== id || workspaceSeq !== seq) return;
      commandsList = (res && res.commands) || [];
    } catch (err) {
      if (handleAuthError(err)) return;
      if (currentWorkspaceId() === id && workspaceSeq === seq) commandsList = [];
    }
  }

  async function loadGitStatus(idParam, seqParam) {
    const id = idParam || currentWorkspaceId();
    const seq = seqParam === undefined ? workspaceSeq : seqParam;
    if (!id) return;
    const req = ++gitStatusSeq;
    try {
      const st = await api('/api/sessions/' + encodeURIComponent(id) + '/git');
      if (currentWorkspaceId() !== id || workspaceSeq !== seq || req !== gitStatusSeq) return;
      gitStatus = st;
    } catch (err) {
      if (handleAuthError(err)) return;
      if (currentWorkspaceId() !== id || workspaceSeq !== seq || req !== gitStatusSeq) return;
      gitStatus = { available: false, reason: err.message, files: [] };
    }
    if (currentWorkspaceId() === id && workspaceSeq === seq && req === gitStatusSeq) {
      renderChanges();
      if (activeRightTab() === 'files') renderFiles();
      updateComposerFoot();
    }
  }

  function statusByPath() {
    const map = new Map();
    const files = gitStatus && gitStatus.available ? gitStatus.files : [];
    for (const f of files || []) map.set(f.path, f.status);
    return map;
  }

  function fileIconClass(path) {
    const ext = (path.split('.').pop() || '').toLowerCase();
    const known = {
      go: 'go', ts: 'ts', tsx: 'tsx', js: 'js', jsx: 'jsx', json: 'pkg',
      md: 'md', css: 'css', html: 'html', sh: 'sh', py: 'py', yml: 'yml',
      yaml: 'yml', toml: 'toml', mod: 'pkg', sum: 'pkg'
    };
    return 'file-icon ' + (known[ext] || 'txt');
  }

  function fileIconLabel(path) {
    const ext = (path.split('.').pop() || '').toLowerCase();
    const known = {
      go: 'GO', ts: 'TS', tsx: 'TSX', js: 'JS', jsx: 'JSX', json: '{}',
      md: 'MD', css: 'CSS', html: '<>', sh: 'SH', py: 'PY', yml: 'YML',
      yaml: 'YML', toml: 'TML', mod: 'MOD', sum: 'SUM'
    };
    return known[ext] || '·';
  }

  // ---------- changes ----------

  let diffSeq = 0;

  async function loadDiff(path) {
    const id = currentWorkspaceId();
    if (!id) return;
    const seq = ++diffSeq;
    gitSelectedPath = path;
    gitSelectedDiff = null;
    diffLoading = true;
    renderChanges();
    try {
      const d = await api('/api/sessions/' + encodeURIComponent(id) +
        '/git/diff?path=' + encodeURIComponent(path));
      if (seq !== diffSeq || currentWorkspaceId() !== id) return;
      gitSelectedDiff = d;
    } catch (err) {
      if (handleAuthError(err)) return;
      if (seq === diffSeq && currentWorkspaceId() === id) {
        gitSelectedDiff = { available: false, reason: err.message, patch: '' };
      }
    } finally {
      if (seq === diffSeq) {
        diffLoading = false;
        if (currentWorkspaceId() === id) renderChanges();
      }
    }
  }

  function renderChanges() {
    if (!changesFilesEl) return;
    if (!currentWorkspaceId()) {
      if (rpChangesCount) rpChangesCount.textContent = '0';
      if (rpChangesStat) rpChangesStat.textContent = '';
      changesFilesEl.textContent = '';
      changesFilesEl.appendChild(make('p', 'changes-empty', '选择一个托管会话查看 Git 变更。'));
      if (diffHeadEl) {
        diffHeadEl.textContent = '';
        diffHeadEl.appendChild(make('span', 'rp-hint', 'Shell 终端没有托管会话的 Git 数据'));
      }
      if (diffCodeEl) diffCodeEl.textContent = '';
      return;
    }
    const st = gitStatus;
    const files = st && st.available && Array.isArray(st.files) ? st.files : [];
    if (rpChangesCount) rpChangesCount.textContent = String(files.length);

    if (rpChangesStat) {
      if (!st) {
        rpChangesStat.textContent = '读取中…';
      } else if (!st.available) {
        rpChangesStat.textContent = '';
      } else if (!files.length) {
        rpChangesStat.textContent = '0 files';
      } else {
        rpChangesStat.textContent = files.length + ' files';
        rpChangesStat.appendChild(make('span', 'add', ' +' + (st.additions || 0)));
        rpChangesStat.appendChild(make('span', 'del', ' -' + (st.deletions || 0)));
      }
    }

    const q = changesQuery.trim().toLowerCase();
    const visible = q ? files.filter((f) => f.path.toLowerCase().indexOf(q) >= 0) : files;
    if (!visible.some((f) => f.path === gitSelectedPath)) {
      gitSelectedPath = visible.length ? visible[0].path : '';
      gitSelectedDiff = null;
      if (gitSelectedPath && !diffLoading) loadDiff(gitSelectedPath);
    }

    changesFilesEl.textContent = '';
    if (!st) {
      changesFilesEl.appendChild(make('p', 'changes-empty', '读取工作区变更…'));
    } else if (!st.available) {
      changesFilesEl.appendChild(make('p', 'changes-empty', st.reason || '无法读取 Git 状态'));
    } else if (!files.length) {
      changesFilesEl.appendChild(make('p', 'changes-empty', '工作区干净，没有未提交的变更。'));
    } else if (!visible.length) {
      changesFilesEl.appendChild(make('p', 'changes-empty', '没有匹配的文件。'));
    } else {
      for (const f of visible) {
        const row = make('div', 'file-row' + (f.path === gitSelectedPath ? ' selected' : ''));
        row.appendChild(make('span', 'file-status ' + f.status, f.status));
        row.appendChild(make('span', fileIconClass(f.path), fileIconLabel(f.path)));
        row.appendChild(make('span', 'file-name', f.path));
        const stat = make('span', 'file-stat');
        if (f.additions) stat.appendChild(make('span', 'add', '+' + f.additions));
        if (f.deletions) stat.appendChild(make('span', 'del', ' -' + f.deletions));
        if (f.binary) stat.appendChild(make('span', 'rp-hint', ' bin'));
        row.appendChild(stat);
        row.title = f.path;
        row.addEventListener('click', () => loadDiff(f.path));
        changesFilesEl.appendChild(row);
      }
    }
    renderSelectedDiff();
  }

  function renderSelectedDiff() {
    if (!diffHeadEl || !diffCodeEl) return;
    diffHeadEl.textContent = '';
    const code = document.createElement('code');
    diffCodeEl.textContent = '';
    diffCodeEl.appendChild(code);

    if (!gitSelectedPath) {
      diffHeadEl.appendChild(make('span', 'rp-hint', '选择左侧文件查看 diff'));
      return;
    }
    const info = (gitStatus && gitStatus.available ? gitStatus.files : [])
      .find((f) => f.path === gitSelectedPath);
    diffHeadEl.appendChild(make('span', fileIconClass(gitSelectedPath), fileIconLabel(gitSelectedPath)));
    diffHeadEl.appendChild(make('span', 'file-name', gitSelectedPath));
    diffHeadEl.appendChild(make('span', 'rp-spacer'));
    if (info) {
      if (info.additions) diffHeadEl.appendChild(make('span', 'add', '+' + info.additions));
      if (info.deletions) diffHeadEl.appendChild(make('span', 'del', '-' + info.deletions));
    }

    if (diffLoading) {
      code.textContent = '读取 diff…';
      return;
    }
    const d = gitSelectedDiff;
    if (!d) return;
    if (!d.available) {
      code.textContent = d.reason || '无法读取 diff';
      return;
    }
    if (d.binary) {
      code.textContent = '二进制文件，无法显示 diff。';
      return;
    }
    const lines = (d.patch || '').split('\n');
    if (lines.length === 1 && lines[0] === '') {
      code.textContent = '没有可显示的 diff。';
      return;
    }
    const cap = 4000;
    lines.slice(0, cap).forEach((line) => {
      let cls = 'diff-line';
      if (line.indexOf('@@') === 0) cls += ' hunk';
      else if (line.indexOf('+') === 0 && line.indexOf('+++') !== 0) cls += ' add-line';
      else if (line.indexOf('-') === 0 && line.indexOf('---') !== 0) cls += ' del-line';
      else if (line.indexOf('diff --git') === 0 || line.indexOf('index ') === 0 ||
               line.indexOf('--- ') === 0 || line.indexOf('+++ ') === 0 ||
               line.indexOf('new file') === 0 || line.indexOf('deleted file') === 0)
        cls += ' meta';
      code.appendChild(make('div', cls, line === '' ? ' ' : line));
    });
    if (lines.length > cap || d.truncated) {
      code.appendChild(make('div', 'meta', '…（diff 内容已截断）'));
    }
  }

  // ---------- files ----------

  async function loadFiles(idParam, seqParam) {
    const id = idParam || currentWorkspaceId();
    const seq = seqParam === undefined ? workspaceSeq : seqParam;
    if (!id) return;
    try {
      const res = await api('/api/sessions/' + encodeURIComponent(id) + '/files');
      if (currentWorkspaceId() !== id || workspaceSeq !== seq) return;
      filesAvailable = !res || res.available !== false;
      filesReason = (res && res.reason) || '';
      filesList = (res && res.files) || [];
      filesTruncated = !!(res && res.truncated);
      filesLoadedFor = id;
      if (editorPath && filesList.indexOf(editorPath) < 0) {
        editorPath = '';
        editorFile = null;
      }
    } catch (err) {
      if (handleAuthError(err)) return;
      if (currentWorkspaceId() !== id || workspaceSeq !== seq) return;
      filesAvailable = false;
      filesReason = err.message;
      filesList = [];
      filesLoadedFor = id;
    }
    renderFiles();
  }

  function buildFileRoot() {
    const root = { dirs: new Map(), files: [] };
    for (const path of filesList) {
      const parts = path.split('/');
      let node = root;
      for (let i = 0; i < parts.length; i++) {
        if (i === parts.length - 1) {
          node.files.push({ name: parts[i], path });
        } else {
          if (!node.dirs.has(parts[i])) node.dirs.set(parts[i], { dirs: new Map(), files: [] });
          node = node.dirs.get(parts[i]);
        }
      }
    }
    return root;
  }

  function renderFiles() {
    if (!fileTreeEl) return;
    const status = statusByPath();
    fileTreeEl.textContent = '';
    if (editorTabEl) editorTabEl.textContent = editorPath || '未选择文件';

    if (!currentWorkspaceId()) {
      fileTreeEl.appendChild(make('p', 'changes-empty', '选择一个托管会话查看文件。'));
      if (editorCrumbEl) editorCrumbEl.textContent = '';
      if (editorCodeEl) {
        const code = document.createElement('code');
        code.textContent = 'Shell 终端没有托管会话的文件列表。';
        editorCodeEl.textContent = '';
        editorCodeEl.appendChild(code);
      }
      return;
    }

    if (filesLoadedFor !== currentId) {
      fileTreeEl.appendChild(make('p', 'changes-empty', '读取文件列表…'));
      renderEditor();
      return;
    }
    if (!filesAvailable) {
      fileTreeEl.appendChild(make('p', 'changes-empty', filesReason || '无法读取文件列表'));
      renderEditor();
      return;
    }

    const q = filesQuery.trim().toLowerCase();
    if (q) {
      const matches = filesList.filter((p) => p.toLowerCase().indexOf(q) >= 0).slice(0, 500);
      if (!matches.length) fileTreeEl.appendChild(make('p', 'changes-empty', '没有匹配的文件。'));
      for (const path of matches) {
        const row = make('div', 'tree-row file' + (path === editorPath ? ' active' : ''));
        row.appendChild(make('span', fileIconClass(path), fileIconLabel(path)));
        row.appendChild(make('span', 'file-name', path));
        const st = status.get(path);
        if (st) row.appendChild(make('span', 'tree-status ' + st, st));
        row.title = path;
        row.addEventListener('click', () => loadEditorFile(path));
        fileTreeEl.appendChild(row);
      }
      return;
    }

    const root = buildFileRoot();
    if (openDirsFor !== currentId) {
      openDirsFor = currentId;
      // Open the top level so the list is useful immediately; deeper folders
      // stay collapsed for large repositories.
      openDirs = new Set(root.dirs.keys());
    }
    renderTreeChildren(root, 0, '', status);
    if (filesTruncated) {
      fileTreeEl.appendChild(make('p', 'changes-empty', '文件过多，只显示前 ' + filesList.length + ' 个。'));
    }
    renderEditor();
  }

  function renderTreeChildren(node, depth, prefix, status) {
    const dirs = Array.from(node.dirs.keys()).sort();
    for (const name of dirs) {
      const path = prefix ? prefix + '/' + name : name;
      const open = openDirs.has(path);
      const row = make('div', 'tree-row dir' + (open ? ' open' : ''));
      row.style.paddingLeft = (8 + depth * 14) + 'px';
      row.appendChild(make('span', 'tree-caret', open ? '⌄' : '›'));
      row.appendChild(make('span', 'tree-icon dir'));
      row.appendChild(make('span', 'tree-name', name));
      row.addEventListener('click', () => {
        if (open) openDirs.delete(path);
        else openDirs.add(path);
        renderFiles();
      });
      fileTreeEl.appendChild(row);
      if (open) renderTreeChildren(node.dirs.get(name), depth + 1, path, status);
    }
    const files = node.files.slice().sort((a, b) => a.name.localeCompare(b.name));
    for (const f of files) {
      const row = make('div', 'tree-row file' + (f.path === editorPath ? ' active' : ''));
      row.style.paddingLeft = (20 + depth * 14) + 'px';
      row.appendChild(make('span', fileIconClass(f.path), fileIconLabel(f.path)));
      row.appendChild(make('span', 'tree-name', f.name));
      const st = status.get(f.path);
      if (st) row.appendChild(make('span', 'tree-status ' + st, st));
      row.title = f.path;
      row.addEventListener('click', () => loadEditorFile(f.path));
      fileTreeEl.appendChild(row);
    }
  }

  async function loadEditorFile(path) {
    const id = currentWorkspaceId();
    if (!id) return;
    editorPath = path;
    editorFile = null;
    editorLoading = true;
    renderFiles();
    try {
      const f = await api('/api/sessions/' + encodeURIComponent(id) +
        '/file?path=' + encodeURIComponent(path));
      if (currentWorkspaceId() !== id || editorPath !== path) return;
      editorFile = f;
    } catch (err) {
      if (handleAuthError(err)) return;
      if (currentWorkspaceId() === id && editorPath === path) {
        editorFile = { available: false, reason: err.message, content: '' };
      }
    } finally {
      if (currentWorkspaceId() === id && editorPath === path) {
        editorLoading = false;
        renderEditor();
      }
    }
  }

  function renderEditor() {
    if (!editorCodeEl) return;
    if (editorTabEl) editorTabEl.textContent = editorPath || '未选择文件';
    if (editorCrumbEl) {
      editorCrumbEl.textContent = editorPath || '';
      editorCrumbEl.title = editorPath || '';
    }
    const code = document.createElement('code');
    editorCodeEl.textContent = '';
    editorCodeEl.appendChild(code);

    if (!editorPath) {
      code.textContent = '从左侧选择文件查看内容（只读）。';
      return;
    }
    if (editorLoading) {
      code.textContent = '读取文件…';
      return;
    }
    const f = editorFile;
    if (!f) return;
    if (!f.available) {
      code.textContent = f.reason || '无法读取文件';
      return;
    }
    if (f.binary) {
      code.textContent = '二进制文件，无法显示内容。';
      return;
    }
    const lines = (f.content || '').split('\n');
    const cap = 5000;
    lines.slice(0, cap).forEach((line, i) => {
      const row = make('div', 'code-line');
      row.appendChild(make('span', 'ln', String(i + 1)));
      row.appendChild(document.createTextNode(line === '' ? ' ' : line));
      code.appendChild(row);
    });
    if (lines.length > cap || f.truncated) {
      code.appendChild(make('div', 'changes-empty', '…（文件内容已截断）'));
    }
  }

  // ---------- graph ----------

  async function loadGraph(idParam, seqParam, more) {
    const id = idParam || currentWorkspaceId();
    const seq = seqParam === undefined ? workspaceSeq : seqParam;
    if (!id || gitLogLoading) return;
    const limit = more ? Math.min(500, gitLogLimit + 200) : gitLogLimit;
    gitLogLoading = true;
    renderGraph();
    try {
      const res = await api('/api/sessions/' + encodeURIComponent(id) + '/git/log?limit=' + limit);
      if (currentWorkspaceId() !== id || workspaceSeq !== seq) return;
      gitLog = res || { available: false, reason: '没有返回提交图', commits: [] };
      if (res && res.available) gitLogLimit = limit;
    } catch (err) {
      if (handleAuthError(err)) return;
      if (currentWorkspaceId() === id && workspaceSeq === seq) {
        gitLog = { available: false, reason: err.message, commits: [] };
      }
    } finally {
      gitLogLoading = false;
      if (currentWorkspaceId() === id && workspaceSeq === seq) renderGraph();
    }
  }

  function layoutGraph(commits) {
    const LANE_COLORS = 8;
    let lanes = [];
    let next = 0;
    const rows = [];
    for (const c of commits) {
      const input = lanes;
      let col = input.findIndex((l) => l.hash === c.hash);
      let color;
      const tip = col < 0;
      if (tip) {
        col = input.length;
        color = next++ % LANE_COLORS;
      } else {
        color = input[col].color;
      }
      const output = [];
      const edges = [];
      const through = [];
      let first = -1;
      input.forEach((l, i) => {
        if (l.hash === c.hash) {
          through.push(-1);
          if (i === col && c.parents && c.parents[0]) {
            first = output.push({ hash: c.parents[0], color }) - 1;
          }
        } else {
          through.push(output.push(l) - 1);
        }
      });
      if (tip && c.parents && c.parents[0]) {
        first = output.push({ hash: c.parents[0], color }) - 1;
      }
      const parents = c.parents || [];
      parents.forEach((p, k) => {
        if (k === 0) {
          edges.push(first);
          return;
        }
        let at = output.findIndex((l) => l.hash === p);
        if (at < 0) at = output.push({ hash: p, color: next++ % LANE_COLORS }) - 1;
        edges.push(at);
      });
      rows.push({ col, color, input, output, edges, through });
      lanes = output;
    }
    return rows;
  }

  function graphCell(row, head, height) {
    const W = 14;
    const mid = height / 2;
    const x = (i) => W / 2 + i * W;
    const width = Math.max(row.input.length, row.output.length, row.col + 1, 1) * W;
    const ns = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(ns, 'svg');
    svg.setAttribute('class', 'graph-cell');
    svg.setAttribute('width', String(width));
    svg.setAttribute('height', String(height));
    svg.setAttribute('viewBox', '0 0 ' + width + ' ' + height);
    const byColor = new Map();
    const add = (color, d) => {
      if (!d) return;
      byColor.set(color, (byColor.get(color) || '') + d);
    };
    const curve = (i, j) =>
      'M ' + x(i) + ' 0 C ' + x(i) + ' ' + mid + ', ' + x(j) + ' ' + mid + ', ' + x(j) + ' ' + height;

    row.input.forEach((lane, i) => {
      const through = row.through[i];
      add(lane.color, through < 0
        ? 'M ' + x(i) + ' 0 L ' + x(row.col) + ' ' + mid
        : curve(i, through));
    });
    row.edges.forEach((j) => {
      if (j === undefined || j === null || j < 0) return;
      const lane = row.output[j];
      if (!lane) return;
      add(lane.color, 'M ' + x(row.col) + ' ' + mid + ' L ' + x(j) + ' ' + height);
    });
    byColor.forEach((d, color) => {
      const path = document.createElementNS(ns, 'path');
      path.setAttribute('d', d);
      path.setAttribute('fill', 'none');
      path.setAttribute('stroke', 'var(--graph-' + ((color % 8) + 1) + ')');
      path.setAttribute('stroke-width', '1.5');
      svg.appendChild(path);
    });
    const nodeColor = 'var(--graph-' + ((row.color % 8) + 1) + ')';
    const circle = document.createElementNS(ns, 'circle');
    circle.setAttribute('cx', String(x(row.col)));
    circle.setAttribute('cy', String(mid));
    circle.setAttribute('r', head ? '4.5' : '3.5');
    circle.setAttribute('fill', head ? 'var(--panel)' : nodeColor);
    circle.setAttribute('stroke', nodeColor);
    circle.setAttribute('stroke-width', '1.5');
    svg.appendChild(circle);
    if (head) {
      const dot = document.createElementNS(ns, 'circle');
      dot.setAttribute('cx', String(x(row.col)));
      dot.setAttribute('cy', String(mid));
      dot.setAttribute('r', '1.8');
      dot.setAttribute('fill', nodeColor);
      svg.appendChild(dot);
    }
    return svg;
  }

  function refChips(refs) {
    const frag = document.createDocumentFragment();
    const list = refs || [];
    const hasHead = list.indexOf('HEAD') >= 0;
    const names = list.filter((r) => r !== 'HEAD');
    const headAttached = hasHead && names.length > 0;
    if (hasHead && !headAttached) {
      frag.appendChild(make('span', 'graph-ref head', 'HEAD'));
    }
    names.forEach((ref, i) => {
      let label = ref;
      let cls = 'graph-ref';
      if (ref.indexOf('refs/heads/') === 0) {
        label = ref.slice('refs/heads/'.length);
        cls += ' local';
      } else if (ref.indexOf('refs/remotes/') === 0) {
        label = ref.slice('refs/remotes/'.length);
        cls += ' remote';
      } else if (ref.indexOf('refs/tags/') === 0) {
        label = ref.slice('refs/tags/'.length);
        cls += ' tag';
      } else if (ref.indexOf('refs/') === 0) {
        label = ref.slice('refs/'.length);
        cls += ' tag';
      }
      if (headAttached && i === 0) cls += ' head';
      const chip = make('span', cls, label);
      chip.title = ref;
      frag.appendChild(chip);
    });
    return frag;
  }

  function renderGraph() {
    if (!graphBodyEl) return;
    graphBodyEl.textContent = '';
    const log = gitLog;
    if (graphStatEl) {
      graphStatEl.textContent = log && log.available
        ? log.commits.length + (log.hasMore ? '+' : '') + ' commits'
        : '';
    }
    if (!log) {
      graphBodyEl.appendChild(make('p', 'graph-empty', '读取提交图…'));
      return;
    }
    if (!log.available) {
      graphBodyEl.appendChild(make('p', 'graph-empty', log.reason || '无法读取提交图'));
      return;
    }
    if (!log.commits.length) {
      graphBodyEl.appendChild(make('p', 'graph-empty', '这个仓库还没有提交。'));
      return;
    }
    const rows = layoutGraph(log.commits);
    log.commits.forEach((c, i) => {
      const row = make('div', 'graph-row');
      row.appendChild(graphCell(rows[i], (c.refs || []).indexOf('HEAD') >= 0, 28));
      row.appendChild(refChips(c.refs));
      row.appendChild(make('code', 'graph-hash', c.short));
      row.appendChild(make('span', 'graph-subject', c.subject));
      row.appendChild(make('span', 'graph-author', c.author));
      const time = make('span', 'graph-time', relativeTime(c.time * 1000));
      time.title = new Date(c.time * 1000).toLocaleString();
      row.appendChild(time);
      row.title = c.hash;
      graphBodyEl.appendChild(row);
    });
    if (log.hasMore) {
      const more = make('button', 'graph-more',
        gitLogLimit >= 500 ? '已到 500 条上限' : '加载更多');
      more.type = 'button';
      more.disabled = gitLogLimit >= 500;
      if (gitLogLimit < 500) {
        more.addEventListener('click', () => loadGraph(null, undefined, true));
      }
      graphBodyEl.appendChild(more);
    }
  }

  function modeLabel(mode) {
    const m = String(mode || '').toLowerCase();
    if (m === 'plan') return 'Plan';
    if (m === 'acceptedits') return 'Edits';
    if (m === 'auto') return 'Auto';
    if (m === 'dontask') return "Don't ask";
    if (m.indexOf('bypass') >= 0) return 'Bypass';
    return 'Ask';
  }

  function modelLabel(model) {
    if (!model) return '模型';
    let name = String(model).replace(/^.*\//, '');
    if (name.length > 22) name = name.slice(0, 21) + '…';
    return name;
  }

  function formatTokens(n) {
    if (n >= 1000000) return (n / 1000000).toFixed(1) + 'M';
    if (n >= 1000) return (n / 1000).toFixed(1) + 'k';
    return String(n || 0);
  }

  function updateComposerMeta(tl) {
    if (tl) {
      // A pending transcript is the normal state right after /clear or a
      // fresh conversation: it has no model, mode or window yet. Keep the
      // values that still describe the running TUI, but let the cleared token
      // count fall to zero.
      composerMeta = {
        model: tl.model || composerMeta.model,
        permissionMode: tl.permissionMode || composerMeta.permissionMode,
        contextTokens: tl.contextTokens || 0,
        contextWindow: tl.contextWindow || composerMeta.contextWindow
      };
    }
    if (chipModeLabel) {
      chipModeLabel.textContent = modeLabel(composerMeta.permissionMode);
      if (chipMode) {
        chipMode.title = '当前权限模式：' + modeLabel(composerMeta.permissionMode) +
          '。点击选择目标模式（通过 Shift+Tab 切换）';
      }
    }
    if (chipModelLabel) {
      chipModelLabel.textContent = modelLabel(composerMeta.model);
      if (chipModel) {
        chipModel.title = composerMeta.model
          ? '当前模型：' + composerMeta.model + '。点击选择模型'
          : '点击选择模型';
      }
    }
    renderCtxMeter();
  }

  // renderCtxMeter shows the last prompt size against the model's context
  // window. 0 window (an unknown third-party model) falls back to tokens only.
  function renderCtxMeter() {
    if (!ctxMeter) return;
    ctxMeter.textContent = '';
    const tokens = composerMeta.contextTokens || 0;
    const windowSize = composerMeta.contextWindow || 0;
    if (!tokens && !windowSize) {
      ctxMeter.textContent = '—';
      ctxMeter.title = '还没有上下文用量。点击在终端打开 /context';
      return;
    }
    if (!windowSize) {
      ctxMeter.appendChild(make('span', 'ctx-text', formatTokens(tokens)));
      ctxMeter.title = '最近一次请求的上下文 token：' + tokens.toLocaleString() +
        '（模型上限未知）。点击在终端打开 /context';
      return;
    }
    const pct = Math.max(0, Math.min(100, Math.round(tokens * 100 / windowSize)));
    const ring = make('span', 'ctx-ring ' + (pct >= 85 ? 'danger' : pct >= 60 ? 'warn' : 'ok'));
    ring.style.setProperty('--pct', pct + '%');
    ctxMeter.appendChild(ring);
    ctxMeter.appendChild(make('span', 'ctx-text', formatTokens(tokens) + ' · ' + pct + '%'));
    ctxMeter.title = '上下文：' + tokens.toLocaleString() + ' / ' + windowSize.toLocaleString() +
      '（' + pct + '%）。点击在终端打开 /context';
  }

  // ---------- composer selectors ----------

  const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
  let chipMenu = null;

  function closeChipMenu() {
    if (chipMenu) {
      chipMenu.remove();
      chipMenu = null;
    }
  }

  function openChipMenu(anchor, items) {
    closeChipMenu();
    const pop = make('div', 'menu-pop chip-menu');
    pop.setAttribute('role', 'menu');
    for (const item of items) {
      const row = make('button', 'menu-item' + (item.active ? ' active' : ''));
      row.type = 'button';
      row.setAttribute('role', 'menuitem');
      row.appendChild(make('span', 'menu-item-label', item.label));
      if (item.active) row.appendChild(make('span', 'menu-check', '✓'));
      row.addEventListener('click', () => {
        closeChipMenu();
        item.run();
      });
      pop.appendChild(row);
    }
    document.body.appendChild(pop);
    const rect = anchor.getBoundingClientRect();
    pop.style.position = 'fixed';
    pop.style.left = Math.max(6, Math.min(rect.left, window.innerWidth - 220)) + 'px';
    pop.style.bottom = Math.max(6, window.innerHeight - rect.top + 6) + 'px';
    pop.style.top = 'auto';
    pop.style.right = 'auto';
    chipMenu = pop;
  }

  // currentModeKey normalizes the transcript's mode names for menu checks.
  function currentModeKey() {
    const m = String(composerMeta.permissionMode || '').toLowerCase();
    if (m === 'plan') return 'plan';
    if (m === 'auto') return 'auto';
    if (m === 'acceptedits') return 'acceptEdits';
    if (m === 'dontask') return 'dontAsk';
    if (m === 'bypasspermissions') return 'bypassPermissions';
    return 'manual';
  }

  function openModeMenu() {
    const current = currentModeKey();
    openChipMenu(chipMode, [
      { label: 'Ask before edits（每步确认）', active: current === 'manual', run: () => setPermissionMode('manual') },
      { label: 'Edit automatically（自动接受编辑）', active: current === 'acceptEdits', run: () => setPermissionMode('acceptEdits') },
      { label: 'Plan mode（只规划，不改文件）', active: current === 'plan', run: () => setPermissionMode('plan') },
      { label: 'Auto mode（分类器）', active: current === 'auto', run: () => setPermissionMode('auto') }
    ]);
  }

  // The model chip opens Claude Code's own /model selector: its list follows
  // the current environment (custom endpoints and aliases included), so a
  // hardcoded web menu can never match it.
  async function openModelPicker() {
    if (!currentId) return;
    tuiPickerOpen = true;
    if (!(await sendRaw('/model\r'))) {
      tuiPickerOpen = false;
      return;
    }
    // The native selector reads arrow keys and Enter from the terminal.
    focusTerminal();
  }

  // refreshComposerFromServer reads the newest transcript values without
  // disturbing the paginated Timeline view.
  async function refreshComposerFromServer(id) {
    try {
      const tl = await api('/api/sessions/' + encodeURIComponent(id) + '/timeline?limit=1');
      if (currentId !== id) return null;
      updateComposerMeta(tl);
      return tl;
    } catch (err) {
      if (err.status === 401) handleAuthError(err);
      return null;
    }
  }

  // refreshSessionMeta refreshes the small pieces the page reads from the
  // transcript. The Composer is hidden for now, so only the image strip needs
  // it; keeping one entry point avoids a second full transcript scan per poll.
  function refreshSessionMeta(id) {
    if (COMPOSER_ENABLED) refreshComposerFromServer(id);
    refreshSessionImages(id);
  }

  // ---------- image strip ----------

  // viewedImages is the current Session's prompt images, oldest first.
  let viewedImages = [];
  let imageSignature = '';
  let imageSignatureFor = null;
  let imageSeq = 0;
  let viewerIndex = -1;

  function imageURL(sessionId, imageId) {
    return '/api/sessions/' + encodeURIComponent(sessionId) + '/images/' +
      encodeURIComponent(imageId);
  }

  async function refreshSessionImages(id) {
    if (!id) return;
    const seq = ++imageSeq;
    try {
      const res = await api('/api/sessions/' + encodeURIComponent(id) + '/images');
      if (currentId !== id || seq !== imageSeq) return;
      const images = (res && Array.isArray(res.images)) ? res.images : [];
      const signature = images.map((im) => im.id).join(',');
      if (signature === imageSignature && imageSignatureFor === id) return;
      imageSignature = signature;
      imageSignatureFor = id;
      renderImageStrip(images);
    } catch (err) {
      if (err.status === 401) handleAuthError(err);
    }
  }

  function renderImageStrip(images) {
    // The API returns newest first; the strip reads left to right in the order
    // the images entered the conversation, with the newest at the right edge.
    viewedImages = images.slice().reverse();
    const show = viewedImages.length > 0 && currentKind === 'managed';
    imageStrip.classList.toggle('hidden', !show);
    imageStripCount.textContent = String(viewedImages.length);
    if (!show) {
      imageThumbs.textContent = '';
      applyImageStripCollapse();
      return;
    }
    imageThumbs.textContent = '';
    for (let i = 0; i < viewedImages.length; i++) {
      const im = viewedImages[i];
      const btn = make('button', 'image-thumb');
      btn.type = 'button';
      btn.title = (im.message ? im.message + ' — ' : '') + '点击查看大图';
      btn.setAttribute('aria-label', '查看第 ' + (i + 1) + ' 张图片');
      const img = document.createElement('img');
      img.loading = 'lazy';
      img.decoding = 'async';
      img.alt = im.message || ('图片 ' + (i + 1));
      img.src = imageURL(currentId, im.id);
      btn.appendChild(img);
      btn.addEventListener('click', () => openImageViewer(i));
      imageThumbs.appendChild(btn);
    }
    applyImageStripCollapse();
    // Newest is at the right; keep it visible without stealing focus from the
    // terminal or the TUI's input box.
    requestAnimationFrame(() => { imageThumbs.scrollLeft = imageThumbs.scrollWidth; });
  }

  function applyImageStripCollapse() {
    imageStrip.classList.toggle('collapsed', imageStripCollapsed);
    imageStripToggle.setAttribute('aria-expanded', imageStripCollapsed ? 'false' : 'true');
  }

  function toggleImageStrip() {
    imageStripCollapsed = !imageStripCollapsed;
    saveStoredBool(IMAGE_STRIP_COLLAPSED_KEY, imageStripCollapsed);
    applyImageStripCollapse();
    scheduleFit(0);
    // The strip is a read-only side control; typing belongs in the TUI.
    if (termAdapter) termAdapter.focus();
  }

  function resetImageState() {
    imageSeq++;
    imageSignature = '';
    imageSignatureFor = null;
    viewedImages = [];
    closeImageViewer(false);
    imageThumbs.textContent = '';
    imageStrip.classList.add('hidden');
    imageStripCount.textContent = '0';
  }

  function openImageViewer(index) {
    if (!currentId || !viewedImages.length) return;
    viewerIndex = Math.max(0, Math.min(index, viewedImages.length - 1));
    showViewerImage();
    imageViewer.classList.remove('hidden');
    imageViewerClose.focus();
  }

  function showViewerImage() {
    const im = viewedImages[viewerIndex];
    if (!im) return;
    imageViewerImg.src = imageURL(currentId, im.id);
    imageViewerImg.alt = im.message || ('图片 ' + (viewerIndex + 1));
    const bits = ['第 ' + (viewerIndex + 1) + ' / ' + viewedImages.length + ' 张'];
    if (im.timestamp) bits.push(formatImageTime(im.timestamp));
    if (im.message) bits.push(im.message);
    imageViewerCaption.textContent = bits.join(' · ');
    imageViewerCaption.title = bits.join('\n');
    imageViewerPrev.disabled = viewerIndex <= 0;
    imageViewerNext.disabled = viewerIndex >= viewedImages.length - 1;
  }

  function formatImageTime(value) {
    const d = new Date(value);
    if (isNaN(d.getTime())) return value;
    try {
      return d.toLocaleString('zh-CN', { hour12: false });
    } catch (e) {
      return d.toISOString().replace('T', ' ').slice(0, 19);
    }
  }

  function stepImageViewer(delta) {
    if (imageViewer.classList.contains('hidden') || !viewedImages.length) return;
    const next = viewerIndex + delta;
    if (next < 0 || next >= viewedImages.length) return;
    viewerIndex = next;
    showViewerImage();
  }

  function closeImageViewer(focusTerm) {
    if (imageViewer.classList.contains('hidden')) return;
    imageViewer.classList.add('hidden');
    imageViewerImg.removeAttribute('src');
    viewerIndex = -1;
    if (focusTerm !== false && terminalVisible()) focusTerminal();
  }

  // setPermissionMode cycles with Shift+Tab until the transcript reports the
  // target. The TUI owns the cycle order, so the page verifies each step
  // instead of assuming a mode is one or two presses away.
  async function setPermissionMode(target) {
    const id = currentId;
    if (!id) return;
    chipMode.disabled = true;
    clearPermissionNote();
    try {
      let tl = await refreshComposerFromServer(id);
      let current = tl && tl.permissionMode ? tl.permissionMode : composerMeta.permissionMode;
      for (let i = 0; i < 6 && current !== target; i++) {
        if (!(await sendRaw('\x1b[Z'))) return;
        await sleep(320);
        tl = await refreshComposerFromServer(id);
        if (!tl || currentId !== id) return;
        current = tl.permissionMode || '';
      }
      if (current !== target) {
        setPermissionNote('没能在终端里切到「' + modeLabel(target) +
          '」；请在终端中用 Shift+Tab 切换。', true);
      }
    } finally {
      chipMode.disabled = false;
    }
  }

  function updateComposerFoot() {
    if (!composerBranch) return;
    const st = gitStatus;
    if (st && st.available) {
      composerBranch.textContent = st.branch || 'detached';
      composerBranch.title = st.branch
        ? '当前分支：' + st.branch + (st.ahead || st.behind
          ? '（ahead ' + (st.ahead || 0) + ', behind ' + (st.behind || 0) + '）' : '')
        : 'detached HEAD';
      composerAdd.textContent = '+' + (st.additions || 0);
      composerDel.textContent = '-' + (st.deletions || 0);
    } else {
      composerBranch.textContent = '—';
      composerBranch.title = st && st.reason ? st.reason : '';
      composerAdd.textContent = '+0';
      composerDel.textContent = '-0';
    }
  }

  async function sendRaw(text) {
    const id = currentId;
    if (!id) return;
    try {
      await api('/api/sessions/' + encodeURIComponent(id) + '/input', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ data: encodeText(text) })
      });
      return true;
    } catch (err) {
      if (!handleAuthError(err)) promptError.textContent = err.message;
      return false;
    }
  }

  // ---------- slash command completion ----------

  function updateCommandPopup() {
    if (!commandPop) return;
    const match = /^\/([^\s]*)$/.exec(promptInput.value);
    if (!match) {
      hideCommandPopup();
      return;
    }
    const q = match[1].toLowerCase();
    commandMatches = commandsList
      .filter((c) => c.name.toLowerCase().indexOf(q) === 0)
      .slice(0, 50);
    if (commandIndex >= commandMatches.length) commandIndex = 0;
    renderCommandList();
    commandPop.classList.remove('hidden');
  }

  function renderCommandList() {
    commandList.textContent = '';
    if (!commandMatches.length) {
      commandList.appendChild(make('div', 'command-empty', '没有匹配的命令'));
      return;
    }
    commandMatches.forEach((c, i) => {
      const row = make('div', 'command-row' + (i === commandIndex ? ' active' : ''));
      row.appendChild(make('span', 'command-name', '/' + c.name));
      if (c.description) row.appendChild(make('span', 'command-desc', c.description));
      row.appendChild(make('span', 'command-source', c.source || ''));
      row.addEventListener('mousedown', (ev) => {
        ev.preventDefault();
        acceptCommand(i);
      });
      row.addEventListener('mouseenter', () => {
        if (commandIndex === i) return;
        commandIndex = i;
        renderCommandList();
      });
      commandList.appendChild(row);
    });
  }

  function acceptCommand(index) {
    const c = commandMatches[index === undefined ? commandIndex : index];
    if (!c) return;
    promptInput.value = '/' + c.name + ' ';
    const pos = promptInput.value.length;
    promptInput.setSelectionRange(pos, pos);
    hideCommandPopup();
    promptInput.focus();
    autoGrowPrompt();
    saveDraft();
  }

  function hideCommandPopup() {
    if (commandPop) commandPop.classList.add('hidden');
    commandMatches = [];
    commandIndex = 0;
  }

  function applyMarkdown(kind) {
    const start = promptInput.selectionStart;
    const end = promptInput.selectionEnd;
    const sel = promptInput.value.slice(start, end);
    let insert = '';
    switch (kind) {
      case 'bold': insert = '**' + (sel || '粗体') + '**'; break;
      case 'italic': insert = '_' + (sel || '斜体') + '_'; break;
      case 'code': insert = '`' + (sel || '代码') + '`'; break;
      case 'link': insert = '[' + (sel || '链接文字') + '](url)'; break;
      case 'list':
        insert = sel
          ? sel.split('\n').map((l) => '- ' + l).join('\n')
          : '- 列表项';
        break;
      default: return;
    }
    promptInput.setRangeText(insert, start, end, 'end');
    autoGrowPrompt();
    promptInput.focus();
    saveDraft();
    updateCommandPopup();
  }

  // ---------- workspace layout sizes ----------

  function loadStoredBool(key) {
    try { return localStorage.getItem(key) === '1'; } catch (e) { return false; }
  }

  function loadStoredSet(key) {
    try {
      const saved = JSON.parse(localStorage.getItem(key));
      return new Set(Array.isArray(saved) ? saved.filter((x) => typeof x === 'string') : []);
    } catch (e) {
      return new Set();
    }
  }

  function saveStoredBool(key, value) {
    try { localStorage.setItem(key, value ? '1' : '0'); } catch (e) { /* browser storage unavailable */ }
  }

  function saveStoredSet(key, value) {
    try { localStorage.setItem(key, JSON.stringify([...value])); } catch (e) { /* browser storage unavailable */ }
  }

  // applySidebarVisibility hides the panel only on desktop widths. On narrow
  // screens the sidebar is the fixed drawer, so the saved desktop preference
  // must not hide it permanently.
  function applySidebarVisibility() {
    const desktop = window.innerWidth > 1023;
    if (workspaceEl) workspaceEl.classList.toggle('sidebar-hidden', desktop && sidebarHidden);
    if (btnMenu) {
      const expanded = desktop ? !sidebarHidden : sidebar.classList.contains('open');
      btnMenu.setAttribute('aria-expanded', expanded ? 'true' : 'false');
      btnMenu.title = desktop
        ? (sidebarHidden ? '展开会话列表' : '收起会话列表')
        : '会话列表';
    }
  }

  function toggleSidebar() {
    if (window.innerWidth <= 1023) {
      if (sidebar.classList.contains('open')) closeDrawer();
      else openDrawer();
      return;
    }
    sidebarHidden = !sidebarHidden;
    saveStoredBool(sidebarHiddenKey, sidebarHidden);
    applySidebarVisibility();
    scheduleFit(0);
  }

  // ---------- right panel: layout, visibility, tabs ----------------

  function loadLayout() {
    try {
      const saved = JSON.parse(localStorage.getItem(layoutKey));
      return saved && typeof saved === 'object' ? saved : {};
    } catch (e) {
      return {};
    }
  }

  function saveLayout() {
    try {
      localStorage.setItem(layoutKey, JSON.stringify(layout));
    } catch (e) { /* storage unavailable: sizes last for this page only */ }
  }

  function clampRPSize(width) {
    const stageW = stageEl ? stageEl.clientWidth : window.innerWidth;
    const max = Math.max(320, stageW - 360);
    return Math.max(320, Math.min(width, max));
  }

  function applyLayoutSizes() {
    if (!rightPanel) return;
    if (window.innerWidth > 1023 && layout.rpWidth) {
      const w = clampRPSize(layout.rpWidth);
      rightPanel.style.flexBasis = w + 'px';
      rightPanel.style.width = w + 'px';
    } else if (window.innerWidth > 1023) {
      rightPanel.style.flexBasis = '';
      rightPanel.style.width = '';
    }
  }

  function applyLayout() {
    if (!rightPanel) return;
    applyLayoutSizes();
    if (window.innerWidth <= 1023) {
      rightPanel.style.flexBasis = '';
      rightPanel.style.width = '';
    }
    scheduleFit(0);
    schedulePanelFit(0);
  }

  function startSplitterDrag(ev) {
    if (ev.button !== undefined && ev.button !== 0) return;
    ev.preventDefault();
    const stageRight = stageEl ? stageEl.getBoundingClientRect().right : window.innerWidth;
    document.body.classList.add('resizing', 'resizing-rp');
    const move = (e) => {
      layout.rpWidth = clampRPSize(stageRight - e.clientX - 5);
      applyLayoutSizes();
      scheduleFit(120);
      schedulePanelFit(120);
    };
    const up = () => {
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', up);
      document.body.classList.remove('resizing', 'resizing-rp');
      saveLayout();
      scheduleFit(0);
      schedulePanelFit(0);
    };
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', up, { once: true });
  }

  if (rpSplitter) {
    rpSplitter.addEventListener('pointerdown', startSplitterDrag);
    rpSplitter.addEventListener('keydown', (ev) => {
      if (ev.key !== 'ArrowLeft' && ev.key !== 'ArrowRight') return;
      ev.preventDefault();
      const current = rightPanel.getBoundingClientRect().width;
      layout.rpWidth = clampRPSize(current + (ev.key === 'ArrowLeft' ? 24 : -24));
      applyLayoutSizes();
      saveLayout();
      scheduleFit(0);
      schedulePanelFit(0);
    });
    rpSplitter.addEventListener('dblclick', () => {
      delete layout.rpWidth;
      saveLayout();
      applyLayout();
    });
  }

  // applyPanelVisibility hides the right panel only on desktop widths. Below
  // 1024px it is a drawer opened from the titlebar, so it must never be hidden
  // permanently by the desktop preference.
  function applyPanelVisibility() {
    if (!stageEl || !rightPanel) return;
    const desktop = window.innerWidth > 1023;
    stageEl.classList.toggle('panel-hidden', desktop && !panelVisible);
    if (!desktop) stageEl.classList.remove('panel-hidden');
    if (btnPanel) {
      const shown = desktop ? panelVisible : rightPanel.classList.contains('open');
      btnPanel.setAttribute('aria-pressed', shown ? 'true' : 'false');
      btnPanel.title = shown ? '隐藏文件 / Git / 终端面板' : '显示文件 / Git / 终端面板';
    }
  }

  function closePanelDrawer() {
    if (!rightPanel) return;
    rightPanel.classList.remove('open');
    applyPanelVisibility();
  }

  if (btnPanel) {
    btnPanel.addEventListener('click', () => {
      if (window.innerWidth <= 1023) {
        rightPanel.classList.toggle('open');
        applyPanelVisibility();
        setTimeout(fitPanelTerminal, 220);
        return;
      }
      panelVisible = !panelVisible;
      applyPanelVisibility();
      scheduleFit(0);
      setTimeout(fitPanelTerminal, 0);
    });
  }
  if (btnPanelClose) {
    btnPanelClose.addEventListener('click', () => {
      if (window.innerWidth <= 1023) {
        closePanelDrawer();
        return;
      }
      panelVisible = false;
      applyPanelVisibility();
      scheduleFit(0);
    });
  }

  function resetPanelScroll() {
    if (changesFilesEl) changesFilesEl.scrollTop = 0;
    if (fileTreeEl) fileTreeEl.scrollTop = 0;
    if (diffCodeEl) diffCodeEl.scrollTop = 0;
    if (editorCodeEl) editorCodeEl.scrollTop = 0;
    if (graphBodyEl) graphBodyEl.scrollTop = 0;
  }

  function activateRightTab(name) {
    for (const t of document.querySelectorAll('.rp-tab')) {
      const on = t.dataset.rp === name;
      t.classList.toggle('active', on);
      t.setAttribute('aria-selected', on ? 'true' : 'false');
    }
    for (const view of document.querySelectorAll('.rp-view')) {
      view.classList.toggle('hidden', view.id !== 'rp-' + name);
    }
    resetPanelScroll();
    if (name === 'terminal') {
      renderTerminals();
      requestAnimationFrame(() => {
        fitPanelTerminal();
        if (rpTermAdapter) rpTermAdapter.focus();
      });
      return;
    }
    const id = currentWorkspaceId();
    if (!id) {
      resetWorkspaceState();
      return;
    }
    if (name === 'files') loadFiles(id, workspaceSeq);
    else if (name === 'graph') loadGraph(id, workspaceSeq, false);
    else loadGitStatus(id, workspaceSeq);
  }

  // showRightPanel reveals the panel on both desktop and the phone drawer,
  // then lets the terminal fit after the drawer transition.
  function showRightPanel() {
    if (!rightPanel) return;
    if (window.innerWidth <= 1023) rightPanel.classList.add('open');
    else panelVisible = true;
    applyPanelVisibility();
    scheduleFit(0);
    setTimeout(fitPanelTerminal, 220);
  }

  for (const tab of document.querySelectorAll('.rp-tab')) {
    tab.addEventListener('click', () => activateRightTab(tab.dataset.rp));
  }

  if (rpRefresh) rpRefresh.addEventListener('click', () => loadGitStatus());
  if (rpFilesRefresh) rpFilesRefresh.addEventListener('click', () => loadFiles());
  if (rpGraphRefresh) rpGraphRefresh.addEventListener('click', () => loadGraph(null, undefined, false));
  if (changesFilter) {
    changesFilter.addEventListener('input', () => {
      changesQuery = changesFilter.value;
      renderChanges();
    });
  }
  if (filesFilter) {
    filesFilter.addEventListener('input', () => {
      filesQuery = filesFilter.value;
      renderFiles();
    });
  }
  if (rpNewTerminal) rpNewTerminal.addEventListener('click', createTerminal);

  applyPanelVisibility();
  applyLayout();

  // ---------- composer chips ----------

  if (chipMode) {
    chipMode.addEventListener('click', (ev) => {
      ev.stopPropagation();
      if (!currentId) return;
      openModeMenu();
    });
  }
  if (chipModel) {
    chipModel.addEventListener('click', (ev) => {
      ev.stopPropagation();
      openModelPicker();
    });
  }
  if (ctxMeter) {
    ctxMeter.addEventListener('click', () => {
      if (currentId) sendRaw('/context\r');
    });
  }

  for (const b of document.querySelectorAll('.tool-btn[data-md]')) {
    b.addEventListener('click', () => applyMarkdown(b.dataset.md));
  }

  if (settingsUpdateBtn) {
    settingsUpdateBtn.addEventListener('click', runUpdate);
  }


  // ---------- prompt box ----------

  function attachmentId() {
    attachmentSeq += 1;
    return 'a' + attachmentSeq;
  }

  function updateSendState() {
    promptSend.disabled = sendingPrompt || attachments.some((a) => a.status !== 'ready');
  }

  function renderAttachments() {
    attachmentsEl.textContent = '';
    const show = attachments.length > 0;
    attachmentsEl.classList.toggle('hidden', !show);
    if (show) {
      for (const a of attachments) {
        const chip = make('div', 'attachment');
        const img = document.createElement('img');
        img.src = a.previewUrl;
        img.alt = '';
        chip.appendChild(img);
        const meta = make('div', 'attachment-meta');
        meta.appendChild(make('span', 'attachment-name', a.name || 'image'));
        const state = make('span', 'attachment-state' + (a.status === 'error' ? ' error' : ''),
          a.status === 'uploading' ? '上传中…'
            : a.status === 'error' ? (a.error || '上传失败') : '已就绪');
        meta.appendChild(state);
        chip.appendChild(meta);
        const rm = make('button', 'attachment-remove', '×');
        rm.type = 'button';
        rm.title = '移除图片';
        rm.addEventListener('click', () => removeAttachment(a.id));
        chip.appendChild(rm);
        attachmentsEl.appendChild(chip);
      }
    }
    updateSendState();
  }

  function clearAttachments() {
    for (const a of attachments) {
      if (a.previewUrl) URL.revokeObjectURL(a.previewUrl);
    }
    attachments = [];
    renderAttachments();
  }

  function removeAttachment(id) {
    const a = attachments.find((x) => x.id === id);
    if (a && a.previewUrl) URL.revokeObjectURL(a.previewUrl);
    attachments = attachments.filter((x) => x.id !== id);
    renderAttachments();
  }

  function addImageFiles(files) {
    if (!currentId) return;
    const sessionId = currentId;
    for (const file of files) {
      if (attachments.length >= 6) {
        promptError.textContent = '一次最多添加 6 张图片';
        break;
      }
      if (!allowedImageTypes.has(file.type)) {
        promptError.textContent = '只接受 PNG、JPEG、GIF 或 WebP 图片';
        continue;
      }
      if (file.size > maxImageBytes) {
        promptError.textContent = '图片超过 10 MiB';
        continue;
      }
      const item = {
        id: attachmentId(),
        name: file.name || 'image',
        previewUrl: URL.createObjectURL(file),
        status: 'uploading',
        path: '',
        error: ''
      };
      attachments.push(item);
      renderAttachments();
      uploadAttachment(sessionId, file, item);
    }
  }

  async function uploadAttachment(sessionId, file, item) {
    const form = new FormData();
    form.append('file', file, file.name || 'image');
    try {
      const res = await api('/api/sessions/' + encodeURIComponent(sessionId) + '/uploads', {
        method: 'POST',
        body: form
      });
      if (currentId !== sessionId) return;
      item.path = res.path;
      item.name = res.name || item.name;
      item.mime = res.mime;
      item.status = 'ready';
      renderAttachments();
    } catch (err) {
      if (currentId !== sessionId) return;
      item.status = 'error';
      item.error = err.message || '上传失败';
      if (!handleAuthError(err)) promptError.textContent = '图片上传失败：' + item.error;
      renderAttachments();
    }
  }

  function autoGrowPrompt() {
    promptInput.style.height = 'auto';
    promptInput.style.height = Math.min(promptInput.scrollHeight, 180) + 'px';
  }

  // ↑/↓ recall previously sent prompts for the current view. Typing exits
  // history browsing; the draft typed before recalling comes back on ↓.
  function recallHistory(dir) {
    const list = promptHistory.get(currentKey) || [];
    if (!list.length) return false;
    if (historyIndex < 0) {
      if (dir > 0) return false;
      historyDraft = promptInput.value;
      historyIndex = list.length - 1;
    } else {
      historyIndex += dir;
      if (historyIndex >= list.length) {
        historyIndex = -1;
        promptInput.value = historyDraft;
        autoGrowPrompt();
        return true;
      }
      if (historyIndex < 0) historyIndex = 0;
    }
    promptInput.value = list[historyIndex];
    autoGrowPrompt();
    const pos = promptInput.value.length;
    promptInput.setSelectionRange(pos, pos);
    return true;
  }

  function pushHistory(key, text) {
    if (!key || !text) return;
    const list = promptHistory.get(key) || [];
    if (list[list.length - 1] !== text) list.push(text);
    while (list.length > 100) list.shift();
    promptHistory.set(key, list);
  }

  promptInput.addEventListener('input', () => {
    historyIndex = -1;
    autoGrowPrompt();
    updateCommandPopup();
  });
  promptInput.addEventListener('keydown', (ev) => {
    // Ctrl+Enter / Cmd+Enter inserts a newline, matching terminals where
    // Enter alone sends and Ctrl+Enter is the multi-line escape.
    if (ev.key === 'Enter' && (ev.ctrlKey || ev.metaKey) && !ev.altKey) {
      ev.preventDefault();
      promptInput.setRangeText('\n', promptInput.selectionStart, promptInput.selectionEnd, 'end');
      autoGrowPrompt();
      saveDraft();
      return;
    }
    if (!commandPop.classList.contains('hidden')) {
      if (ev.key === 'ArrowDown') {
        ev.preventDefault();
        commandIndex = commandMatches.length ? (commandIndex + 1) % commandMatches.length : 0;
        renderCommandList();
        return;
      }
      if (ev.key === 'ArrowUp') {
        ev.preventDefault();
        commandIndex = commandMatches.length
          ? (commandIndex - 1 + commandMatches.length) % commandMatches.length
          : 0;
        renderCommandList();
        return;
      }
      if (ev.key === 'Enter' || ev.key === 'Tab') {
        ev.preventDefault();
        acceptCommand();
        return;
      }
      if (ev.key === 'Escape') {
        ev.preventDefault();
        ev.stopPropagation();
        hideCommandPopup();
        return;
      }
    }
    if (!ev.shiftKey && !ev.altKey && !ev.ctrlKey && !ev.metaKey
        && (ev.key === 'ArrowUp' || ev.key === 'ArrowDown')
        && promptInput.selectionStart === promptInput.selectionEnd
        && (historyIndex >= 0 || promptInput.value === '')) {
      if (recallHistory(ev.key === 'ArrowUp' ? -1 : 1)) {
        ev.preventDefault();
        return;
      }
    }
    if (ev.key === 'Enter' && !ev.shiftKey) {
      ev.preventDefault();
      sendPrompt();
    }
  });
  promptForm.addEventListener('submit', (ev) => {
    ev.preventDefault();
    sendPrompt();
  });

  btnAttach.addEventListener('click', () => imageInput.click());
  imageInput.addEventListener('change', () => {
    addImageFiles(Array.from(imageInput.files || []));
    imageInput.value = '';
  });
  promptInput.addEventListener('paste', (ev) => {
    const files = Array.from((ev.clipboardData && ev.clipboardData.files) || [])
      .filter((f) => f.type.startsWith('image/'));
    if (!files.length) return;
    ev.preventDefault();
    addImageFiles(files);
  });
  promptForm.addEventListener('dragover', (ev) => {
    const types = (ev.dataTransfer && ev.dataTransfer.types) || [];
    if (Array.from(types).indexOf('Files') < 0) return;
    ev.preventDefault();
    promptForm.classList.add('dragover');
  });
  promptForm.addEventListener('dragleave', () => promptForm.classList.remove('dragover'));
  promptForm.addEventListener('drop', (ev) => {
    const files = Array.from((ev.dataTransfer && ev.dataTransfer.files) || []);
    if (!files.length) return;
    ev.preventDefault();
    promptForm.classList.remove('dragover');
    addImageFiles(files);
  });

  let sendingPrompt = false;

  async function sendPrompt() {
    if (!currentId || sendingPrompt) return;
    if (attachments.some((a) => a.status === 'uploading')) {
      promptError.textContent = '图片还在上传，请稍候';
      return;
    }
    if (attachments.some((a) => a.status === 'error')) {
      promptError.textContent = '请先移除上传失败的图片';
      return;
    }
    const paths = attachments.filter((a) => a.status === 'ready' && a.path).map((a) => a.path);
    let text = promptInput.value;
    if (paths.length) {
      const block = '[图片附件]\n' + paths.join('\n');
      text = text.trim()
        ? text.replace(/\s+$/, '') + '\n\n' + block
        : '请查看附件图片。\n\n' + block;
    }
    if (!text.trim()) return;
    const id = currentId;
    const sentKey = 'm:' + id;
    const sentText = text;
    sendingPrompt = true;
    updateSendState();
    promptError.textContent = '';
    hideCommandPopup();
    // Bracketed paste keeps a multi-line prompt (including the attachment
    // block) as one paste; a bare newline would submit each line separately.
    const payload = text.indexOf('\n') >= 0
      ? '\x1b[200~' + text + '\x1b[201~' + '\r'
      : text + '\r';
    try {
      await api('/api/sessions/' + encodeURIComponent(id) + '/input', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ data: encodeText(payload) })
      });
      if (currentId === id) {
        promptInput.value = '';
        drafts.delete(id);
        autoGrowPrompt();
        clearAttachments();
      }
      pushHistory(sentKey, sentText);
      // The Transcript is written asynchronously; catch it after the TUI has
      // echoed the prompt and the model has started answering.
      setTimeout(() => {
        if (currentId === id) refreshComposerFromServer(id);
      }, 800);
      setTimeout(() => {
        if (currentId === id) refreshComposerFromServer(id);
      }, 2400);
      // Claude usually starts editing files after the first tool call; this
      // makes the composer footer catch up without waiting for the poll tick.
      setTimeout(() => {
        if (currentId === id) loadGitStatus(id);
      }, 3500);
    } catch (err) {
      if (!handleAuthError(err)) promptError.textContent = err.message;
    } finally {
      sendingPrompt = false;
      updateSendState();
      if (currentId === id) promptInput.focus();
    }
  }

  // ---------- terminal adapter ----------

  const fontFamilies = ['jetbrains', 'system', 'cascadia', 'noto'];

  function createTerminalAdapter(container) {
    return window.TerminalPane.create(container, {
      appearance: appearance,
      onData: (data) => {
        const bytes = consumeCtrlLatch(data);
        noteTuiPickerInput(bytes);
        sendInput(bytes);
      },
      onResize: () => scheduleFit(150),
      // Claude Code's TUI uses Ctrl+J for a newline. Browsers cannot deliver
      // Ctrl+Enter to the TUI as a distinct byte (it arrives as a plain Enter
      // and submits), so map that shortcut to the TUI's own newline key.
      ctrlEnterNewline: true,
      // Ctrl+Shift+C / Cmd+C / Ctrl+C with a selection copy the terminal's
      // own selection instead of sending ^C to the PTY.
      onCopy: (text) => copyTextToClipboard(text)
    });
  }

  function ensureTerm() {
    if (termAdapter) return termAdapter;
    termAdapter = createTerminalAdapter(termEl);
    return termAdapter;
  }

  // terminalVisible gates fit/scroll work while the empty state is showing or
  // the Session view is hidden.
  function terminalVisible() {
    return !stageEl.classList.contains('hidden') && !sessionView.classList.contains('hidden');
  }

  function focusTerminal() {
    ensureTerm();
    doFit();
    if (termAdapter) {
      termAdapter.scrollToBottom();
      termAdapter.focus();
    }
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
    if (!termAdapter || !terminalVisible()) return;
    const size = termAdapter.fit();
    if (!size) return;
    updateClipHeight();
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
    const sent = consumeCtrlLatch(bytes);
    noteTuiPickerInput(sent);
    sendInput(sent);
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
      // Clearing the search must not also interrupt the Session in the TUI.
      ev.stopPropagation();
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

  // ---------- copy terminal text ----------

  let copyStatusTimer = null;

  function flashCopyStatus(text, ok) {
    if (!copyStatus) return;
    copyStatus.textContent = text;
    copyStatus.classList.toggle('error', !ok);
    copyStatus.classList.remove('hidden');
    if (copyStatusTimer) clearTimeout(copyStatusTimer);
    copyStatusTimer = setTimeout(() => copyStatus.classList.add('hidden'), 1500);
  }

  // execCommand still works over plain HTTP, where navigator.clipboard is
  // undefined because the page is not a secure context.
  function legacyCopy(text) {
    const area = document.createElement('textarea');
    area.value = text;
    area.setAttribute('readonly', '');
    area.style.position = 'fixed';
    area.style.top = '-1000px';
    document.body.appendChild(area);
    area.select();
    let ok = false;
    try { ok = document.execCommand('copy'); } catch (e) { ok = false; }
    area.remove();
    flashCopyStatus(ok ? '已复制' : '复制失败', ok);
  }

  function copyTextToClipboard(text) {
    const clean = String(text || '').replace(/\s+$/, '');
    if (!clean) return false;
    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(clean).then(
        () => flashCopyStatus('已复制', true),
        () => legacyCopy(clean)
      );
    } else {
      legacyCopy(clean);
    }
    return true;
  }

  function copyTerminalText() {
    if (!termAdapter) return;
    // A selection is what the user pointed at; otherwise copy what is on
    // screen. Rows clipped below the pane (the TUI input strip) are left out.
    const skip = sessionView.classList.contains('composer-overlay') ? TUI_CLIP_ROWS : 0;
    copyTextToClipboard(termAdapter.selectionText() || termAdapter.visibleText(skip));
  }

  btnCopyTerm.addEventListener('click', copyTerminalText);

  // Right-click on a selection offers Copy. Without a selection the browser's
  // own menu stays, so the terminal's other actions are not taken away.
  function hideTermMenu() {
    if (termMenu) termMenu.classList.add('hidden');
  }
  if (termMenuCopy) {
    termMenuCopy.addEventListener('click', () => {
      if (termAdapter) copyTextToClipboard(termAdapter.selectionText());
      hideTermMenu();
    });
  }
  termEl.addEventListener('contextmenu', (ev) => {
    if (!termAdapter || !termAdapter.hasSelection()) return;
    const text = termAdapter.selectionText();
    if (!text || !text.trim()) return;
    ev.preventDefault();
    if (termMenu) {
      const left = Math.min(ev.clientX, window.innerWidth - 150);
      const top = Math.min(ev.clientY, window.innerHeight - 48);
      termMenu.style.left = Math.max(8, left) + 'px';
      termMenu.style.top = Math.max(8, top) + 'px';
      termMenu.classList.remove('hidden');
    }
  });
  document.addEventListener('click', (ev) => {
    if (termMenu && !termMenu.classList.contains('hidden') && !termMenu.contains(ev.target)) {
      hideTermMenu();
    }
  });
  termEl.addEventListener('scroll', hideTermMenu, true);

  // With the TUI input covered, clicking the terminal must not move keyboard
  // focus into the hidden input; the composer stays the input. A native TUI
  // selector opened from the Composer is the exception: it needs the terminal's
  // arrow keys until Enter or Escape closes it.
  termEl.addEventListener('click', () => {
    if (!sessionView.classList.contains('composer-overlay')) return;
    if (tuiPickerOpen) focusTerminal();
    else promptInput.focus();
  });

  btnTuiInput.addEventListener('click', () => {
    if (!COMPOSER_ENABLED) return;
    composerCover = !composerCover;
    saveStoredBool(COMPOSER_COVER_KEY, composerCover);
    applyComposerCover();
    if (currentKind !== 'managed') return;
    if (composerCover) promptInput.focus();
    else focusTerminal();
  });

  imageStripToggle.addEventListener('click', toggleImageStrip);
  imageViewerClose.addEventListener('click', () => closeImageViewer());
  imageViewerPrev.addEventListener('click', () => stepImageViewer(-1));
  imageViewerNext.addEventListener('click', () => stepImageViewer(1));
  imageViewer.addEventListener('click', (ev) => {
    if (ev.target === imageViewer) closeImageViewer();
  });

  // ---------- websocket ----------

  function sendInput(text) {
    if (socket && socket.readyState === WebSocket.OPEN) {
      socket.send(JSON.stringify({ type: 'input', data: encodeText(text) }));
    }
  }

  // noteTuiPickerInput watches input aimed at a native TUI selector. Enter,
  // a lone Escape and the model picker's session-only shortcut close it; the
  // browser keyboard then goes back to the Composer instead of the hidden TUI
  // input. Arrow keys start with ESC too, so only a standalone ESC counts.
  function noteTuiPickerInput(text) {
    if (!tuiPickerOpen) return;
    if (text !== '\x1b' && text.indexOf('\r') < 0 && text !== 's') return;
    tuiPickerOpen = false;
    setTimeout(() => {
      if (currentKind === 'managed') promptInput.focus();
    }, 0);
  }

  function connect(kind, id) {
    disconnect();
    attachEnded = false;
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    const path = kind === 'terminal'
      ? '/api/terminals/' + encodeURIComponent(id) + '/ws'
      : '/api/ws?session=' + encodeURIComponent(id);
    const ws = new WebSocket(proto + '://' + location.host + path);
    socket = ws;
    inReplay = true;
    setConn('连接中…', 'wait');

    ws.onopen = () => {
      if (socket !== ws) return;
      reconnectAttempt = 0;
      setConn('已连接', 'ok');
      // A fit that ran before this socket opened could not report its size.
      // The attaching client owns Terminal Size, so always announce it.
      lastCols = 0;
      lastRows = 0;
      if (terminalVisible()) doFit();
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
      scheduleReconnect(kind, id);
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

  function connectionIsCurrent(kind, id) {
    if (kind === 'terminal') {
      return currentKind === 'terminal' && currentTerminal && currentTerminal.id === id;
    }
    return currentKind === 'managed' && currentId === id;
  }

  function scheduleReconnect(kind, id) {
    if (!connectionIsCurrent(kind, id) || reconnectTimer || attachEnded) return;
    const delay = Math.min(30000, 1000 * Math.pow(2, reconnectAttempt));
    reconnectAttempt++;
    setConn('重连中（' + Math.round(delay / 1000) + ' 秒）', 'wait');
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null;
      if (connectionIsCurrent(kind, id)) connect(kind, id);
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
          if (terminalVisible()) termAdapter.scrollToBottom();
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
      case 'exit': {
        const isTerminal = currentKind === 'terminal';
        attachEnded = true;
        setConn(isTerminal ? '终端已退出' : '会话已退出', 'bad');
        if (reconnectTimer) {
          clearTimeout(reconnectTimer);
          reconnectTimer = null;
        }
        if (termAdapter) {
          termAdapter.feed(new TextEncoder().encode('\r\n[' + (isTerminal ? '终端' : '会话') + '已退出]\r\n'));
        }
        setKeybarEnabled(false);
        refreshSessions();
        if (currentKind === 'managed' && currentId) refreshSessionMeta(currentId);
        break;
      }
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
      if (msg.event && msg.event.permission_mode) {
        composerMeta.permissionMode = msg.event.permission_mode;
        updateComposerMeta();
      }
      if (currentSession && currentSession.id === sid) {
        currentSession.activity = s ? s.activity : currentSession.activity;
        currentSession.hooksActive = true;
        updateHeader(currentSession);
      }
      // /clear switched the conversation to a new transcript: read it now so
      // the context meter drops without waiting for the 5-second poll.
      if (msg.event && msg.event.hook_event_name === 'SessionStart' && msg.event.source === 'clear') {
        refreshSessionMeta(sid);
      }
      // A submitted prompt is the moment an image enters the transcript.
      // Claude writes the line asynchronously, so give it a beat before the
      // strip asks; the poll remains the fallback.
      if (msg.event && msg.event.hook_event_name === 'UserPromptSubmit') {
        setTimeout(() => {
          if (currentId === sid) refreshSessionImages(sid);
        }, 500);
      }
    }

    if (prevActivity !== (s && s.activity)) {
      renderSidebar();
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
      if (msg.card.permissionMode) {
        composerMeta.permissionMode = msg.card.permissionMode;
        updateComposerMeta();
      }
      if (currentSession && currentSession.id === sid) {
        if (msg.activity) currentSession.activity = msg.activity;
        currentSession.hooksActive = true;
        updateHeader(currentSession);
      }
      upsertPermissionCard(msg.card);
    }
    if (s) {
      renderSidebar();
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
      updateDocumentTitle();
    }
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
    if (rpTermAdapter) {
      rpTermAdapter.setAppearance(appearance);
      schedulePanelFit(0);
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
      if (terminalVisible() && termAdapter) termAdapter.scrollToBottom();
    });
  }

  window.addEventListener('resize', () => {
    applySidebarVisibility();
    applyPanelVisibility();
    applyLayoutSizes();
    scheduleFit(150);
    if (window.innerWidth > 720) closeDrawer();
    if (window.innerWidth > 1023) closePanelDrawer();
  });

  if ('matchMedia' in window) {
    const narrow = window.matchMedia('(max-width: 720px)');
    const onChange = () => { if (!narrow.matches) closeDrawer(); };
    if (narrow.addEventListener) narrow.addEventListener('change', onChange);
  }

  // ---------- boot ----------

  if (window.Taskboard) {
    window.Taskboard.init({
      onOpenSession: handleBoardSession,
      onAuthError: showLogin,
    });
  }
  applyAppearance();
  applySidebarVisibility();
  if (COMPOSER_ENABLED) {
    promptForm.classList.remove('hidden');
    promptForm.removeAttribute('aria-hidden');
  }
  applyImageStripCollapse();
  showEmptyState();
  boot();
})();
