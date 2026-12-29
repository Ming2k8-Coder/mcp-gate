// --- Swarm Tab (Worker Pool + Board Queue + Filters + Add Task + Toasts/Notifications) ---
(function initSwarmTab() {
  const adminMeta = document.querySelector('meta[name="swarm-gate-admin"]');
  const adminToken = adminMeta ? adminMeta.getAttribute('content') || '' : '';
  const headers = { 'Content-Type': 'application/json', 'X-Swarm-Gate-Admin': adminToken };
  const NOTIFY_STORAGE_KEY = 'mcp-gate:desktop-notify';
  const NOTIFY_TAGS = new Set(['done', 'fail', 'failed', 'wait', 'reap']);

  const esc = (s) => String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'
  }[c]));

  let statusFilter = 'all';
  let areaFilter = 'all';
  let lastTasks = [];
  let lastWorkers = [];
  let lastEventKey = '';
  let eventsInitialized = false;
  let desktopNotify = false;

  try {
    desktopNotify = localStorage.getItem(NOTIFY_STORAGE_KEY) === '1';
  } catch (_) {}

  function ensureToastWrap() {
    let wrap = document.getElementById('swToastWrap');
    if (!wrap) {
      wrap = document.createElement('div');
      wrap.id = 'swToastWrap';
      wrap.className = 'sw-toast-wrap';
      wrap.setAttribute('aria-live', 'polite');
      document.body.appendChild(wrap);
    }
    return wrap;
  }

  function showToast(title, body, variant) {
    const wrap = ensureToastWrap();
    const el = document.createElement('div');
    el.className = 'sw-toast' + (variant ? ' sw-toast-' + variant : '');
    el.innerHTML = `<div class="sw-toast-title">${esc(title)}</div>${body ? `<div class="sw-toast-body">${esc(body)}</div>` : ''}`;
    wrap.appendChild(el);
    setTimeout(() => {
      el.classList.add('sw-toast-out');
      setTimeout(() => el.remove(), 260);
    }, 4200);

    if (desktopNotify && typeof Notification !== 'undefined' && Notification.permission === 'granted') {
      try {
        new Notification(title, { body: body || '' });
      } catch (_) {}
    }
  }

  function syncNotifyBtn() {
    const btn = document.getElementById('swarmNotifyBtn');
    if (!btn) return;
    btn.textContent = desktopNotify ? 'Notify: ON' : 'Notify: OFF';
    btn.classList.toggle('primary', desktopNotify);
  }

  async function swarmAction(target, payload, toastMsg) {
    try {
      const res = await fetch('/api/swarm/action', {
        method: 'POST',
        headers,
        body: JSON.stringify({ target, payload }),
      });
      if (toastMsg) {
        showToast(res.ok ? 'Board updated' : 'Action failed', toastMsg, res.ok ? 'ok' : 'err');
      }
      await loadSwarm();
    } catch (err) {
      showToast('Network error', String(err), 'err');
    }
  }

  function renderFilterCounts(tasks) {
    const counts = { all: tasks.length, pending: 0, claimed: 0, done: 0, failed: 0 };
    tasks.forEach((t) => {
      if (t.status in counts) counts[t.status] += 1;
    });
    document.querySelectorAll('#swStatusFilters button[data-sw-status]').forEach((btn) => {
      const st = btn.getAttribute('data-sw-status');
      const label = st.charAt(0).toUpperCase() + st.slice(1);
      btn.textContent = `${label} (${counts[st] || 0})`;
      btn.classList.toggle('active', statusFilter === st);
    });
  }

  function renderBoardTable() {
    const boardBody = document.getElementById('swBoardBody');
    if (!boardBody) return;
    renderFilterCounts(lastTasks);

    const filtered = lastTasks.filter((t) => {
      if (statusFilter !== 'all' && t.status !== statusFilter) return false;
      if (areaFilter !== 'all' && t.area !== areaFilter) return false;
      return true;
    });

    const pill = document.getElementById('swBoardPill');
    if (pill) {
      pill.textContent = filtered.length === lastTasks.length
        ? `${lastTasks.length} tasks`
        : `${filtered.length} / ${lastTasks.length} tasks`;
    }

    if (!filtered.length) {
      boardBody.innerHTML = '<tr><td colspan="7" class="muted">No matching tasks.</td></tr>';
      return;
    }

    boardBody.innerHTML = filtered.map((t) => {
      const actions = [];
      if (t.status === 'pending') {
        actions.push(`<button type="button" data-board-act="assign" data-task="${esc(t.task)}">Assign</button>`);
      } else if (t.status === 'claimed' || t.status === 'failed') {
        actions.push(`<button type="button" data-board-act="unassign" data-task="${esc(t.task)}" data-agent="${esc(t.agent || '')}">Requeue</button>`);
      }
      if (t.status === 'claimed') {
        actions.push(`<button type="button" data-board-act="done" data-task="${esc(t.task)}" data-agent="${esc(t.agent || '')}">Done</button>`);
      }
      return `<tr>
        <td><code>${esc(t.task)}</code>${t.note ? `<div class="muted sw-note">${esc(t.note)}</div>` : ''}</td>
        <td><span class="pill">${esc(t.area || '-')}</span></td>
        <td><span class="sw-badge sw-badge-${esc(t.status)}">${esc(t.status)}</span></td>
        <td>${esc(t.agent || '-')}</td>
        <td><code>${esc(t.branch || '-')}</code></td>
        <td>${t.priority || 0}</td>
        <td><div class="sw-actions">${actions.join('')}</div></td>
      </tr>`;
    }).join('');

    boardBody.querySelectorAll('button[data-board-act]').forEach((btn) => {
      btn.addEventListener('click', () => {
        const act = btn.getAttribute('data-board-act');
        const task = btn.getAttribute('data-task');
        const agent = btn.getAttribute('data-agent') || 'dashboard';
        if (act === 'assign') {
          const defaultWorker = lastWorkers[0]?.id || 'fe-1';
          const who = window.prompt(`Assign "${task}" to agent ID:`, defaultWorker);
          if (!who || !who.trim()) return;
          const row = lastTasks.find((r) => r.task === task);
          swarmAction('board', {
            action: 'enqueue',
            task,
            area: row?.area || 'ui',
            branch: row?.branch || '',
            note: row?.note || '',
            priority: row?.priority || 50,
            agent: who.trim(),
          }, `Assigned ${task} -> ${who.trim()}`);
        } else if (act === 'unassign') {
          swarmAction('board', {
            action: 'fail',
            task,
            agent,
            requeue: true,
            note: 'Requeued from dashboard',
          }, `Requeued ${task}`);
        } else if (act === 'done') {
          swarmAction('board', {
            action: 'done',
            task,
            agent,
            note: 'Marked done from dashboard',
          }, `Completed ${task}`);
        }
      });
    });
  }

  function handleBoardEvents(events) {
    if (!events.length) return;
    const last = events[events.length - 1];
    const newestKey = `${last.ts}|${last.agent}|${last.tag}|${last.msg}`;
    if (!eventsInitialized) {
      lastEventKey = newestKey;
      eventsInitialized = true;
      return;
    }
    if (newestKey === lastEventKey) return;

    const unseen = [];
    for (let i = events.length - 1; i >= 0; i -= 1) {
      const ev = events[i];
      const key = `${ev.ts}|${ev.agent}|${ev.tag}|${ev.msg}`;
      if (key === lastEventKey) break;
      unseen.push(ev);
    }
    lastEventKey = newestKey;

    unseen.reverse().forEach((ev) => {
      const tag = String(ev.tag || '').toLowerCase();
      if (!NOTIFY_TAGS.has(tag)) return;
      const variant = tag === 'fail' || tag === 'failed' ? 'err' : tag === 'done' ? 'ok' : 'warn';
      showToast(`[${tag.toUpperCase()}] ${ev.agent || 'board'}`, ev.msg || '', variant);
    });
  }

  async function loadSwarm() {
    if (!document.getElementById('tab-swarm')) return;
    try {
      const res = await fetch('/api/swarm', { headers: { 'X-Swarm-Gate-Admin': adminToken } });
      if (!res.ok) return;
      const data = await res.json();
      const board = data.board || {};
      const counts = board.counts || {};
      const tasks = Array.isArray(board.tasks) ? board.tasks : [];
      const events = Array.isArray(board.events) ? board.events : [];
      const worker = data.worker || {};
      const workers = Array.isArray(worker.workers) ? worker.workers : [];

      lastTasks = tasks;
      lastWorkers = workers;

      const setTxt = (id, v) => { const el = document.getElementById(id); if (el) el.textContent = String(v); };
      setTxt('swPending', counts.pending || 0);
      setTxt('swClaimed', counts.claimed || 0);
      setTxt('swDone', counts.done || 0);
      setTxt('swFailed', counts.failed || 0);
      setTxt('swWorkers', workers.length);
      setTxt('swCalls', worker.totalCalls || 0);
      setTxt('navSwarmBadge', (counts.pending || 0) + (counts.claimed || 0));
      setTxt('swPoolPill', workers.length + ' workers');
      const toolsEl = document.getElementById('stTools');
      setTxt('swHubSub', (toolsEl ? toolsEl.textContent : '0') + ' tools');

      const tNodes = document.getElementById('swTaskNodes');
      if (tNodes) {
        tNodes.innerHTML = tasks.length
          ? tasks.slice(0, 8).map((t) => `<div class="swarm-node swarm-status-${esc(t.status)}"><div class="swarm-node-title">${esc(t.task)}</div><div class="swarm-node-sub">${esc(t.area)} · ${esc(t.status)}${t.agent ? ' · ' + esc(t.agent) : ''}</div></div>`).join('')
          : '<div class="swarm-node muted">Queue empty</div>';
      }

      const poolBody = document.getElementById('swPoolBody');
      if (poolBody) {
        poolBody.innerHTML = workers.length
          ? workers.map((w) => `<tr>
              <td><code>${esc(w.id)}</code></td>
              <td>${esc(w.role)}</td>
              <td>${esc(w.status)}</td>
              <td>${esc(w.currentTask || '-')}</td>
              <td>${w.calls || 0} / ${w.errors || 0}</td>
              <td><div class="sw-actions">
                <button type="button" data-sw-act="cooldown" data-sw-id="${esc(w.id)}">Cooldown</button>
                <button type="button" data-sw-act="pause" data-sw-id="${esc(w.id)}">Pause</button>
                <button type="button" data-sw-act="resume" data-sw-id="${esc(w.id)}">Resume</button>
              </div></td>
            </tr>`).join('')
          : '<tr><td colspan="6" class="muted">No workers registered.</td></tr>';
        poolBody.querySelectorAll('button[data-sw-act]').forEach((btn) => {
          btn.addEventListener('click', () => {
            const act = btn.getAttribute('data-sw-act');
            const id = btn.getAttribute('data-sw-id');
            const payload = { action: act, worker: id };
            if (act === 'cooldown') payload.cooldown_min = 30;
            swarmAction('worker_pool', payload, `Worker ${id}: ${act}`);
          });
        });
      }

      renderBoardTable();
      handleBoardEvents(events);
    } catch (_) {}
  }

  document.querySelectorAll('#swStatusFilters button[data-sw-status]').forEach((btn) => {
    btn.addEventListener('click', () => {
      statusFilter = btn.getAttribute('data-sw-status') || 'all';
      renderBoardTable();
    });
  });

  const areaSel = document.getElementById('swAreaFilter');
  if (areaSel) {
    areaSel.addEventListener('change', () => {
      areaFilter = areaSel.value || 'all';
      renderBoardTable();
    });
  }

  const addBtn = document.getElementById('swAddTaskBtn');
  if (addBtn) {
    addBtn.addEventListener('click', () => {
      const task = (document.getElementById('swNewTaskInput')?.value || '').trim();
      if (!task) {
        showToast('Missing task ID', 'Enter a task ID before adding.', 'warn');
        return;
      }
      const area = (document.getElementById('swNewAreaInput')?.value || 'ui').trim();
      const branch = (document.getElementById('swNewBranchInput')?.value || '').trim();
      const prioRaw = parseInt(document.getElementById('swNewPrioInput')?.value || '50', 10);
      const note = (document.getElementById('swNewNoteInput')?.value || '').trim();
      swarmAction('board', {
        action: 'enqueue',
        task,
        area,
        branch,
        priority: Number.isFinite(prioRaw) ? prioRaw : 50,
        note,
      }, `Added ${task} (${area})`);
      ['swNewTaskInput', 'swNewBranchInput', 'swNewNoteInput'].forEach((id) => {
        const el = document.getElementById(id);
        if (el) el.value = '';
      });
    });
  }

  const clearDoneBtn = document.getElementById('swClearDoneBtn');
  if (clearDoneBtn) {
    clearDoneBtn.addEventListener('click', () => {
      swarmAction('board', { action: 'archive', keep: 0 }, 'Archived done tasks');
    });
  }

  const refreshBtn = document.getElementById('swarmRefreshBtn');
  if (refreshBtn) refreshBtn.addEventListener('click', loadSwarm);
  const reapBtn = document.getElementById('swarmReapBtn');
  if (reapBtn) reapBtn.addEventListener('click', () => swarmAction('board', { action: 'reap' }, 'Reaped stale locks'));

  const notifyBtn = document.getElementById('swarmNotifyBtn');
  if (notifyBtn) {
    notifyBtn.addEventListener('click', async () => {
      if (!desktopNotify && typeof Notification !== 'undefined' && Notification.permission === 'default') {
        try { await Notification.requestPermission(); } catch (_) {}
      }
      desktopNotify = !desktopNotify;
      try { localStorage.setItem(NOTIFY_STORAGE_KEY, desktopNotify ? '1' : '0'); } catch (_) {}
      syncNotifyBtn();
      showToast('Notifications', desktopNotify ? 'Enabled for done/fail/wait/reap' : 'Desktop alerts muted', 'ok');
    });
  }
  syncNotifyBtn();


  async function loadGeminiPool() {
    const body = document.getElementById('swAccPoolBody');
    const pill = document.getElementById('swAccPill');
    if (!body) return;
    try {
      const r = await fetch('/api/gemini/pool', { cache: 'no-store' });
      const d = await r.json();
      const list = Array.isArray(d.profiles) ? d.profiles : [];
      if (pill) pill.textContent = `${list.length} profiles`;
      if (!list.length) {
        body.innerHTML = '<tr><td colspan="5" class="muted">No cookie profiles found in ~/.config/swarm-gate/cookies/.</td></tr>';
        return;
      }
      body.innerHTML = list.map((p) => {
        const badge = p.ok ? '<span class="pill ok">OK</span>' : '<span class="pill warn">CHECK</span>';
        const issues = []
          .concat(p.worldReadable ? ['world-readable'] : [])
          .concat((p.missing || []).map((m) => `missing:${m}`))
          .concat((p.expired || []).map((m) => `expired:${m}`))
          .concat(p.warnings || []);
        return `<tr><td><strong>${esc(p.endpointId)}</strong></td><td>${esc(p.mode || '-')}</td><td>${esc(p.cookieCount ?? 0)}</td><td>${badge}</td><td class="muted">${esc(issues.join(', ') || '-')}</td></tr>`;
      }).join('');
    } catch (err) {
      body.innerHTML = `<tr><td colspan="5" class="muted">Pool check failed: ${esc(err.message)}</td></tr>`;
    }
  }

  const ROLE_TPL = {
    leader: 'You are leader on swarm-gate. Check board(health/status), resolve blockers, verify PRs.',
    fe: 'You are fe-1 (ui). Call board(next) for ui tasks, use git_worktree, verify checks, open PR, call board(done).',
    be: 'You are be-1 (go/rust). Call board(next) for backend tasks, use git_worktree, run vet/tests, call board(done).',
    qa: 'You are qa-1 (qa/ci). Check failing CI/review findings, fix narrowly, report in #ci.',
    rev: 'You are rev-1 (read-only). Audit PR diffs against repo standards and post concise checklist in #ci.',
    ops: 'You are ops-1 (ops). Run board(health/reap), check disk headroom, clean orphan worktrees.',
  };

  const accRefreshBtn = document.getElementById('swAccRefreshBtn');
  if (accRefreshBtn) accRefreshBtn.addEventListener('click', loadGeminiPool);

  const roleBtn = document.getElementById('gemRoleTemplateBtn');
  if (roleBtn) {
    roleBtn.addEventListener('click', () => {
      const role = document.getElementById('gemRoleSelect')?.value || 'fe';
      const inp = document.getElementById('gemPromptInput');
      if (inp) inp.value = ROLE_TPL[role] || ROLE_TPL.fe;
    });
  }

  const bcastBtn = document.getElementById('gemBroadcastBtn');
  if (bcastBtn) {
    bcastBtn.addEventListener('click', async () => {
      const out = document.getElementById('gemSendOut');
      const rawAgents = (document.getElementById('gemBroadcastAgents')?.value || '').trim();
      const prompt = (document.getElementById('gemPromptInput')?.value || '').trim();
      const agents = rawAgents.split(',').map((s) => s.trim()).filter(Boolean);
      if (!agents.length || !prompt) {
        if (out) out.textContent = 'Enter comma-separated agents and a prompt first.';
        return;
      }
      if (out) out.textContent = `Broadcasting to ${agents.join(', ')}...`;
      try {
        const r = await fetch('/api/gemini/broadcast', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ agents, prompt, concurrency: 3, timeoutSec: 20 }),
        });
        const d = await r.json();
        const res = Array.isArray(d.results) ? d.results : [];
        const okN = res.filter((x) => x.ok).length;
        if (out) out.textContent = `Broadcast done: ${okN}/${res.length} OK`;
      } catch (err) {
        if (out) out.textContent = 'Broadcast error: ' + err.message;
      }
    });
  }

  loadGeminiPool();

  loadSwarm();
  setInterval(() => {
    const panel = document.getElementById('tab-swarm');
    if (panel && panel.classList.contains('active')) loadSwarm();
  }, 5000);
})();
