'use strict';

(function () {
  const el = (id) => document.getElementById(id);

  const loginEl = el('login');
  const appEl = el('app');
  const loginForm = el('login-form');
  const tokenInput = el('token');
  const loginError = el('login-error');
  const listEl = el('session-list');
  const cardListEl = el('card-list');
  const dashCountEl = el('dash-count');
  const titleEl = el('title');
  const badgeEl = el('badge');
  const connEl = el('conn');
  const termEl = el('terminal');
  const dashboardEl = el('dashboard');
  const newForm = el('new-form');
  const newName = el('new-name');
  const newCwd = el('new-cwd');
  const newCwdList = el('new-cwd-list');
  const cwdHints = el('cwd-hints');
  const newError = el('new-error');
  const sessionError = el('session-error');
  const sidebar = el('sidebar');
  const backBtn = el('btn-back');
  const menuBtn = el('btn-menu');
  const newBtn = el('btn-new');
  const versionEl = el('claude-version');
  const versionSideEl = el('claude-version-side');
  const claudePanel = el('claude-panel');
  const claudePanelTitle = el('claude-panel-title');
  const claudeStatus = el('claude-status');
  const claudeOutput = el('claude-output');
  const scrim = el('scrim');
  const settingsEl = el('settings');
  const settingsBtn = el('btn-settings');
  const menuPop = el('menu-pop');
  const menuUpdate = el('menu-update');
  const menuAppearance = el('menu-appearance');
  const settingsBackdrop = el('settings-backdrop');
  const fontSizeEl = el('font-size');
  const cursorBlinkEl = el('cursor-blink');
  const keybar = el('keybar');
  const ctrlLatch = el('key-ctrl');

  let term = null;
  let fitAddon = null;
  let socket = null;
  let sessions = [];
  let roots = [];
  let currentId = null;
  let inReplay = false;
  let lastCols = 0;
  let lastRows = 0;
  let reconnectAttempt = 0;
  let reconnectTimer = null;
  let fitTimer = null;
  let pollTimer = null;
  let claudePath = '';

  // ---------- helpers ----------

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

  function stateLabel(state) {
    return { running: '运行中', attached: '已连接', exited: '已退出' }[state] || state;
  }

  // metaLabel is the list's second line: state, exit code, and last output time.
  function metaLabel(s) {
    let text = stateLabel(s.state);
    if (s.state === 'exited' && s.exitCode !== undefined && s.exitCode !== null) {
      text += ' · 退出码 ' + s.exitCode;
    }
    if (relativeTime(s.lastOutputAt)) text += ' · ' + relativeTime(s.lastOutputAt);
    return text;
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

  async function api(path, options) {
    const res = await fetch(path, Object.assign({ credentials: 'same-origin' }, options));
    if (res.status === 204) return null;
    let body = null;
    try { body = await res.json(); } catch (e) { /* no body */ }
    if (!res.ok) {
      const err = new Error((body && body.error) || ('HTTP ' + res.status));
      err.status = res.status;
      // Keep the parsed body: the update endpoint returns the CLI output
      // alongside the error, and the page shows both.
      err.body = body;
      throw err;
    }
    return body;
  }

  // ---------- login ----------

  function showLogin() {
    loginEl.classList.remove('hidden');
    appEl.classList.add('hidden');
    tokenInput.focus();
  }

  function showApp() {
    loginEl.classList.add('hidden');
    appEl.classList.remove('hidden');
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
      const [list, rootInfo] = await Promise.all([
        api('/api/sessions'),
        api('/api/roots').catch(() => ({ roots: [] }))
      ]);
      roots = (rootInfo && rootInfo.roots) || [];
      showApp();
      renderSessions(list);
      loadClaudeInfo();
      startPolling();
      scheduleFit(0);
    } catch (err) {
      showLogin();
      if (err.status !== 401) loginError.textContent = err.message;
    }
  }

  // ---------- claude version and update ----------

  // showClaudeVersion puts what `claude --version` reports in the top bar and
  // the sidebar. A failed lookup still ends with a label and the reason as a
  // tooltip, so the bar never stays on the placeholder.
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

  // runUpdate executes `claude update` and shows its output. The menu item is
  // re-enabled in `finally`, and failures display the CLI output and the error
  // instead of leaving the user waiting.
  async function runUpdate() {
    menuUpdate.disabled = true;
    menuUpdate.textContent = '更新中…';
    try {
      const result = await api('/api/claude/update', { method: 'POST' });
      const version = (result && result.version) || '';
      if (version) showClaudeVersion({ version: version });
      const running = sessions.filter((s) => s.state !== 'exited').length;
      let status = version ? '现在安装的是 v' + version + '。' : '';
      if (running) {
        status += '运行中的 ' + running + ' 个会话要重启后才使用新版本。';
      }
      const output = (result && result.output) || '（claude update 没有输出）';
      showClaudePanel('claude update 完成', status, output);
    } catch (err) {
      const body = err.body || {};
      let status = '更新失败：' + err.message;
      const running = sessions.filter((s) => s.state !== 'exited').length;
      if (running) status += '\n运行中的会话仍在用旧版本，未受影响。';
      showClaudePanel('claude update 失败', status, body.output || '（没有输出）');
    } finally {
      menuUpdate.disabled = false;
      menuUpdate.textContent = '更新';
    }
  }

  menuUpdate.addEventListener('click', () => {
    closeMenu();
    runUpdate();
  });

  // ---------- sessions ----------

  // updateCwdOptions offers the configured roots and the cwds already in use
  // as datalist candidates. Typing any other absolute path stays allowed.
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
    // Quick chips in the form: the configured roots, one tap each.
    const used = new Set();
    cwdHints.textContent = '';
    for (const dir of roots) {
      if (used.has(dir)) continue;
      used.add(dir);
      const chip = document.createElement('button');
      chip.type = 'button';
      chip.className = 'cwd-chip';
      chip.textContent = dir;
      chip.title = dir;
      chip.addEventListener('click', () => { newCwd.value = dir; newCwd.focus(); });
      cwdHints.appendChild(chip);
    }
  }

  // renderSessions fills both the sidebar rows and the dashboard cards from the
  // same list; both views stay in sync through polling.
  function renderSessions(list) {
    sessions = list || [];
    updateCwdOptions();
    renderRows();
    renderCards();
    renderDashCount();
  }

  function renderDashCount() {
    const n = sessions.length;
    dashCountEl.textContent = n === 0
      ? '还没有会话'
      : (n + ' 个会话' + (sessions.filter((s) => s.state === 'exited').length
        ? '，' + sessions.filter((s) => s.state === 'exited').length + ' 个已退出' : ''));
  }

  // ---------- sidebar rows ----------

  function renderRows() {
    listEl.textContent = '';
    for (const s of sessions) {
      const li = document.createElement('li');
      li.className = 'session-item' + (s.id === currentId ? ' active' : '');
      li.innerHTML =
        '<div class="name"><span class="dot ' + escapeHtml(s.state) + '"></span>' +
        '<span>' + escapeHtml(s.name) + '</span></div>' +
        '<div class="cwd">' + escapeHtml(s.cwd) + '</div>' +
        '<div class="meta">' + escapeHtml(metaLabel(s)) + '</div>' +
        // An exited Session offers restart; a running one only rename and close.
        (s.state === 'exited'
          ? '<div class="restart-row">' +
            (s.adopted ? '' : '<button type="button" class="mini resume" title="重启并接着原对话">重启</button>') +
            '<button type="button" class="mini fresh" title="重启，从空对话开始">新对话</button>' +
            '</div>'
          : '') +
        '<div class="actions">' +
        '<button type="button" class="mini rename" title="重命名">✎</button>' +
        '<button type="button" class="mini danger close" title="关闭">✕</button>' +
        '</div>';
      li.addEventListener('click', () => selectSession(s));
      bindSessionActions(li, s, '.resume', () => restartSession(s, true));
      bindSessionActions(li, s, '.fresh', () => restartSession(s));
      bindSessionActions(li, s, '.rename', () => renameSession(s));
      bindSessionActions(li, s, '.close', () => closeSession(s));
      listEl.appendChild(li);
    }
  }

  function bindSessionActions(li, s, selector, handler) {
    const btn = li.querySelector(selector);
    if (!btn) return;
    btn.addEventListener('click', (ev) => {
      ev.stopPropagation();
      handler();
    });
  }

  // ---------- dashboard cards ----------

  function renderCards() {
    cardListEl.textContent = '';
    if (!sessions.length) {
      const li = document.createElement('li');
      li.className = 'empty-item';
      li.innerHTML =
        '<div class="big"><div>还没有会话</div>' +
        '<div>在上面点击「新建会话」，为任意目录创建一个 claude 对话。</div></div>';
      cardListEl.appendChild(li);
      return;
    }
    for (const s of sessions) {
      const li = document.createElement('li');
      li.className = 'session-card' + (s.id === currentId ? ' active' : '');
      li.innerHTML =
        '<div class="card-top">' +
        '<div class="dot ' + escapeHtml(s.state) + '"></div>' +
        '<div class="card-name">' + escapeHtml(s.name) + '</div>' +
        '<div class="card-state ' + escapeHtml(s.state) + '">' +
        stateLabel(s.state) + '</div>' +
        '</div>' +
        '<div class="card-cwd">' + escapeHtml(s.cwd) + '</div>' +
        '<div class="card-meta">' + escapeHtml(metaLabel(s)) + '</div>' +
        '<div class="card-actions">' +
        // An Adopted Session has no conversation to resume, so it only offers
        // 新对话, the same rule the sidebar rows use.
        (s.state === 'exited'
          ? (s.adopted ? '' : '<button type="button" class="mini resume" title="重启并接着原对话">重启</button>') +
            '<button type="button" class="mini fresh" title="重启，从空对话开始">新对话</button>'
          : '') +
        '<button type="button" class="mini rename" title="重命名">✎</button>' +
        '<button type="button" class="mini danger close" title="关闭">✕</button>' +
        '</div>';
      li.addEventListener('click', () => selectSession(s));
      bindCardAction(li, s, '.resume', () => restartSession(s, true));
      bindCardAction(li, s, '.fresh', () => restartSession(s));
      bindCardAction(li, s, '.rename', () => renameSession(s));
      bindCardAction(li, s, '.close', () => closeSession(s));
      cardListEl.appendChild(li);
    }
  }

  function bindCardAction(card, s, selector, handler) {
    const btn = card.querySelector(selector);
    if (!btn) return;
    btn.addEventListener('click', (ev) => {
      ev.stopPropagation();
      handler();
    });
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
      sessionError.textContent = err.message;
    }
  }

  // restartSession restarts an exited Session. resume picks the conversation
  // mode; a new conversation drops the old one, so it asks first.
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
      const current = sessions.find((x) => x.id === s.id);
      if (current && currentId === s.id) showTerminal(current);    } catch (err) {
      sessionError.textContent = err.message;
    }
  }

  async function closeSession(s) {
    sessionError.textContent = '';
    if (!window.confirm('关闭会话 “' + s.name + '”？其中的 tmux 会话会被终止。')) return;
    try {
      await api('/api/sessions/' + encodeURIComponent(s.id), { method: 'DELETE' });
      if (s.id === currentId) {
        currentId = null;
        disconnect();
        if (term) term.reset();
        showDashboard();
      }
      await refreshSessions();
    } catch (err) {
      sessionError.textContent = err.message;
    }
  }

  async function refreshSessions() {
    try {
      const list = await api('/api/sessions');
      renderSessions(list);
      const cur = list.find((s) => s.id === currentId);
      if (cur) updateHeader(cur);
    } catch (err) {
      if (err.status === 401) {
        stopPolling();
        disconnect();
        showLogin();
      }
    }
  }

  function startPolling() {
    stopPolling();
    pollTimer = setInterval(refreshSessions, 5000);
  }

  function stopPolling() {
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
  }

  function updateHeader(s) {
    titleEl.textContent = s.name + ' — ' + s.cwd;
    badgeEl.classList.remove('hidden');
    badgeEl.textContent = metaLabel(s);
  }

  // ---------- views ----------

  // showDashboard is the landing view: cards instead of the terminal. Closing a
  // session or coming back from one lands here.
  function showDashboard() {
    dashboardEl.classList.remove('hidden');
    termEl.classList.add('hidden');
    keybar.classList.remove('enabled');
    backBtn.classList.add('hidden');
    menuBtn.classList.add('hidden');
    setCtrlLatch(false);
    titleEl.textContent = '会话列表';
    badgeEl.classList.add('hidden');
    renderCards();
    renderRows();
  }

  // showTerminal opens the terminal on a Session. The dashboard swaps away; the
  // WebSocket is (re)built when a Session is actually selected.
  function showTerminal(s) {
    if (!s) return;
    currentId = s.id;
    dashboardEl.classList.add('hidden');
    termEl.classList.remove('hidden');
    backBtn.classList.remove('hidden');
    menuBtn.classList.remove('hidden');
    updateHeader(s);
    renderCards();
    renderRows();
    ensureTerm();
    setKeybarEnabled(true);
    if (!socket || socket.readyState === WebSocket.CLOSED) {
      connect(s.id);
    }
  }

  function selectSession(s) {
    showTerminal(s);
    closeDrawer();
  }

  backBtn.addEventListener('click', () => {
    disconnect();
    showDashboard();
  });

  // New session button and form.
  newBtn.addEventListener('click', () => {
    const willOpen = newForm.classList.contains('hidden');
    newForm.classList.toggle('hidden');
    newBtn.setAttribute('aria-expanded', willOpen ? 'true' : 'false');
    newError.textContent = '';
    if (willOpen) newCwd.focus();
  });

  el('btn-cancel-new').addEventListener('click', () => {
    newForm.classList.add('hidden');
    newBtn.setAttribute('aria-expanded', 'false');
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
      newBtn.setAttribute('aria-expanded', 'false');
      await refreshSessions();
      const picked = sessions.find((x) => x.id === created.id) || created;
      selectSession(picked);
    } catch (err) {
      newError.textContent = err.message;
    }
  });

  // ---------- drawer ----------

  function openDrawer() {
    sidebar.classList.add('open');
    scrim.classList.add('show');
  }

  function closeDrawer() {
    sidebar.classList.remove('open');
    scrim.classList.remove('show');
  }

  menuBtn.addEventListener('click', () => {
    if (sidebar.classList.contains('open')) closeDrawer();
    else openDrawer();
  });

  el('btn-close-sidebar').addEventListener('click', closeDrawer);
  scrim.addEventListener('click', closeDrawer);

  document.addEventListener('keydown', (ev) => {
    if (ev.key !== 'Escape') return;
    if (!menuPop.classList.contains('hidden')) {
      closeMenu();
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
    if (!dashboardEl.classList.contains('hidden')) {
      // Escape leaves a session's terminal back to the dashboard.
      disconnect();
      showDashboard();
    }
  });

  // ---------- appearance ----------

  // Appearance Settings live in this browser only: the font size and theme
  // change how xterm.js draws, never the Session's Terminal Size (DESIGN §18).
  const settingsKey = 'cms.appearance.v1';
  const fontSizeMin = 10;
  const fontSizeMax = 28;
  // Terminal font families; each is a stack ending in generic fallbacks so a
  // machine missing the named font still renders instead of falling back to an
  // ugly default. Order matters: named fonts first.
  const fontStacks = {
    system: {
      ui: 'system-ui, -apple-system, "Segoe UI Variable", "Segoe UI", Roboto, "Helvetica Neue", Arial, "Noto Sans", "Noto Sans CJK SC", "Microsoft YaHei", sans-serif',
      term: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'
    },
    jetbrains: {
      ui: '"JetBrains Mono", "Cascadia Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      term: '"JetBrains Mono", "Cascadia Mono", "Noto Sans Mono", "Source Code Pro", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'
    },
    cascadia: {
      ui: '"Cascadia Mono", "JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      term: '"Cascadia Mono", "JetBrains Mono", "Noto Sans Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'
    },
    noto: {
      ui: '"Noto Sans Mono", "JetBrains Mono", "Cascadia Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      term: '"Noto Sans Mono", "JetBrains Mono", "Cascadia Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'
    }
  };
  const themes = {
    dark: {
      background: '#000000',
      foreground: '#d7dce3',
      cursor: '#5ea1ff',
      cursorAccent: '#000000',
      selectionBackground: 'rgba(94, 161, 255, 0.35)'
    },
    light: {
      background: '#ffffff',
      foreground: '#1c2430',
      cursor: '#1f6feb',
      cursorAccent: '#ffffff',
      selectionBackground: 'rgba(31, 111, 235, 0.25)'
    }
  };
  let appearance = loadAppearance();

  function loadAppearance() {
    const defaults = { theme: 'dark', fontSize: 14, cursorBlink: true, fontFamily: 'jetbrains' };
    let saved = {};
    try {
      saved = JSON.parse(localStorage.getItem(settingsKey)) || {};
    } catch (e) { /* storage unavailable or corrupt: use defaults */ }
    const fontSize = Number(saved.fontSize);
    const fontFamily = Object.prototype.hasOwnProperty.call(fontStacks, saved.fontFamily)
      ? saved.fontFamily : defaults.fontFamily;
    return {
      theme: saved.theme === 'light' ? 'light' : 'dark',
      fontSize: Number.isInteger(fontSize) && fontSize >= fontSizeMin && fontSize <= fontSizeMax
        ? fontSize : defaults.fontSize,
      cursorBlink: saved.cursorBlink !== false,
      fontFamily
    };
  }

  function saveAppearance() {
    try {
      localStorage.setItem(settingsKey, JSON.stringify(appearance));
    } catch (e) { /* private mode or full storage: settings last for this page only */ }
  }

  function applyAppearance() {
    document.documentElement.dataset.theme = appearance.theme;
    const stacks = fontStacks[appearance.fontFamily];
    document.documentElement.style.setProperty('--ui-font', stacks.ui);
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
    if (term) {
      term.options.fontSize = appearance.fontSize;
      term.options.cursorBlink = appearance.cursorBlink;
      term.options.fontFamily = stacks.term;
      term.options.theme = themes[appearance.theme];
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

  function openMenu() {
    menuPop.classList.remove('hidden');
    settingsBtn.setAttribute('aria-expanded', 'true');
  }

  function closeMenu() {
    menuPop.classList.add('hidden');
    settingsBtn.setAttribute('aria-expanded', 'false');
  }

  settingsBtn.addEventListener('click', () => {
    if (menuPop.classList.contains('hidden')) openMenu();
    else closeMenu();
  });

  // The font item opens the appearance sheet for theme, family, size and
  // cursor blink; the menu closes first so the sheet is not covered. The
  // click must not bubble to the document handler, which would close the
  // sheet right after opening it.
  menuAppearance.addEventListener('click', (ev) => {
    ev.stopPropagation();
    closeMenu();
    openSettings();
  });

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

  // The backdrop covers the page on narrow screens, so a tap anywhere outside
  // the sheet closes it. Wide screens hide the backdrop and use this instead.
  settingsBackdrop.addEventListener('click', closeSettings);

  document.addEventListener('click', (ev) => {
    if (!menuPop.classList.contains('hidden')) {
      if (ev.target.closest('.dropdown')) return;
      closeMenu();
    }
    if (settingsEl.classList.contains('hidden')) return;
    if (settingsEl.contains(ev.target)) return;
    closeSettings();
  });

  // ---------- terminal ----------

  function ensureTerm() {
    if (term) return;
    term = new Terminal({
      fontFamily: fontStacks[appearance.fontFamily].term,
      fontSize: appearance.fontSize,
      cursorBlink: appearance.cursorBlink,
      scrollback: 5000,
      theme: themes[appearance.theme]
    });
    fitAddon = new FitAddon.FitAddon();
    term.loadAddon(fitAddon);
    term.open(termEl);

    term.onData((data) => {
      sendInput(consumeCtrlLatch(data));
    });

    if ('ResizeObserver' in window) {
      new ResizeObserver(() => scheduleFit(150)).observe(termEl);
    } else {
      window.addEventListener('resize', () => scheduleFit(150));
    }
  }

  function sendInput(text) {
    if (socket && socket.readyState === WebSocket.OPEN) {
      socket.send(JSON.stringify({ type: 'input', data: encodeText(text) }));
    }
  }

  function scheduleFit(delay) {
    if (fitTimer) clearTimeout(fitTimer);
    fitTimer = setTimeout(doFit, delay);
  }

  function doFit() {
    fitTimer = null;
    if (!term || !fitAddon || termEl.offsetWidth === 0) return;
    try {
      fitAddon.fit();
    } catch (e) {
      return;
    }
    if (term.cols !== lastCols || term.rows !== lastRows) {
      lastCols = term.cols;
      lastRows = term.rows;
      if (socket && socket.readyState === WebSocket.OPEN) {
        socket.send(JSON.stringify({ type: 'resize', cols: lastCols, rows: lastRows }));
      }
    }
  }

  // ---------- key bar ----------

  // The bytes each key sends, exactly as a hardware keyboard would.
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

  // Ctrl combos: pressing Ctrl once latches it for the next character
  // typed on the system keyboard (or key bar) and then releases. Pressing it
  // a second time cancels. The mapping mirrors a terminal's Ctrl+<key>.
  function ctrlByteFor(ch) {
    const code = ch.charCodeAt(0);
    if (code >= 0x61 && code <= 0x7a) return String.fromCharCode(code - 0x60); // a-z
    if (code >= 0x41 && code <= 0x5a) return String.fromCharCode(code - 0x40); // A-Z
    if (code === 0x20) return '\x00';
    if (code === 0x3f) return '\x7f'; // Ctrl-?
    return null;
  }

  // A latched Ctrl only applies to plain characters; special keys release it
  // untouched, so Ctrl followed by an arrow is just an arrow.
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

  // Tapping a key must not move focus off the terminal: on a phone that would
  // close the system keyboard the user is typing on.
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

  // ---------- websocket ----------

  function connect(id) {
    disconnect();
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
      // Send the size right away. Replaying at the wrong size draws the old
      // screen with wrong line wrapping until the next resize.
      doFit();
      if (socket === ws && ws.readyState === WebSocket.OPEN && term) {
        ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
        lastCols = term.cols;
        lastRows = term.rows;
      }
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
    if (currentId !== id || reconnectTimer) return;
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
      case 'scrollback':
        if (!term) return;
        if (inReplay) {
          term.reset();
          inReplay = false;
        }
        term.write(b64decode(msg.data));
        break;
      case 'output':
        if (!term) return;
        inReplay = false;
        enqueueWrite(b64decode(msg.data));
        break;
      case 'exit':
        setConn('会话已退出', 'bad');
        if (reconnectTimer) {
          clearTimeout(reconnectTimer);
          reconnectTimer = null;
        }
        if (term) term.write('\r\n\x1b[31m[会话已退出]\x1b[0m\r\n');
        setKeybarEnabled(false);
        currentId = null;
        refreshSessions();
        break;
      default:
        break;
    }
  }

  let pendingWrites = [];
  let rafPending = null;

  function enqueueWrite(bytes) {
    pendingWrites.push(bytes);
    if (rafPending === null) {
      rafPending = requestAnimationFrame(flushWrites);
    }
  }

  function flushWrites() {
    rafPending = null;
    const chunks = pendingWrites;
    pendingWrites = [];
    for (const chunk of chunks) term.write(chunk);
  }

  // ---------- viewport ----------

  // Keep the view on the last line when the keyboard opens, the drawer closes
  // or the font changes, so the prompt is never pushed off screen.
  function scrollToBottom() {
    if (term && term.buffer && term.buffer.active) {
      term.scrollToBottom();
    }
  }

  if ('visualViewport' in window) {
    window.visualViewport.addEventListener('resize', () => {
      scheduleFit(100);
      scrollToBottom();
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
  showDashboard();
  boot();
})();
