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

  const REFILL_RING_R = 9;
  const REFILL_RING_C = 2 * Math.PI * REFILL_RING_R;

  function parseResetMs(val) {
    if (!val) return 0;
    if (typeof val === 'number') return val > 1e12 ? val : val * 1000;
    const ms = Date.parse(String(val));
    return Number.isFinite(ms) ? ms : 0;
  }

  function formatRefillCountdown(resetAtMs, nowMs) {
    if (!resetAtMs) return '';
    const remSec = Math.max(0, Math.ceil((resetAtMs - (nowMs || Date.now())) / 1000));
    if (remSec <= 0) return 'ready';
    const h = Math.floor(remSec / 3600);
    const m = Math.floor((remSec % 3600) / 60);
    const s = remSec % 60;
    if (h > 0) return `${h}h ${String(m).padStart(2, '0')}m`;
    if (m > 0) return `${m}m ${String(s).padStart(2, '0')}s`;
    return `${s}s`;
  }

  function renderRefillRing(percent, resetAtRaw, nowMs) {
    const resetAtMs = parseResetMs(resetAtRaw);
    const hasPct = typeof percent === 'number' && Number.isFinite(percent);
    if (!hasPct && !resetAtMs) return '';
    const clampedPct = hasPct ? Math.max(0, Math.min(100, percent)) : (resetAtMs > (nowMs || Date.now()) ? 0 : 100);
    const offset = REFILL_RING_C * (1 - clampedPct / 100);
    const cls = clampedPct <= 15 ? 'refill-ring-low' : clampedPct <= 45 ? 'refill-ring-warn' : '';
    const label = resetAtMs ? formatRefillCountdown(resetAtMs, nowMs) : `${Math.round(clampedPct)}%`;
    const title = resetAtMs ? `VxUbXb refill in ${label} (${Math.round(clampedPct)}%)` : `Quota remaining: ${Math.round(clampedPct)}%`;
    const dataAttr = resetAtMs ? ` data-reset-at="${resetAtMs}"` : '';
    return `<span class="refill-ring ${cls}"${dataAttr} title="${esc(title)}"><svg class="refill-ring-svg" viewBox="0 0 24 24" aria-hidden="true"><circle class="refill-ring-track" cx="12" cy="12" r="${REFILL_RING_R}"/><circle class="refill-ring-fill" cx="12" cy="12" r="${REFILL_RING_R}" stroke-dasharray="${REFILL_RING_C.toFixed(2)}" stroke-dashoffset="${offset.toFixed(2)}"/></svg><span class="refill-ring-label">${esc(label)}</span></span>`;
  }

  setInterval(() => {
    if (!document.getElementById('tab-swarm')) return;
    const rings = document.querySelectorAll('.refill-ring[data-reset-at]');
    if (!rings.length) return;
    const nowMs = Date.now();
    rings.forEach((el) => {
      const resetAtMs = Number(el.getAttribute('data-reset-at')) || 0;
      const lbl = el.querySelector('.refill-ring-label');
      if (lbl && resetAtMs) lbl.textContent = formatRefillCountdown(resetAtMs, nowMs);
    });
  }, 1000);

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
      wrap.setAttribute('role', 'region');
      wrap.setAttribute('aria-label', 'Notifications');
      wrap.setAttribute('aria-live', 'polite');
      document.body.appendChild(wrap);
    }
    return wrap;
  }

  function showToast(title, body, variant) {
    const wrap = ensureToastWrap();
    const el = document.createElement('div');
    el.className = 'sw-toast' + (variant ? ' sw-toast-' + variant : '');
    el.innerHTML = `<div class="sw-toast-head"><div class="sw-toast-title">${esc(title)}</div><button type="button" class="sw-toast-close" aria-label="Dismiss notification">×</button></div>${body ? `<div class="sw-toast-body">${esc(body)}</div>` : ''}`;
    wrap.appendChild(el);

    let timer = null;
    const dismiss = () => {
      if (timer) { clearTimeout(timer); timer = null; }
      el.classList.add('sw-toast-out');
      setTimeout(() => el.remove(), 220);
    };
    const schedule = () => {
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => {
        if (el.matches(':hover') || el.contains(document.activeElement)) {
          schedule();
          return;
        }
        dismiss();
      }, 4200);
    };
    el.querySelector('.sw-toast-close')?.addEventListener('click', dismiss);
    el.addEventListener('pointerenter', () => { if (timer) { clearTimeout(timer); timer = null; } });
    el.addEventListener('pointerleave', schedule);
    el.addEventListener('focusin', () => { if (timer) { clearTimeout(timer); timer = null; } });
    el.addEventListener('focusout', schedule);
    schedule();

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
      let errMsg = '';
      if (!res.ok) {
        try {
          const d = await res.json();
          errMsg = d.error || `HTTP ${res.status}`;
        } catch (_) {
          errMsg = `HTTP ${res.status}`;
        }
      }
      if (!res.ok) {
        showToast('Action failed', errMsg || toastMsg || 'Request rejected', 'err');
      } else if (toastMsg) {
        showToast('Board updated', toastMsg, 'ok');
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
            action: 'claim',
            task,
            agent: who.trim(),
            note: row?.note || 'Assigned from dashboard',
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
        const nowMs = Date.now();
        tNodes.innerHTML = tasks.length
          ? tasks.slice(0, 8).map((t) => {
              const workerMatch = t.agent ? workers.find((w) => w.id === t.agent) : null;
              const ring = renderRefillRing(
                workerMatch && typeof workerMatch.remainingPct === 'number' ? workerMatch.remainingPct : undefined,
                t.resetAt || t.quotaResetAt || (workerMatch && (workerMatch.resetAt || workerMatch.cooldownUntil)),
                nowMs
              );
              return `<div class="swarm-node swarm-status-${esc(t.status)}"><div class="swarm-node-title">${esc(t.task)} ${ring}</div><div class="swarm-node-sub">${esc(t.area)} · ${esc(t.status)}${t.agent ? ' · ' + esc(t.agent) : ''}</div></div>`;
            }).join('')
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
      renderTaskDAG();
      renderApprovalInbox();
      renderDlqInspector();
      renderWorkerGantt();
      handleBoardEvents(events);
    } catch (_) {}
  }

  function renderWorkerGantt() {
    const view = document.getElementById('swGanttView');
    const pill = document.getElementById('swGanttPill');
    if (!view) return;
    const assigned = lastTasks.filter((t) => t.agent);
    const byAgent = new Map();
    assigned.forEach((t) => {
      if (!byAgent.has(t.agent)) byAgent.set(t.agent, []);
      byAgent.get(t.agent).push(t);
    });
    if (pill) pill.textContent = `${byAgent.size} lanes`;
    if (!byAgent.size) {
      view.innerHTML = '<div class="muted" style="font-size:12px">No active worker timelines yet.</div>';
      return;
    }
    const entries = Array.from(byAgent.entries()).slice(0, 10);
    view.innerHTML = entries.map(([agent, tasks]) => {
      const n = Math.max(1, tasks.length);
      const bars = tasks.slice(0, 8).map((t, idx) => {
        const left = (idx / n) * 100;
        const width = Math.max(8, (1 / n) * 100 - 1);
        return `<span class="gantt-bar gantt-bar-${esc(t.status)}" style="left:${left.toFixed(1)}%;width:${width.toFixed(1)}%" title="${esc(t.task)} [${esc(t.status)}]"></span>`;
      }).join('');
      return `<div class="gantt-row"><div class="gantt-label">${esc(agent)}</div><div class="gantt-track">${bars}</div></div>`;
    }).join('');
  }

  function renderTaskDAG() {
    const view = document.getElementById('swDagView');
    const pill = document.getElementById('swDagPill');
    const detail = document.getElementById('swDagDetail');
    if (pill) pill.textContent = `${lastTasks.length} nodes`;
    if (!view) return;
    const cols = [
      { key: 'pending', label: 'Pending', items: lastTasks.filter((t) => t.status === 'pending') },
      { key: 'claimed', label: 'In Progress', items: lastTasks.filter((t) => t.status === 'claimed') },
      { key: 'done', label: 'Done / Failed', items: lastTasks.filter((t) => t.status === 'done' || t.status === 'failed') },
    ];
    view.innerHTML = cols.map((c) => {
      const nodes = c.items.length
        ? c.items.slice(0, 8).map((t) => `<button type="button" class="dag-node dag-${esc(t.status)}" data-dag-task="${esc(t.task)}"><strong>${esc(t.task)}</strong><div class="dag-node-meta">${esc(t.area || '-')} · ${esc(t.agent || 'unassigned')}</div></button>`).join('')
        : '<div class="muted" style="font-size:11px">None</div>';
      return `<div class="dag-col"><div class="dag-col-title">${esc(c.label)} (${c.items.length})</div>${nodes}</div>`;
    }).join('');
    view.querySelectorAll('button[data-dag-task]').forEach((btn) => {
      btn.addEventListener('click', () => {
        const id = btn.getAttribute('data-dag-task');
        const t = lastTasks.find((row) => row.task === id);
        if (!detail || !t) return;
        const deps = Array.isArray(t.dependsOn) && t.dependsOn.length ? t.dependsOn.join(', ') : 'none';
        detail.textContent = `${t.task} [${t.status}] · branch=${t.branch || '-'} · agent=${t.agent || '-'} · deps=${deps}${t.note ? ' · ' + t.note : ''}`;
      });
    });
  }

  async function renderApprovalInbox() {
    const body = document.getElementById('swApprovalBody');
    const pill = document.getElementById('swApprovalPill');
    if (!body && !pill) return;
    try {
      const r = await fetch('/api/approvals', { cache: 'no-store', headers: { 'X-Swarm-Gate-Admin': adminToken } });
      if (!r.ok) return;
      const d = await r.json();
      const all = Array.isArray(d.approvals) ? d.approvals : [];
      const pendingItems = all.filter((a) => a.status === 'pending');
      if (pill) pill.textContent = `${pendingItems.length} pending`;
      if (!body) return;
      if (!pendingItems.length) {
        body.innerHTML = '<tr><td colspan="5" class="muted">No pending approvals.</td></tr>';
        return;
      }
      body.innerHTML = pendingItems.map((a) => `<tr>
        <td><code>${esc(a.id)}</code></td>
        <td><span class="pill">${esc(a.action || 'action')}</span></td>
        <td>${esc(a.agent || 'unassigned')}</td>
        <td class="muted">${esc(a.reason || 'awaiting approval')}</td>
        <td><div class="sw-actions">
          <button type="button" data-appr-act="approve" data-id="${esc(a.id)}">Approve</button>
          <button type="button" data-appr-act="reject" data-id="${esc(a.id)}">Deny</button>
        </div></td>
      </tr>`).join('');
      body.querySelectorAll('button[data-appr-act]').forEach((btn) => {
        btn.addEventListener('click', async () => {
          const approve = btn.getAttribute('data-appr-act') === 'approve';
          const id = btn.getAttribute('data-id');
          btn.disabled = true;
          try {
            await fetch('/api/approvals/decide', {
              method: 'POST',
              headers,
              body: JSON.stringify({ id, approve, by: 'dashboard' }),
            });
            showToast('Approval updated', `${approve ? 'Approved' : 'Denied'} ${id}`, approve ? 'ok' : 'warn');
            renderApprovalInbox();
          } catch (_) {
            btn.disabled = false;
          }
        });
      });
    } catch (_) {}
  }

  function renderDlqInspector() {
    const body = document.getElementById('swDlqBody');
    const pill = document.getElementById('swDlqPill');
    const failed = lastTasks.filter((t) => t.status === 'failed');
    if (pill) pill.textContent = `${failed.length} failed`;
    if (!body) return;
    if (!failed.length) {
      body.innerHTML = '<tr><td colspan="5" class="muted">No failed tasks in DLQ.</td></tr>';
      return;
    }
    body.innerHTML = failed.map((t) => `<tr>
      <td><code>${esc(t.task)}</code></td>
      <td><span class="pill">${esc(t.area || '-')}</span></td>
      <td>${esc(t.agent || '-')}</td>
      <td class="muted">${esc(t.note || t.result || '-')}</td>
      <td><div class="sw-actions">
        <button type="button" data-dlq-act="retry" data-task="${esc(t.task)}" data-agent="${esc(t.agent || '')}">Retry</button>
        <button type="button" data-dlq-act="purge" data-task="${esc(t.task)}" data-agent="${esc(t.agent || '')}">Purge</button>
      </div></td>
    </tr>`).join('');
    body.querySelectorAll('button[data-dlq-act]').forEach((btn) => {
      btn.addEventListener('click', () => {
        const act = btn.getAttribute('data-dlq-act');
        const task = btn.getAttribute('data-task');
        const agent = btn.getAttribute('data-agent') || 'dashboard';
        if (act === 'retry') {
          swarmAction('board', {
            action: 'fail',
            task,
            agent,
            requeue: true,
            note: 'Retried from DLQ inspector',
          }, `Retried ${task}`);
        } else if (act === 'purge') {
          swarmAction('board', {
            action: 'purge_failed',
            task,
            agent,
            note: 'Purged from DLQ inspector',
          }, `Purged ${task}`);
        }
      });
    });
  }

  const dlqRetryAllBtn = document.getElementById('swDlqRetryAllBtn');
  if (dlqRetryAllBtn) {
    dlqRetryAllBtn.addEventListener('click', async () => {
      const failed = lastTasks.filter((t) => t.status === 'failed');
      if (!failed.length) {
        showToast('DLQ empty', 'No failed tasks to retry.', 'warn');
        return;
      }
      await swarmAction('board', {
        action: 'retry_failed',
        agent: 'dashboard',
        note: 'Bulk retried from DLQ inspector',
      }, `Requeued ${failed.length} failed task(s)`);
    });
  }

  const dlqPurgeBtn = document.getElementById('swDlqPurgeBtn');
  if (dlqPurgeBtn) {
    dlqPurgeBtn.addEventListener('click', async () => {
      const failed = lastTasks.filter((t) => t.status === 'failed');
      if (!failed.length) {
        showToast('DLQ empty', 'No failed tasks to purge.', 'warn');
        return;
      }
      await swarmAction('board', {
        action: 'purge_failed',
        agent: 'dashboard',
        note: 'Bulk purged from DLQ inspector',
      }, `Purged ${failed.length} failed task(s)`);
    });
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
      const r = await fetch('/api/gemini/pool', { cache: 'no-store', headers: { 'X-Swarm-Gate-Admin': adminToken } });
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
        const ring = renderRefillRing(p.remainingPct, p.resetAt || p.refillAt, Date.now());
        return `<tr><td><strong>${esc(p.endpointId)}</strong> ${ring}</td><td>${esc(p.mode || '-')}</td><td>${esc(p.cookieCount ?? 0)}</td><td>${badge}</td><td class="muted">${esc(issues.join(', ') || '-')}</td></tr>`;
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
  if (accRefreshBtn) {
    accRefreshBtn.addEventListener('click', async () => {
      accRefreshBtn.disabled = true;
      try {
        await fetch('/api/gemini/pool/refresh', {
          method: 'POST',
          headers,
          body: JSON.stringify({}),
        });
      } catch (_) {}
      await loadGeminiPool();
      accRefreshBtn.disabled = false;
    });
  }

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
          headers,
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

  async function loadGeminiAudit() {
    const hBody = document.getElementById('swHandoffBody');
    const aBody = document.getElementById('swAuditBody');
    const hPill = document.getElementById('swHandoffPill');
    const aPill = document.getElementById('swAuditPill');
    if (!hBody && !aBody) return;
    try {
      const r = await fetch('/api/gemini/audit', { cache: 'no-store', headers: { 'X-Swarm-Gate-Admin': adminToken } });
      const d = await r.json();
      const handoffs = Array.isArray(d.handoffs) ? d.handoffs : [];
      const audit = Array.isArray(d.audit) ? d.audit : [];
      if (hPill) hPill.textContent = `${handoffs.length} handoffs`;
      if (aPill) aPill.textContent = `${audit.length} traces`;
      if (hBody) {
        if (!handoffs.length) {
          hBody.innerHTML = '<tr><td colspan="5" class="muted">No handoff checkpoints.</td></tr>';
        } else {
          hBody.innerHTML = handoffs.map((h) => {
            const st = h.status === 'claimed'
              ? '<span class="pill ok">claimed</span>'
              : '<span class="pill warn">pending</span>';
            const btn = h.status === 'claimed'
              ? '-'
              : `<button type="button" data-claim-task="${esc(h.taskId)}" data-claim-to="${esc(h.toAccount)}">Claim</button>`;
            return `<tr><td><strong>${esc(h.taskId)}</strong></td><td>${esc(h.fromAccount || '-')} → ${esc(h.toAccount || '-')}</td><td>${esc(h.branch || '-')}</td><td>${st}</td><td>${btn}</td></tr>`;
          }).join('');
          hBody.querySelectorAll('button[data-claim-task]').forEach((btn) => {
            btn.addEventListener('click', async () => {
              const taskId = btn.getAttribute('data-claim-task');
              const toAccount = btn.getAttribute('data-claim-to');
              btn.disabled = true;
              try {
                await fetch('/api/gemini/handoff', {
                  method: 'POST',
                  headers,
                  body: JSON.stringify({ action: 'claim', taskId, toAccount }),
                });
                loadGeminiAudit();
              } catch (_) {
                btn.disabled = false;
              }
            });
          });
        }
      }
      if (aBody) {
        if (!audit.length) {
          aBody.innerHTML = '<tr><td colspan="5" class="muted">No routing audit entries yet.</td></tr>';
        } else {
          const recent = audit.slice(-20).reverse();
          aBody.innerHTML = recent.map((e) => (
            `<tr><td>${esc(e.traceId || '-')}</td><td><strong>${esc(e.chosenAccount || '-')}</strong></td><td>${esc(e.tier || '-')}</td><td>${esc(e.fallbackDepth ?? 0)}</td><td class="muted">${esc(e.reason || '-')}</td></tr>`
          )).join('');
        }
      }
    } catch (err) {
      if (aBody) aBody.innerHTML = `<tr><td colspan="5" class="muted">Audit fetch failed: ${esc(err.message)}</td></tr>`;
    }
  }

  const auditRefreshBtn = document.getElementById('swAuditRefreshBtn');
  if (auditRefreshBtn) auditRefreshBtn.addEventListener('click', loadGeminiAudit);

  const dispBtn = document.getElementById('gemDispatchDryRunBtn');
  if (dispBtn) {
    dispBtn.addEventListener('click', async () => {
      const out = document.getElementById('gemDispatchOut');
      const role = (document.getElementById('gemDispatchRole')?.value || '').trim();
      const prompt = (document.getElementById('gemDispatchPrompt')?.value || '').trim() || 'health check';
      if (out) out.textContent = `Running dry-run dispatch for role="${role || 'all'}"...`;
      try {
        const r = await fetch('/api/gemini/dispatch', {
          method: 'POST',
          headers,
          body: JSON.stringify({ role, prompt, dryRun: true, useCache: true, estimatedTokens: 100 }),
        });
        const d = await r.json();
        if (!r.ok) {
          if (out) out.textContent = `Dispatch blocked (${r.status}): ${d.error || d.reason || 'unknown'}`;
        } else {
          if (out) out.textContent = `Routed → ${d.endpointId} (${d.tier}, depth=${d.fallbackDepth ?? 0}, score=${d.score ?? 0})`;
        }
        loadGeminiAudit();
      } catch (err) {
        if (out) out.textContent = 'Dispatch error: ' + err.message;
      }
    });
  }

  async function loadGeminiThinking() {
    const body = document.getElementById('swThinkingBody');
    const pill = document.getElementById('swThinkingPill');
    if (!body) return;
    try {
      const r = await fetch('/api/gemini/thinking', { cache: 'no-store', headers: { 'X-Swarm-Gate-Admin': adminToken } });
      const d = await r.json();
      const steps = Array.isArray(d.steps) ? d.steps : (Array.isArray(d) ? d : []);
      if (pill) pill.textContent = `${steps.length} steps`;
      if (!steps.length) {
        body.innerHTML = '<tr><td colspan="3" class="muted">No thinking steps yet.</td></tr>';
        return;
      }
      body.innerHTML = steps.slice(-20).reverse().map((s) => (
        `<tr><td><span class="pill">${esc(s.stepType || s.type || 'THOUGHT')}</span></td><td><code>${esc(s.toolName || '-')}</code></td><td class="muted">${esc(s.text || '')}</td></tr>`
      )).join('');
    } catch (err) {
      body.innerHTML = `<tr><td colspan="3" class="muted">Thinking stream failed: ${esc(err.message)}</td></tr>`;
    }
  }

  const thinkingRefreshBtn = document.getElementById('swThinkingRefreshBtn');
  if (thinkingRefreshBtn) thinkingRefreshBtn.addEventListener('click', loadGeminiThinking);

  loadGeminiPool();
  loadGeminiAudit();
  loadGeminiThinking();

  loadSwarm();
  setInterval(() => {
    const panel = document.getElementById('tab-swarm');
    if (panel && panel.classList.contains('active')) {
      loadSwarm();
      loadGeminiAudit();
      loadGeminiThinking();
    }
  }, 5000);
})();
