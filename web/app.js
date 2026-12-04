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

  // ---------- helpers ----------

  function b64encode(bytes) {
    let bin = '';
    for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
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
      startPolling();
      scheduleFit(0);
    } catch (err) {
      showLogin();
      if (err.status !== 401) loginError.textContent = err.message;
    }
  }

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
            '<button type="button" class="mini resume" title="重启并接着原对话">重启</button>' +
            '<button type="button" class="mini fresh" title="重启，从空对话开始">新对话</button>' +
            '</div>'
          : '') +
        '<div class="actions">' +
        '<button type="button" class="mini rename" title="重命名">✎</button>' +
        '<button type="button" class="mini danger close" title="关闭">✕</button>' +
        '</div>';
      li.addEventListener('click', () => selectSession(s));
      if (exited) {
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
    sidebar.classList.remove('open');
    ensureTerm();
    term.reset();
    renderSessions(sessions);
    connect(s.id);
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

  // ---------- terminal ----------

  function ensureTerm() {
    if (term) return;
    term = new Terminal({
      fontFamily: '"Cascadia Mono", "JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      fontSize: 14,
      cursorBlink: true,
      scrollback: 5000,
      theme: {
        background: '#000000',
        foreground: '#d7dce3',
        cursor: '#5ea1ff',
        selectionBackground: 'rgba(94, 161, 255, 0.35)'
      }
    });
    fitAddon = new FitAddon.FitAddon();
    term.loadAddon(fitAddon);
    term.open(termEl);

    term.onData((data) => {
      if (socket && socket.readyState === WebSocket.OPEN) {
        socket.send(JSON.stringify({ type: 'input', data: encodeText(data) }));
      }
    });

    if ('ResizeObserver' in window) {
      new ResizeObserver(() => scheduleFit(150)).observe(termEl);
    } else {
      window.addEventListener('resize', () => scheduleFit(150));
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

  // ---------- misc ----------

  el('btn-menu').addEventListener('click', () => {
    sidebar.classList.toggle('open');
  });

  window.addEventListener('resize', () => scheduleFit(150));

  boot();
})();
