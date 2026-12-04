'use strict';

(function () {
  const el = (id) => document.getElementById(id);

  const loginEl = el('login');
  const appEl = el('app');
  const loginForm = el('login-form');
  const tokenInput = el('token');
  const loginError = el('login-error');
  const listEl = el('session-list');
  const titleEl = el('title');
  const badgeEl = el('badge');
  const connEl = el('conn');
  const emptyEl = el('empty');
  const termEl = el('terminal');
  const newForm = el('new-form');
  const newName = el('new-name');
  const newCwd = el('new-cwd');
  const newCwdList = el('new-cwd-list');
  const newError = el('new-error');
  const sessionError = el('session-error');
  const sidebar = el('sidebar');
  const versionEl = el('claude-version');
  const updateBtn = el('btn-update');
  const claudePanel = el('claude-panel');
  const claudePanelTitle = el('claude-panel-title');
  const claudeStatus = el('claude-status');
  const claudeOutput = el('claude-output');
  const scrim = el('scrim');
  const settingsEl = el('settings');
  const settingsBtn = el('btn-settings');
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

  // showClaudeVersion puts what `claude --version` reports in the top bar. A
  // failed lookup still ends with a label and the reason as a tooltip, so the
  // bar never stays on the placeholder.
  function showClaudeVersion(info) {
    if (info && info.version) {
      if (info.path !== undefined) claudePath = info.path || '';
      versionEl.textContent = 'claude v' + info.version;
      versionEl.classList.remove('unknown');
      versionEl.title = claudePath;
    } else {
      versionEl.textContent = 'claude 版本未知';
      versionEl.classList.add('unknown');
      versionEl.title = (info && info.error) || '';
    }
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

  // runUpdate executes `claude update` and shows its output. The button is
  // re-enabled in `finally`, and failures display the CLI output and the error
  // instead of leaving the user waiting.
  async function runUpdate() {
    updateBtn.disabled = true;
    updateBtn.textContent = '更新中…';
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
      updateBtn.disabled = false;
      updateBtn.textContent = '更新';
    }
  }

  updateBtn.addEventListener('click', runUpdate);

  // ---------- sessions ----------

  // updateCwdOptions offers the configured roots and the cwds already in use as
  // datalist candidates. Typing any other absolute path stays allowed.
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
  }

  function renderSessions(list) {
    sessions = list || [];
    updateCwdOptions();
    listEl.textContent = '';
    if (!sessions.length) {
      const li = document.createElement('li');
      li.className = 'empty-item';
      li.textContent = '还没有会话';
      listEl.appendChild(li);
      return;
    }
    for (const s of sessions) {
      const li = document.createElement('li');
      li.className = 'session-item' + (s.id === currentId ? ' active' : '');
      const exited = s.state === 'exited';
      li.innerHTML =
        '<div class="name"><span class="dot ' + escapeHtml(s.state) + '"></span>' +
        '<span>' + escapeHtml(s.name) + '</span></div>' +
        '<div class="cwd">' + escapeHtml(s.cwd) + '</div>' +
        '<div class="meta">' + escapeHtml(metaLabel(s)) + '</div>' +
        // An exited Session offers restart; a running one only rename and close.
        (exited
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
      if (exited && !s.adopted) {
        li.querySelector('.resume').addEventListener('click', (ev) => {
          ev.stopPropagation();
          restartSession(s, true);
        });
        li.querySelector('.fresh').addEventListener('click', (ev) => {
          ev.stopPropagation();
          restartSession(s);
        });
      }
      li.querySelector('.rename').addEventListener('click', (ev) => {
        ev.stopPropagation();
        renameSession(s);
      });
      li.querySelector('.close').addEventListener('click', (ev) => {
        ev.stopPropagation();
        closeSession(s);
      });
      listEl.appendChild(li);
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
      if (current) selectSession(current);
    } catch (err) {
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
        emptyEl.classList.remove('hidden');
        badgeEl.classList.add('hidden');
        titleEl.textContent = '选择或新建一个会话';
        setKeybarEnabled(false);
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

  function selectSession(s) {
    currentId = s.id;
    updateHeader(s);
    emptyEl.classList.add('hidden');
    newForm.classList.add('hidden');
    closeDrawer();
    ensureTerm();
    term.reset();
    setKeybarEnabled(true);
    renderSessions(sessions);
    connect(s.id);
  }

  function setKeybarEnabled(on) {
    keybar.classList.toggle('enabled', on);
    if (!on) setCtrlLatch(false);
  }

  // New session form.
  el('btn-new').addEventListener('click', () => {
    newForm.classList.toggle('hidden');
    newError.textContent = '';
    if (!newForm.classList.contains('hidden')) newCwd.focus();
  });

  el('btn-cancel-new').addEventListener('click', () => {
    newForm.classList.add('hidden');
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
      const list = await api('/api/sessions');
      renderSessions(list);
      const picked = list.find((s) => s.id === created.id) || created;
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

  el('btn-menu').addEventListener('click', () => {
    if (sidebar.classList.contains('open')) closeDrawer();
    else openDrawer();
  });

  el('btn-close-sidebar').addEventListener('click', closeDrawer);
  scrim.addEventListener('click', closeDrawer);

  document.addEventListener('keydown', (ev) => {
    if (ev.key !== 'Escape') return;
    if (sidebar.classList.contains('open')) {
      closeDrawer();
      return;
    }
    if (!settingsEl.classList.contains('hidden')) {
      closeSettings();
    }
  });

  // ---------- appearance ----------

  // Appearance Settings live in this browser only: the font size and theme
  // change how xterm.js draws, never the Session's Terminal Size (DESIGN §18).
  const settingsKey = 'cms.appearance.v1';
  const fontSizeMin = 10;
  const fontSizeMax = 28;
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
    const defaults = { theme: 'dark', fontSize: 14, cursorBlink: true };
    let saved = {};
    try {
      saved = JSON.parse(localStorage.getItem(settingsKey)) || {};
    } catch (e) { /* storage unavailable or corrupt: use defaults */ }
    const fontSize = Number(saved.fontSize);
    return {
      theme: saved.theme === 'light' ? 'light' : 'dark',
      fontSize: Number.isInteger(fontSize) && fontSize >= fontSizeMin && fontSize <= fontSizeMax
        ? fontSize : defaults.fontSize,
      cursorBlink: saved.cursorBlink !== false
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
    document.getElementById('font-dec').disabled = appearance.fontSize <= fontSizeMin;
    document.getElementById('font-inc').disabled = appearance.fontSize >= fontSizeMax;
    if (term) {
      term.options.fontSize = appearance.fontSize;
      term.options.cursorBlink = appearance.cursorBlink;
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
    settingsBtn.setAttribute('aria-expanded', 'true');
  }

  function closeSettings() {
    settingsEl.classList.add('hidden');
    settingsBackdrop.classList.add('hidden');
    settingsBtn.setAttribute('aria-expanded', 'false');
  }

  settingsBtn.addEventListener('click', () => {
    if (settingsEl.classList.contains('hidden')) openSettings();
    else closeSettings();
  });

  for (const b of settingsEl.querySelectorAll('[data-theme-choice]')) {
    b.addEventListener('click', () => setAppearance({ theme: b.dataset.themeChoice }));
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
    if (settingsEl.classList.contains('hidden')) return;
    if (settingsEl.contains(ev.target) || settingsBtn.contains(ev.target)) return;
    closeSettings();
  });

  // ---------- terminal ----------

  function ensureTerm() {
    if (term) return;
    term = new Terminal({
      fontFamily: '"Cascadia Mono", "JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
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
    setConn('连接中…');

    ws.onopen = () => {
      if (socket !== ws) return;
      reconnectAttempt = 0;
      setConn('已连接');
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
      setConn('已断开');
      scheduleReconnect(id);
    };

    ws.onerror = () => {
      if (socket !== ws) return;
      setConn('连接错误');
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
    setConn('未连接');
  }

  function scheduleReconnect(id) {
    if (currentId !== id || reconnectTimer) return;
    const delay = Math.min(30000, 1000 * Math.pow(2, reconnectAttempt));
    reconnectAttempt++;
    setConn('重连中（' + Math.round(delay / 1000) + ' 秒）');
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null;
      if (currentId === id) connect(id);
    }, delay);
  }

  function setConn(text) {
    connEl.textContent = text;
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
        setConn('会话已退出');
        if (reconnectTimer) {
          clearTimeout(reconnectTimer);
          reconnectTimer = null;
        }
        if (term) term.write('\r\n\x1b[31m[会话已退出]\x1b[0m\r\n');
        currentId = null;
        setKeybarEnabled(false);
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

  // ---------- misc ----------

  applyAppearance();

  boot();
})();
