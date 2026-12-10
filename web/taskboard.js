'use strict';

// Task Board: the default overview. It owns project/task data, the seven
// status columns, the detail drawer and Markdown rendering. Session selection
// stays in app.js; init() receives the callbacks that cross that boundary.
(function () {
  const el = (id) => document.getElementById(id);
  const PROJECT_KEY = 'cms.taskboard.project.v1';

  const STATUSES = [
    { value: 'backlog', label: '待立项', icon: '☰', tone: 'slate' },
    { value: 'todo', label: '等待认领', icon: '☰', tone: 'violet' },
    { value: 'in_progress', label: '处理中', icon: '✎', tone: 'green' },
    { value: 'in_review', label: '等你确认', icon: '◉', tone: 'blue' },
    { value: 'blocked', label: '遇到阻碍', icon: '!', tone: 'amber' },
    { value: 'done', label: '完成', icon: '✓', tone: 'teal' },
    { value: 'cancelled', label: '取消', icon: '×', tone: 'gray' },
  ];
  const PRIORITIES = [
    { value: 'none', label: '无', tone: 'gray' },
    { value: 'low', label: '低', tone: 'blue' },
    { value: 'medium', label: '中', tone: 'slate' },
    { value: 'high', label: '高', tone: 'orange' },
    { value: 'urgent', label: '紧急', tone: 'red' },
  ];
  const AVATAR_COLORS = ['#ee7330', '#e7af36', '#0096b8', '#2eaf5a', '#d92e3c', '#e4429e', '#3250df', '#623be2', '#5c5c5c'];

  const STATUS_BY_VALUE = Object.fromEntries(STATUSES.map((s) => [s.value, s]));
  const PRIORITY_BY_VALUE = Object.fromEntries(PRIORITIES.map((p) => [p.value, p]));

  let callbacks = {};
  let initialized = false;
  const state = {
    projects: [],
    projectId: '',
    tasks: [],
    query: '',
    priority: '',
    assignee: '',
    currentTask: null,
    projectTasks: [],
    draggingId: '',
    editingProjectId: '',
    docsProjectId: '',
    roots: [],
    loadSeq: 0,
  };

  // ---------- DOM ----------
  const boardEl = el('taskboard');
  const projectBtn = el('board-project-btn');
  const projectAvatar = el('board-project-avatar');
  const projectName = el('board-project-name');
  const projectMenu = el('board-project-menu');
  const docsBtn = el('board-docs-btn');
  const boardSearch = el('board-search');
  const boardPriority = el('board-priority');
  const boardAssignee = el('board-assignee');
  const boardNewTask = el('board-new-task');
  const boardStats = el('board-stats');
  const boardEmpty = el('board-empty');
  const boardError = el('board-error');
  const boardColumns = el('board-columns');

  const taskModal = el('task-modal');
  const taskModalBackdrop = el('task-modal-backdrop');
  const taskModalTitle = el('task-modal-title');
  const taskModalProject = el('task-modal-project');
  const tmTitle = el('tm-title');
  const tmDescription = el('tm-description');
  const tmStatus = el('tm-status');
  const tmPriority = el('tm-priority');
  const tmAssignee = el('tm-assignee');
  const tmLabels = el('tm-labels');
  const tmStart = el('tm-start');
  const tmDue = el('tm-due');
  const tmBranch = el('tm-branch');
  const tmError = el('tm-error');
  const tmCreate = el('tm-create');

  const projectModal = el('project-modal');
  const projectModalBackdrop = el('project-modal-backdrop');
  const projectModalTitle = el('project-modal-title');
  const pmName = el('pm-name');
  const pmKey = el('pm-key');
  const pmPath = el('pm-path');
  const pmError = el('pm-error');
  const pmSave = el('pm-save');

  const docsModal = el('docs-modal');
  const docsModalBackdrop = el('docs-modal-backdrop');
  const docsTitle = el('docs-title');
  const docsText = el('docs-text');
  const docsPreview = el('docs-preview');
  const docsError = el('docs-error');
  const docsSave = el('docs-save');

  const drawer = el('task-drawer');
  const drawerBackdrop = el('task-drawer-backdrop');
  const tdIdentifier = el('td-identifier');
  const tdTitle = el('td-title');
  const tdTitleInput = el('td-title-input');
  const tdStatus = el('td-status');
  const tdPriority = el('td-priority');
  const tdAssignee = el('td-assignee');
  const tdBranch = el('td-branch');
  const tdStart = el('td-start');
  const tdDue = el('td-due');
  const tdParent = el('td-parent');
  const tdLabels = el('td-labels');
  const tdDescription = el('td-description');
  const tdDescriptionPreview = el('td-description-preview');
  const tdBlockers = el('td-blockers');
  const tdSave = el('td-save');
  const tdOpenSession = el('td-open-session');
  const tdDelete = el('td-delete');
  const tdStatusNote = el('td-status-note');
  const tdActivities = el('td-activities');
  const tdCommentForm = el('td-comment-form');
  const tdComment = el('td-comment');

  // ---------- small helpers ----------

  function make(tag, cls, text) {
    const node = document.createElement(tag);
    if (cls) node.className = cls;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function splitLabels(value) {
    return String(value || '')
      .split(/[,，\n]/)
      .map((s) => s.trim())
      .filter(Boolean);
  }

  function escapeHtml(value) {
    return String(value || '')
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function renderMarkdown(value) {
    const raw = String(value || '');
    if (!raw.trim()) return '';
    if (window.marked && window.DOMPurify) {
      try {
        return window.DOMPurify.sanitize(window.marked.parse(raw, { gfm: true, breaks: true }));
      } catch (e) { /* fall through to escaped text */ }
    }
    return escapeHtml(raw).replace(/\n/g, '<br>');
  }

  function setMarkdown(node, value) {
    if (!node) return;
    node.innerHTML = renderMarkdown(value);
    node.classList.toggle('hidden', !String(value || '').trim());
  }

  function statusLabel(value) {
    return STATUS_BY_VALUE[value] ? STATUS_BY_VALUE[value].label : String(value || '');
  }

  function priorityLabel(value) {
    return PRIORITY_BY_VALUE[value] ? PRIORITY_BY_VALUE[value].label : String(value || '');
  }

  function relativeTime(iso) {
    const t = Date.parse(iso);
    if (!t) return '';
    const delta = Date.now() - t;
    if (delta < 60 * 1000) return '刚刚';
    if (delta < 60 * 60 * 1000) return Math.floor(delta / 60000) + ' 分钟前';
    if (delta < 24 * 60 * 60 * 1000) return Math.floor(delta / 3600000) + ' 小时前';
    const d = new Date(t);
    return (d.getMonth() + 1) + ' 月 ' + d.getDate() + ' 日';
  }

  function avatarFor(name) {
    const text = String(name || '?').trim() || '?';
    let hash = 0;
    for (let i = 0; i < text.length; i++) hash = (hash * 31 + text.charCodeAt(i)) >>> 0;
    const ascii = text.match(/[A-Za-z0-9]/);
    return {
      letter: (ascii ? ascii[0] : text.slice(0, 1)).toUpperCase() || '?',
      color: AVATAR_COLORS[hash % AVATAR_COLORS.length],
    };
  }

  function debounce(fn, ms) {
    let timer = null;
    return function () {
      const args = arguments;
      clearTimeout(timer);
      timer = setTimeout(() => fn.apply(null, args), ms);
    };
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

  function jsonRequest(method, body) {
    return {
      method: method,
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    };
  }

  function handleAuth(err) {
    if (err && err.status === 401 && callbacks.onAuthError) {
      callbacks.onAuthError();
      return true;
    }
    return false;
  }

  function setBoardError(message) {
    boardError.textContent = message || '';
  }

  function currentProject() {
    return state.projects.find((p) => p.id === state.projectId) || null;
  }

  function saveProjectId() {
    try {
      if (state.projectId) localStorage.setItem(PROJECT_KEY, state.projectId);
      else localStorage.removeItem(PROJECT_KEY);
    } catch (e) { /* private mode: selection lasts for this page */ }
  }

  // ---------- init and bind ----------

  function init(opts) {
    callbacks = opts || {};
    if (initialized) return;
    initialized = true;
    try {
      state.projectId = localStorage.getItem(PROJECT_KEY) || '';
    } catch (e) { /* ignore */ }
    fillSelects();
    bind();
    loadRoots();
  }

  function fillSelects() {
    for (const select of [tdStatus, tmStatus]) {
      select.textContent = '';
      for (const status of STATUSES) {
        const option = make('option', '', status.label);
        option.value = status.value;
        select.appendChild(option);
      }
    }
    for (const select of [tdPriority, tmPriority]) {
      select.textContent = '';
      for (const priority of PRIORITIES) {
        const option = make('option', '', priority.label);
        option.value = priority.value;
        select.appendChild(option);
      }
    }
  }

  function bind() {
    projectBtn.addEventListener('click', (ev) => {
      ev.stopPropagation();
      if (!projectMenu.classList.contains('hidden')) {
        closeProjectMenu();
        return;
      }
      renderProjectMenu();
      projectMenu.classList.remove('hidden');
      projectBtn.setAttribute('aria-expanded', 'true');
    });
    document.addEventListener('click', (ev) => {
      if (projectMenu.classList.contains('hidden')) return;
      if (projectMenu.contains(ev.target) || projectBtn.contains(ev.target)) return;
      closeProjectMenu();
    });

    docsBtn.addEventListener('click', openDocs);
    boardNewTask.addEventListener('click', () => openTaskModal('todo'));
    boardSearch.addEventListener('input', debounce(() => {
      state.query = boardSearch.value.trim();
      loadTasks();
    }, 250));
    boardPriority.addEventListener('change', () => {
      state.priority = boardPriority.value;
      loadTasks();
    });
    boardAssignee.addEventListener('input', debounce(() => {
      state.assignee = boardAssignee.value.trim();
      loadTasks();
    }, 250));

    el('task-modal-close').addEventListener('click', closeTaskModal);
    el('tm-cancel').addEventListener('click', closeTaskModal);
    taskModalBackdrop.addEventListener('click', closeTaskModal);
    tmCreate.addEventListener('click', createTask);
    tmTitle.addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter' && (ev.ctrlKey || ev.metaKey)) {
        ev.preventDefault();
        createTask();
      }
    });

    el('project-modal-close').addEventListener('click', closeProjectModal);
    el('pm-cancel').addEventListener('click', closeProjectModal);
    projectModalBackdrop.addEventListener('click', closeProjectModal);
    pmSave.addEventListener('click', saveProject);

    el('docs-close').addEventListener('click', closeDocs);
    el('docs-cancel').addEventListener('click', closeDocs);
    docsModalBackdrop.addEventListener('click', closeDocs);
    docsSave.addEventListener('click', saveDocs);
    docsText.addEventListener('input', () => setMarkdown(docsPreview, docsText.value));

    el('td-close').addEventListener('click', closeDrawer);
    drawerBackdrop.addEventListener('click', closeDrawer);
    tdSave.addEventListener('click', saveDetail);
    tdDelete.addEventListener('click', deleteTask);
    tdOpenSession.addEventListener('click', openTaskSession);
    tdDescription.addEventListener('input', debounce(() => {
      setMarkdown(tdDescriptionPreview, tdDescription.value);
    }, 200));
    tdCommentForm.addEventListener('submit', async (ev) => {
      ev.preventDefault();
      await addComment();
    });

    // Capture Escape before app.js's document handler so a board dialog closes
    // instead of clearing the hidden session selection.
    document.addEventListener('keydown', (ev) => {
      if (ev.key !== 'Escape') return;
      if (!projectMenu.classList.contains('hidden')) {
        closeProjectMenu();
        ev.stopPropagation();
        return;
      }
      if (!docsModal.classList.contains('hidden')) {
        closeDocs();
        ev.stopPropagation();
        return;
      }
      if (!projectModal.classList.contains('hidden')) {
        closeProjectModal();
        ev.stopPropagation();
        return;
      }
      if (!taskModal.classList.contains('hidden')) {
        closeTaskModal();
        ev.stopPropagation();
        return;
      }
      if (!drawer.classList.contains('hidden')) {
        closeDrawer();
        ev.stopPropagation();
      }
    }, true);
  }

  async function loadRoots() {
    try {
      const info = await api('/api/roots');
      state.roots = (info && info.roots) || [];
    } catch (e) {
      if (!handleAuth(e)) state.roots = [];
    }
  }

  // ---------- projects ----------

  async function loadProjects() {
    state.projects = (await api('/api/taskboard/projects')) || [];
    if (!state.projects.length) {
      state.projectId = '';
      state.tasks = [];
      saveProjectId();
      return;
    }
    if (!state.projectId || !state.projects.some((p) => p.id === state.projectId)) {
      state.projectId = state.projects[0].id;
      saveProjectId();
    }
  }

  function renderProject() {
    const project = currentProject();
    if (project) {
      const a = avatarFor(project.name);
      projectAvatar.textContent = a.letter;
      projectAvatar.style.background = a.color;
      projectName.textContent = project.name;
      projectBtn.title = project.workspacePath || project.name;
      projectBtn.disabled = false;
      docsBtn.disabled = false;
      boardNewTask.disabled = false;
    } else {
      projectAvatar.textContent = 'T';
      projectAvatar.style.background = '#5c5c5c';
      projectName.textContent = '任务看板';
      projectBtn.title = '创建项目';
      projectBtn.disabled = false;
      docsBtn.disabled = true;
      boardNewTask.disabled = true;
    }
  }

  function renderProjectMenu() {
    projectMenu.textContent = '';
    projectMenu.appendChild(make('div', 'board-menu-caption', '切换项目'));
    if (!state.projects.length) {
      projectMenu.appendChild(make('div', 'board-menu-empty', '还没有项目'));
    }
    for (const project of state.projects) {
      const button = make('button', 'board-menu-item' + (project.id === state.projectId ? ' active' : ''));
      button.type = 'button';
      button.setAttribute('role', 'menuitem');
      const a = avatarFor(project.name);
      const avatar = make('span', 'proj-avatar', a.letter);
      avatar.style.background = a.color;
      button.appendChild(avatar);
      const text = make('span', 'board-menu-text');
      text.appendChild(make('span', 'board-menu-name', project.name));
      text.appendChild(make('span', 'board-menu-meta', project.key + ' · ' + project.workspacePath));
      button.appendChild(text);
      if (project.id === state.projectId) button.appendChild(make('span', 'board-menu-check', '✓'));
      button.addEventListener('click', () => selectProject(project.id));
      projectMenu.appendChild(button);
    }
    projectMenu.appendChild(make('div', 'menu-sep'));
    if (currentProject()) {
      const settings = make('button', 'board-menu-item', '项目设置');
      settings.type = 'button';
      settings.setAttribute('role', 'menuitem');
      settings.addEventListener('click', () => {
        closeProjectMenu();
        openProjectModal(currentProject());
      });
      projectMenu.appendChild(settings);
    }
    const create = make('button', 'board-menu-item', '＋ 创建项目');
    create.type = 'button';
    create.setAttribute('role', 'menuitem');
    create.addEventListener('click', () => {
      closeProjectMenu();
      openProjectModal(null);
    });
    projectMenu.appendChild(create);
  }

  function closeProjectMenu() {
    projectMenu.classList.add('hidden');
    projectBtn.setAttribute('aria-expanded', 'false');
  }

  async function selectProject(id) {
    state.projectId = id;
    saveProjectId();
    closeProjectMenu();
    state.query = '';
    state.priority = '';
    state.assignee = '';
    boardSearch.value = '';
    boardPriority.value = '';
    boardAssignee.value = '';
    await loadTasks();
  }

  function openProjectModal(project) {
    state.editingProjectId = project ? project.id : '';
    projectModalTitle.textContent = project ? '项目设置' : '创建项目';
    pmName.value = project ? project.name : '';
    pmKey.value = project ? project.key : '';
    pmKey.disabled = !!project;
    pmPath.value = project ? project.workspacePath : (state.roots[0] || '');
    pmError.textContent = '';
    projectModal.classList.remove('hidden');
    projectModalBackdrop.classList.remove('hidden');
    pmName.focus();
  }

  function closeProjectModal() {
    projectModal.classList.add('hidden');
    projectModalBackdrop.classList.add('hidden');
    state.editingProjectId = '';
  }

  async function saveProject() {
    pmError.textContent = '';
    const name = pmName.value.trim();
    const workspacePath = pmPath.value.trim();
    if (!name) {
      pmError.textContent = '项目名不能为空';
      return;
    }
    if (!workspacePath) {
      pmError.textContent = '必须指定工作目录';
      return;
    }
    pmSave.disabled = true;
    try {
      let project;
      if (state.editingProjectId) {
        project = await api('/api/taskboard/projects/' + encodeURIComponent(state.editingProjectId),
          jsonRequest('PATCH', { name, workspacePath }));
        const index = state.projects.findIndex((p) => p.id === project.id);
        if (index >= 0) state.projects[index] = project;
      } else {
        project = await api('/api/taskboard/projects', jsonRequest('POST', {
          name,
          key: pmKey.value.trim(),
          workspacePath,
        }));
        state.projects.push(project);
        state.projectId = project.id;
        saveProjectId();
      }
      closeProjectModal();
      renderProject();
      await loadTasks();
    } catch (err) {
      if (handleAuth(err)) return;
      pmError.textContent = err.message;
    } finally {
      pmSave.disabled = false;
    }
  }

  // ---------- tasks and board ----------

  async function loadTasks() {
    const seq = ++state.loadSeq;
    try {
      const params = new URLSearchParams();
      if (state.projectId) params.set('project', state.projectId);
      if (state.query) params.set('q', state.query);
      if (state.priority) params.set('priority', state.priority);
      if (state.assignee) params.set('assignee', state.assignee);
      const tasks = (await api('/api/taskboard/tasks?' + params.toString())) || [];
      if (seq !== state.loadSeq) return;
      state.tasks = tasks;
      setBoardError('');
      renderAll();
    } catch (err) {
      if (seq !== state.loadSeq) return;
      if (!handleAuth(err)) setBoardError(err.message);
    }
  }

  function renderAll() {
    renderProject();
    renderStats();
    renderBoard();
    renderEmpty();
  }

  function renderStats() {
    boardStats.textContent = '';
    const counts = {};
    for (const status of STATUSES) counts[status.value] = 0;
    for (const task of state.tasks) counts[task.status] = (counts[task.status] || 0) + 1;
    const items = [
      { label: '全部', value: state.tasks.length, tone: 'neutral' },
      { label: '处理中', value: counts.in_progress, tone: 'green' },
      { label: '等你确认', value: counts.in_review, tone: 'blue' },
      { label: '遇到阻碍', value: counts.blocked, tone: 'amber' },
      { label: '完成', value: counts.done, tone: 'teal' },
    ];
    for (const item of items) {
      const chip = make('span', 'board-stat tone-' + item.tone);
      chip.appendChild(make('span', 'board-stat-dot'));
      chip.appendChild(make('span', 'board-stat-label', item.label));
      chip.appendChild(make('span', 'board-stat-value', String(item.value)));
      boardStats.appendChild(chip);
    }
  }

  function renderEmpty() {
    boardEmpty.textContent = '';
    const project = currentProject();
    if (!project) {
      boardEmpty.appendChild(make('span', '', '还没有项目。'));
      const create = make('button', 'ghost', '创建项目');
      create.type = 'button';
      create.addEventListener('click', () => openProjectModal(null));
      boardEmpty.appendChild(create);
      boardEmpty.classList.remove('hidden');
      return;
    }
    if (!state.tasks.length) {
      const filtered = !!(state.query || state.priority || state.assignee);
      boardEmpty.appendChild(make('span', '',
        filtered ? '没有匹配的任务。' : '还没有任务。点击右上角「新建任务」开始。'));
      boardEmpty.classList.remove('hidden');
      return;
    }
    boardEmpty.classList.add('hidden');
  }

  function renderBoard() {
    boardColumns.textContent = '';
    for (const status of STATUSES) {
      const column = make('section', 'board-column tone-' + status.tone);
      column.dataset.status = status.value;

      const head = make('header', 'board-column-head');
      head.appendChild(make('span', 'board-column-icon', status.icon));
      head.appendChild(make('span', 'board-column-name', status.label));
      const count = state.tasks.filter((t) => t.status === status.value).length;
      head.appendChild(make('span', 'board-column-count', String(count)));
      const add = make('button', 'board-column-add', '+');
      add.type = 'button';
      add.title = '在「' + status.label + '」新建任务';
      add.addEventListener('click', () => openTaskModal(status.value));
      head.appendChild(add);
      column.appendChild(head);

      const rail = make('div', 'board-rail');
      rail.dataset.status = status.value;
      const list = state.tasks.filter((t) => t.status === status.value);
      if (!list.length) rail.appendChild(make('p', 'board-column-empty', '暂无任务'));
      for (const task of list) rail.appendChild(renderCard(task));

      rail.addEventListener('dragover', (ev) => {
        ev.preventDefault();
        ev.dataTransfer.dropEffect = 'move';
        rail.classList.add('drop-target');
      });
      rail.addEventListener('dragleave', (ev) => {
        if (!rail.contains(ev.relatedTarget)) rail.classList.remove('drop-target');
      });
      rail.addEventListener('drop', (ev) => {
        ev.preventDefault();
        rail.classList.remove('drop-target');
        const id = ev.dataTransfer.getData('text/plain') || state.draggingId;
        if (id) moveTask(id, status.value);
      });
      column.appendChild(rail);
      boardColumns.appendChild(column);
    }
  }

  function renderCard(task) {
    const card = make('article', 'board-card');
    card.dataset.id = task.id;
    card.draggable = true;
    card.tabIndex = 0;
    card.setAttribute('aria-label', task.identifier + ' ' + task.title);

    const top = make('div', 'board-card-top');
    top.appendChild(make('span', 'board-card-id', task.identifier));
    top.appendChild(make('span', 'rp-spacer'));
    if (task.sessionId) {
      const session = make('span', 'card-session', '⌁');
      session.title = '已绑定会话';
      top.appendChild(session);
    }
    card.appendChild(top);
    card.appendChild(make('div', 'board-card-title', task.title));

    const meta = make('div', 'board-card-meta');
    if (task.priority && task.priority !== 'none') {
      const chip = make('span', 'priority-chip tone-' + (PRIORITY_BY_VALUE[task.priority] || {}).tone);
      chip.appendChild(make('span', 'priority-bars', '▮'));
      chip.appendChild(make('span', '', priorityLabel(task.priority)));
      meta.appendChild(chip);
    }
    const labels = Array.isArray(task.labels) ? task.labels : [];
    for (const label of labels.slice(0, 2)) meta.appendChild(make('span', 'label-chip', label));
    if (labels.length > 2) meta.appendChild(make('span', 'label-chip', '+' + (labels.length - 2)));
    meta.appendChild(make('span', 'rp-spacer'));
    if (task.commentCount > 0) {
      const comments = make('span', 'card-comments', String(task.commentCount));
      comments.title = task.commentCount + ' 条评论';
      meta.appendChild(comments);
    }
    if (task.assignee) {
      const a = avatarFor(task.assignee);
      const avatar = make('span', 'card-avatar', a.letter);
      avatar.style.background = a.color;
      avatar.title = task.assignee;
      meta.appendChild(avatar);
    }
    card.appendChild(meta);

    card.addEventListener('click', () => {
      if (state.draggingId) return;
      openTask(task.id);
    });
    card.addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter' || ev.key === ' ') {
        ev.preventDefault();
        openTask(task.id);
      }
    });
    card.addEventListener('dragstart', (ev) => {
      state.draggingId = task.id;
      ev.dataTransfer.effectAllowed = 'move';
      ev.dataTransfer.setData('text/plain', task.id);
      card.classList.add('dragging');
    });
    card.addEventListener('dragend', () => {
      state.draggingId = '';
      card.classList.remove('dragging');
      for (const rail of boardColumns.querySelectorAll('.board-rail')) {
        rail.classList.remove('drop-target');
      }
    });
    return card;
  }

  async function moveTask(id, status) {
    const task = state.tasks.find((t) => t.id === id);
    if (!task || task.status === status) return;
    try {
      const updated = await api('/api/taskboard/tasks/' + encodeURIComponent(id),
        jsonRequest('PATCH', { version: task.version, status: status }));
      replaceTask(updated);
      renderAll();
      setBoardError('');
    } catch (err) {
      if (handleAuth(err)) return;
      if (err.status === 409) {
        await loadTasks();
        setBoardError('任务已被其他窗口修改，已刷新。');
      } else {
        setBoardError(err.message);
      }
    }
  }

  function replaceTask(task) {
    const index = state.tasks.findIndex((t) => t.id === task.id);
    if (index >= 0) state.tasks[index] = task;
    if (state.currentTask && state.currentTask.id === task.id) {
      state.currentTask = task;
    }
  }

  // ---------- create task ----------

  function openTaskModal(status) {
    const project = currentProject();
    if (!project) {
      openProjectModal(null);
      return;
    }
    taskModalTitle.textContent = '新建任务';
    taskModalProject.textContent = '项目：' + project.name + '（' + project.key + '）';
    tmTitle.value = '';
    tmDescription.value = '';
    tmStatus.value = status || 'todo';
    tmPriority.value = 'none';
    tmAssignee.value = '';
    tmLabels.value = '';
    tmStart.value = '';
    tmDue.value = '';
    tmBranch.value = '';
    tmError.textContent = '';
    taskModal.classList.remove('hidden');
    taskModalBackdrop.classList.remove('hidden');
    tmTitle.focus();
  }

  function closeTaskModal() {
    taskModal.classList.add('hidden');
    taskModalBackdrop.classList.add('hidden');
  }

  async function createTask() {
    tmError.textContent = '';
    const title = tmTitle.value.trim();
    if (!title) {
      tmError.textContent = '标题不能为空';
      tmTitle.focus();
      return;
    }
    tmCreate.disabled = true;
    try {
      await api('/api/taskboard/tasks', jsonRequest('POST', {
        projectId: state.projectId,
        title: title,
        description: tmDescription.value,
        status: tmStatus.value,
        priority: tmPriority.value,
        labels: splitLabels(tmLabels.value),
        assignee: tmAssignee.value.trim(),
        startDate: tmStart.value,
        dueDate: tmDue.value,
        branch: tmBranch.value.trim(),
      }));
      closeTaskModal();
      state.query = '';
      state.priority = '';
      state.assignee = '';
      boardSearch.value = '';
      boardPriority.value = '';
      boardAssignee.value = '';
      await loadTasks();
    } catch (err) {
      if (handleAuth(err)) return;
      tmError.textContent = err.message;
    } finally {
      tmCreate.disabled = false;
    }
  }

  // ---------- task detail ----------

  async function openTask(id) {
    try {
      await loadTaskDetail(id);
      drawer.classList.remove('hidden');
      drawerBackdrop.classList.remove('hidden');
    } catch (err) {
      if (!handleAuth(err)) setBoardError(err.message);
    }
  }

  async function loadTaskDetail(id) {
    const task = await api('/api/taskboard/tasks/' + encodeURIComponent(id));
    const projectTasks = (await api('/api/taskboard/tasks?project=' + encodeURIComponent(task.projectId))) || [];
    state.currentTask = task;
    state.projectTasks = projectTasks;
    fillDetail();
    renderActivities();
  }

  function fillDetail() {
    const task = state.currentTask;
    if (!task) return;
    tdIdentifier.textContent = task.identifier;
    tdTitle.textContent = task.title;
    tdTitleInput.value = task.title;
    tdStatus.value = task.status;
    tdPriority.value = task.priority;
    tdAssignee.value = task.assignee || '';
    tdStart.value = task.startDate || '';
    tdDue.value = task.dueDate || '';
    tdBranch.value = task.branch || '';
    tdLabels.value = Array.isArray(task.labels) ? task.labels.join(', ') : '';
    tdDescription.value = task.description || '';
    setMarkdown(tdDescriptionPreview, task.description || '');
    tdStatusNote.textContent = '';

    tdParent.textContent = '';
    const none = make('option', '', '无');
    none.value = '';
    tdParent.appendChild(none);
    tdBlockers.textContent = '';
    for (const candidate of state.projectTasks) {
      if (candidate.id === task.id) continue;
      const label = candidate.identifier + ' ' + candidate.title;
      const parentOption = make('option', '', label);
      parentOption.value = candidate.id;
      tdParent.appendChild(parentOption);
      const blockerOption = make('option', '', label);
      blockerOption.value = candidate.id;
      tdBlockers.appendChild(blockerOption);
    }
    tdParent.value = task.parentId || '';
    const blocked = new Set(Array.isArray(task.blockedBy) ? task.blockedBy : []);
    for (const option of tdBlockers.options) {
      option.selected = blocked.has(option.value);
    }

    tdOpenSession.textContent = task.sessionId ? '在会话中打开' : '新建会话并打开';
    tdOpenSession.title = task.sessionId
      ? '聚焦任务绑定的会话'
      : '在项目工作目录新建会话并绑定到任务';
  }

  function renderActivities() {
    tdActivities.textContent = '';
    const task = state.currentTask;
    if (!task) return;
    const activities = Array.isArray(task.activities) ? task.activities : [];
    if (!activities.length) {
      tdActivities.appendChild(make('p', 'group-empty', '还没有活动。'));
      return;
    }
    for (const activity of activities) {
      if (activity.kind === 'comment') {
        const card = make('div', 'activity-comment');
        const head = make('div', 'activity-comment-head');
        const a = avatarFor(activity.actor || '我');
        const avatar = make('span', 'card-avatar', a.letter);
        avatar.style.background = a.color;
        head.appendChild(avatar);
        head.appendChild(make('span', 'activity-actor', activity.actor || '我'));
        head.appendChild(make('span', 'activity-time', relativeTime(activity.createdAt)));
        card.appendChild(head);
        const body = make('div', 'md-preview activity-body');
        body.innerHTML = renderMarkdown(activity.body);
        card.appendChild(body);
        tdActivities.appendChild(card);
      } else {
        const row = make('div', 'activity-row');
        row.appendChild(make('span', 'activity-dot'));
        const text = make('span', 'activity-text', activityText(activity));
        row.appendChild(text);
        row.appendChild(make('span', 'activity-time', relativeTime(activity.createdAt)));
        tdActivities.appendChild(row);
      }
    }
    tdActivities.scrollTop = tdActivities.scrollHeight;
  }

  function activityText(activity) {
    switch (activity.kind) {
      case 'created':
        return '创建了任务';
      case 'status':
        return '将状态从「' + statusLabel(activity.fromValue) + '」改为「' + statusLabel(activity.toValue) + '」';
      case 'priority':
        return '将优先级从「' + priorityLabel(activity.fromValue) + '」改为「' + priorityLabel(activity.toValue) + '」';
      case 'assignee':
        return '将负责人从「' + (activity.fromValue || '无') + '」改为「' + (activity.toValue || '无') + '」';
      case 'session':
        return '绑定会话「' + (activity.body || activity.toValue) + '」';
      default:
        return activity.body || activity.kind;
    }
  }

  async function saveDetail() {
    const task = state.currentTask;
    if (!task) return;
    tdStatusNote.textContent = '保存中…';
    tdSave.disabled = true;
    try {
      const updated = await api('/api/taskboard/tasks/' + encodeURIComponent(task.id), jsonRequest('PATCH', {
        version: task.version,
        title: tdTitleInput.value.trim(),
        description: tdDescription.value,
        status: tdStatus.value,
        priority: tdPriority.value,
        assignee: tdAssignee.value.trim(),
        startDate: tdStart.value,
        dueDate: tdDue.value,
        parentId: tdParent.value,
        branch: tdBranch.value.trim(),
        labels: splitLabels(tdLabels.value),
        blockedBy: Array.from(tdBlockers.selectedOptions).map((o) => o.value),
      }));
      state.currentTask = updated;
      replaceTask(updated);
      fillDetail();
      renderActivities();
      renderAll();
      tdStatusNote.textContent = '已保存';
    } catch (err) {
      if (handleAuth(err)) return;
      if (err.status === 409) {
        tdStatusNote.textContent = '任务已被其他窗口修改，已刷新。';
        await loadTaskDetail(task.id);
        await loadTasks();
      } else {
        tdStatusNote.textContent = err.message;
      }
    } finally {
      tdSave.disabled = false;
    }
  }

  async function addComment() {
    const task = state.currentTask;
    if (!task) return;
    const body = tdComment.value.trim();
    if (!body) return;
    tdComment.disabled = true;
    try {
      const activity = await api('/api/taskboard/tasks/' + encodeURIComponent(task.id) + '/comments',
        jsonRequest('POST', { body }));
      task.activities = Array.isArray(task.activities) ? task.activities : [];
      task.activities.push(activity);
      task.commentCount = (task.commentCount || 0) + 1;
      replaceTask(task);
      tdComment.value = '';
      renderActivities();
      renderAll();
    } catch (err) {
      if (handleAuth(err)) return;
      tdStatusNote.textContent = err.message;
    } finally {
      tdComment.disabled = false;
    }
  }

  async function deleteTask() {
    const task = state.currentTask;
    if (!task) return;
    if (!window.confirm('删除任务「' + task.identifier + ' ' + task.title + '」？活动记录也会删除，不能撤销。')) return;
    tdDelete.disabled = true;
    try {
      await api('/api/taskboard/tasks/' + encodeURIComponent(task.id), { method: 'DELETE' });
      closeDrawer();
      state.currentTask = null;
      await loadTasks();
    } catch (err) {
      if (handleAuth(err)) return;
      tdStatusNote.textContent = err.message;
    } finally {
      tdDelete.disabled = false;
    }
  }

  async function openTaskSession() {
    const task = state.currentTask;
    if (!task) return;
    tdOpenSession.disabled = true;
    tdStatusNote.textContent = '正在打开…';
    try {
      const result = await api('/api/taskboard/tasks/' + encodeURIComponent(task.id) + '/open-session', { method: 'POST' });
      state.currentTask = result.task;
      replaceTask(result.task);
      renderAll();
      closeDrawer();
      if (callbacks.onOpenSession) callbacks.onOpenSession(result);
    } catch (err) {
      if (handleAuth(err)) return;
      tdStatusNote.textContent = err.message;
    } finally {
      tdOpenSession.disabled = false;
    }
  }

  function closeDrawer() {
    drawer.classList.add('hidden');
    drawerBackdrop.classList.add('hidden');
  }

  // ---------- project docs ----------

  function openDocs() {
    const project = currentProject();
    if (!project) return;
    state.docsProjectId = project.id;
    docsTitle.textContent = project.name + ' · 项目文档';
    docsText.value = project.readme || '';
    docsError.textContent = '';
    setMarkdown(docsPreview, docsText.value);
    docsModal.classList.remove('hidden');
    docsModalBackdrop.classList.remove('hidden');
    docsText.focus();
  }

  function closeDocs() {
    docsModal.classList.add('hidden');
    docsModalBackdrop.classList.add('hidden');
    state.docsProjectId = '';
  }

  async function saveDocs() {
    if (!state.docsProjectId) return;
    docsError.textContent = '';
    docsSave.disabled = true;
    try {
      const project = await api('/api/taskboard/projects/' + encodeURIComponent(state.docsProjectId),
        jsonRequest('PATCH', { readme: docsText.value }));
      const index = state.projects.findIndex((p) => p.id === project.id);
      if (index >= 0) state.projects[index] = project;
      docsError.textContent = '已保存';
      setMarkdown(docsPreview, docsText.value);
    } catch (err) {
      if (handleAuth(err)) return;
      docsError.textContent = err.message;
    } finally {
      docsSave.disabled = false;
    }
  }

  // ---------- public surface ----------

  async function show() {
    try {
      await loadProjects();
      renderProject();
      if (!state.projects.length) {
        state.tasks = [];
        renderAll();
        return;
      }
      await loadTasks();
    } catch (err) {
      if (!handleAuth(err)) setBoardError(err.message);
    }
  }

  function hide() {
    closeProjectMenu();
    closeDrawer();
    closeTaskModal();
    closeProjectModal();
    closeDocs();
  }

  window.Taskboard = {
    init,
    show,
    hide,
    refresh: loadTasks,
  };
})();
