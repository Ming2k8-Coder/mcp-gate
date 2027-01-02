// Live Kanban Stage + Transparent Agent Overlay for swarm-gate.
// Turns the actual 4-column DOM Kanban board into a living software factory:
// agents perch on real column headers and cards, carry mini-laptops / magnifying
// glasses, hop smoothly between real card coordinates via getBoundingClientRect(),
// and tilt the active DOM card slightly as if carrying it.
// Zero external dependencies, CSP-strict, safe DOM APIs only.

const metaAdmin = document.querySelector('meta[name="swarm-gate-admin"]');
const ADMIN = metaAdmin ? metaAdmin.content : '';

const PALETTES = [
  { body: '#818cf8', cheek: '#c7d2fe', visor: '#eef2ff' }, // indigo
  { body: '#34d399', cheek: '#a7f3d0', visor: '#ecfdf5' }, // mint
  { body: '#f472b6', cheek: '#fbcfe8', visor: '#fdf2f8' }, // candy pink
  { body: '#fbbf24', cheek: '#fde68a', visor: '#fffbeb' }, // peach/amber
  { body: '#38bdf8', cheek: '#bae6fd', visor: '#f0f9ff' }, // sky
  { body: '#a78bfa', cheek: '#ddd6fe', visor: '#f5f3ff' }, // grape
];

const DEMO_AGENTS = [
  { id: 'Zoe',    role: 'Lead',     status: 'working',  task: 'SG-401', line: 'Planning backlog' },
  { id: 'Grape',  role: 'Go',       status: 'working',  task: 'SG-412', line: 'apply_edits server.go' },
  { id: 'Peach',  role: 'UI',       status: 'working',  task: 'SG-418', line: 'Styling Kanban cards' },
  { id: 'Taffy',  role: 'QA',       status: 'review',   task: 'SG-409', line: 'go test -race ./...' },
  { id: 'Pebble', role: 'Reviewer', status: 'review',   task: 'SG-404', line: 'Reviewing diff' },
];

const DEMO_TASKS = [
  { task: 'SG-425', title: 'Add webhook HMAC retry backoff', col: 'pending', area: 'Infra',   add: 0,   del: 0,  progress: 0,  agent: '' },
  { task: 'SG-426', title: 'Support dark high-contrast pills', col: 'pending', area: 'Feature', add: 0,   del: 0,  progress: 0,  agent: '' },
  { task: 'SG-401', title: 'Triage P0 queue & assign workers', col: 'working', area: 'Infra',   add: 18,  del: 4,  progress: 46, agent: 'Zoe' },
  { task: 'SG-412', title: 'Wire quota poller shutdown ctx',   col: 'working', area: 'Feature', add: 87,  del: 21, progress: 68, agent: 'Grape' },
  { task: 'SG-418', title: 'Linear Kanban live agent overlay', col: 'working', area: 'Feature', add: 142, del: 18, progress: 74, agent: 'Peach' },
  { task: 'SG-409', title: 'Fix ReadOnly deny in search.go',   col: 'review',  area: 'Bug',     add: 34,  del: 9,  progress: 88, agent: 'Taffy' },
  { task: 'SG-404', title: 'Audit otAQ7b fallback matching',   col: 'review',  area: 'Bug',     add: 62,  del: 15, progress: 92, agent: 'Pebble' },
  { task: 'SG-398', title: 'Bump x/text v0.39.0 in TUI mod',   col: 'done',    area: 'Infra',   add: 11,  del: 10, progress: 100, agent: '' },
];

function hashStr(s) {
  let h = 0;
  for (let i = 0; i < s.length; i++) h = ((h << 5) - h + s.charCodeAt(i)) | 0;
  return Math.abs(h);
}

function classifyCol(task) {
  const st = String(task.status || '').toLowerCase();
  if (st === 'done') return 'done';
  if (st === 'failed') return 'review';
  if (st === 'claimed') {
    const note = String(task.note || task.result || '').toLowerCase();
    if (/review|pr\s*#|check|audit/.test(note)) return 'review';
    return 'working';
  }
  return 'pending';
}

function inferTag(task) {
  const a = String(task.area || '').toLowerCase();
  const n = String(task.note || task.title || '').toLowerCase();
  if (a === 'bug' || n.includes('fix')) return 'Bug';
  if (a === 'ops' || a === 'infra' || a === 'security' || n.includes('k8s')) return 'Infra';
  return 'Feature';
}

export function initAgentStage() {
  const shell = document.getElementById('kbShell');
  const canvas = document.getElementById('agentStageCanvas');
  if (!shell || !canvas) return;
  const ctx = canvas.getContext('2d');
  if (!ctx) return;

  const modeBtn = document.getElementById('stageModeBtn');
  const speedBtn = document.getElementById('stageSpeedBtn');
  const partyBtn = document.getElementById('stagePartyBtn');
  const pauseBtn = document.getElementById('stagePauseBtn');
  const searchInp = document.getElementById('kbSearchInput');
  const badgeEl = document.getElementById('stageModeBadge');
  const rosterEl = document.getElementById('kbRosterList');
  const inspectorEl = document.getElementById('stageInspector');

  const cols = {
    pending: document.getElementById('kbColPending'),
    working: document.getElementById('kbColWorking'),
    review:  document.getElementById('kbColReview'),
    done:    document.getElementById('kbColDone'),
  };
  const cnts = {
    pending: document.getElementById('kbCntPending'),
    working: document.getElementById('kbCntWorking'),
    review:  document.getElementById('kbCntReview'),
    done:    document.getElementById('kbCntDone'),
  };

  const reducedMotion = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  let paused = Boolean(reducedMotion);
  let speedMul = 1;
  let forceDemo = false;
  let searchQuery = '';
  let liveWorkers = [];
  let liveTasks = [];
  let lastTotalCalls = 0;
  let lastDoneCount = 0;
  let demoTick = 0;
  let lastTime = performance.now();

  const agents = new Map();
  const particles = [];
  const cardEls = new Map();
  let width = 800;
  let height = 380;

  function resize() {
    const r = shell.getBoundingClientRect();
    if (!r.width || !r.height) return;
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    width = Math.max(300, Math.floor(r.width));
    height = Math.max(240, Math.floor(r.height));
    canvas.width = Math.floor(width * dpr);
    canvas.height = Math.floor(height * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  }

  function showInspect(chips) {
    if (!inspectorEl) return;
    inspectorEl.replaceChildren();
    for (const [k, v, strong] of chips) {
      const sp = document.createElement('span');
      sp.className = 'stage-kpi';
      sp.textContent = k + ' ';
      const el = document.createElement(strong ? 'strong' : 'span');
      el.textContent = String(v);
      sp.appendChild(el);
      inspectorEl.appendChild(sp);
    }
  }

  function anchorForAgent(a) {
    const shellRect = shell.getBoundingClientRect();
    if (a.task && cardEls.has(a.task)) {
      const el = cardEls.get(a.task);
      const r = el.getBoundingClientRect();
      if (r.width > 0 && r.height > 0) {
        return {
          x: (r.right - shellRect.left) - 24,
          y: (r.top - shellRect.top) + 4,
          el,
        };
      }
    }
    const colKey = a.status === 'review' ? 'review' : a.status === 'done' ? 'done' : a.status === 'working' ? 'working' : 'pending';
    const head = shell.querySelector(`[data-kb-anchor="${colKey}"]`);
    if (head) {
      const r = head.getBoundingClientRect();
      const idx = Array.from(agents.values()).indexOf(a);
      return {
        x: (r.left - shellRect.left) + Math.min(r.width - 26, 48 + (idx % 4) * 32),
        y: (r.top - shellRect.top) + 2,
        el: null,
      };
    }
    return { x: width * 0.5, y: 40, el: null };
  }

  function currentBoard() {
    const usingDemo = forceDemo || liveTasks.length === 0;
    const tasks = usingDemo ? DEMO_TASKS : liveTasks;
    const roster = (forceDemo || liveWorkers.length === 0) ? DEMO_AGENTS : liveWorkers;
    return { usingDemo, tasks, roster };
  }

  function renderDOM() {
    const { usingDemo, tasks, roster } = currentBoard();
    if (badgeEl) {
      badgeEl.textContent = usingDemo ? `Demo · ${roster.length} agents` : `Live · ${roster.length} agents`;
    }
    if (modeBtn) {
      modeBtn.textContent = forceDemo ? 'Mode: Demo' : (liveTasks.length > 0 ? 'Mode: Live' : 'Mode: Auto');
    }

    // Left Agent Roster
    if (rosterEl) {
      rosterEl.replaceChildren();
      for (const w of roster) {
        const pal = PALETTES[hashStr(w.id) % PALETTES.length];
        const row = document.createElement('button');
        row.type = 'button';
        row.className = 'kb-agent-row';
        const dot = document.createElement('span');
        dot.className = 'kb-agent-avatar';
        dot.style.background = pal.body;
        const copy = document.createElement('span');
        copy.className = 'kb-agent-copy';
        const top = document.createElement('span');
        top.className = 'kb-agent-name';
        top.textContent = w.id;
        const role = document.createElement('span');
        role.className = 'kb-agent-role';
        role.textContent = ` · ${w.role}`;
        top.appendChild(role);
        const sub = document.createElement('span');
        sub.className = 'kb-agent-sub';
        sub.textContent = w.line || w.task || w.status || 'idle';
        copy.append(top, sub);
        row.append(dot, copy);
        row.addEventListener('click', () => {
          const a = agents.get(w.id);
          if (a) { a.jumpH = 18; a.mood = 'happy'; }
          showInspect([
            ['Agent', w.id, true],
            ['Role', w.role, false],
            ['Status', w.status || 'idle', true],
            ['Task', w.task || 'none', false],
            ['Calls', w.calls || 0, true],
          ]);
        });
        rosterEl.appendChild(row);
      }
    }

    // Sync animated agent map
    const validIds = new Set(roster.map((w) => w.id));
    for (const id of Array.from(agents.keys())) {
      if (!validIds.has(id)) agents.delete(id);
    }
    for (const w of roster) {
      const pal = PALETTES[hashStr(w.id) % PALETTES.length];
      let a = agents.get(w.id);
      if (!a) {
        a = {
          id: w.id, role: w.role, status: w.status || 'working', task: w.task || '',
          palette: pal, x: width * 0.4, y: 40, tx: width * 0.4, ty: 40,
          hopPhase: Math.random() * Math.PI * 2, jumpH: 0, squash: 1,
          blinkTimer: 1.5 + Math.random() * 3, mood: 'focused',
        };
        agents.set(w.id, a);
      } else {
        a.role = w.role;
        a.status = w.status || a.status;
        a.task = w.task || '';
      }
    }

    // 4-Column Kanban cards
    const grouped = { pending: [], working: [], review: [], done: [] };
    const q = searchQuery.trim().toLowerCase();
    for (const t of tasks) {
      const col = t.col || classifyCol(t);
      const hay = `${t.task} ${t.title || t.note || ''} ${t.agent || ''} ${t.area || ''}`.toLowerCase();
      if (q && !hay.includes(q)) continue;
      (grouped[col] || grouped.pending).push(t);
    }

    cardEls.clear();
    const activeTaskIDs = new Set(roster.map((w) => w.task).filter(Boolean));
    for (const colKey of ['pending', 'working', 'review', 'done']) {
      const body = cols[colKey];
      const cnt = cnts[colKey];
      const list = grouped[colKey];
      if (cnt) cnt.textContent = String(list.length);
      if (!body) continue;
      body.replaceChildren();
      for (const t of list.slice(0, 8)) {
        const card = document.createElement('div');
        card.className = 'kb-card';
        card.dataset.task = t.task;
        if (!reducedMotion && activeTaskIDs.has(t.task) && colKey !== 'done') {
          card.classList.add('kb-card-carrying');
        }

        const head = document.createElement('div');
        head.className = 'kb-card-head';
        const code = document.createElement('span');
        code.className = 'kb-card-id';
        code.textContent = t.task;
        const tag = document.createElement('span');
        const tagName = inferTag(t);
        tag.className = `kb-tag kb-tag-${tagName.toLowerCase()}`;
        tag.textContent = tagName;
        head.append(code, tag);

        const title = document.createElement('div');
        title.className = 'kb-card-title';
        title.textContent = (t.title || t.note || t.task).slice(0, 64);

        card.append(head, title);

        const meta = document.createElement('div');
        meta.className = 'kb-card-meta';
        if (t.add || t.del) {
          const add = document.createElement('span');
          add.className = 'kb-diff-add';
          add.textContent = `+${t.add}`;
          const del = document.createElement('span');
          del.className = 'kb-diff-del';
          del.textContent = `-${t.del}`;
          meta.append(add, del);
        }
        const st = document.createElement('span');
        st.className = 'kb-card-state';
        st.textContent = t.agent ? `${t.agent}` : colKey;
        meta.appendChild(st);
        card.appendChild(meta);

        if (colKey === 'working' || colKey === 'review') {
          const bar = document.createElement('div');
          bar.className = 'kb-prog';
          const fill = document.createElement('div');
          fill.className = 'kb-prog-fill';
          fill.style.width = `${t.progress || (colKey === 'review' ? 85 : 55)}%`;
          bar.appendChild(fill);
          card.appendChild(bar);
        }

        card.addEventListener('click', () => {
          showInspect([
            ['Ticket', t.task, true],
            ['Column', colKey, false],
            ['Tag', tagName, false],
            ['Agent', t.agent || 'unassigned', true],
            ['Title', (t.title || t.note || '-').slice(0, 60), false],
          ]);
        });

        body.appendChild(card);
        cardEls.set(t.task, card);
      }
      if (list.length > 8) {
        const more = document.createElement('div');
        more.className = 'kb-more';
        more.textContent = `+${list.length - 8} more`;
        body.appendChild(more);
      }
    }
    resize();
  }

  function spawnConfetti(x, y, n = 10) {
    const colors = ['#818cf8', '#34d399', '#f472b6', '#fbbf24', '#38bdf8'];
    for (let i = 0; i < n; i++) {
      const ang = -Math.PI * Math.random();
      const spd = 45 + Math.random() * 80;
      particles.push({
        x, y, vx: Math.cos(ang) * spd, vy: Math.sin(ang) * spd - 20,
        r: 2.5 + Math.random() * 2, life: 0.75 + Math.random() * 0.4, maxLife: 1.15,
        color: colors[i % colors.length],
      });
    }
  }

  async function pollSwarm() {
    const headers = ADMIN ? { 'X-Swarm-Gate-Admin': ADMIN } : {};
    try {
      const [dashRes, swarmRes] = await Promise.all([
        fetch('/api/dashboard', { headers }),
        fetch('/api/swarm', { headers }),
      ]);
      if (dashRes.ok) {
        const d = await dashRes.json();
        lastTotalCalls = d.stats?.totalCalls || lastTotalCalls;
      }
      if (swarmRes.ok) {
        const s = await swarmRes.json();
        const tasks = Array.isArray(s.board?.tasks) ? s.board.tasks : [];
        let pending = 0, claimed = 0, done = 0, failed = 0;
        const taskByAgent = {};
        for (const t of tasks) {
          if (t.status === 'pending') pending++;
          else if (t.status === 'claimed') {
            claimed++;
            if (t.agent) taskByAgent[t.agent] = t.task;
          } else if (t.status === 'done') done++;
          else if (t.status === 'failed') failed++;
        }
        if (lastDoneCount > 0 && done > lastDoneCount) {
          spawnConfetti(width * 0.85, 60, 18);
        }
        lastDoneCount = done;
        liveTasks = tasks;

        const workers = s.worker?.workers || [];
        const disc = new Map();
        for (const w of workers) {
          disc.set(w.id, {
            id: w.id, role: w.role || 'worker', status: w.status === 'busy' ? 'working' : (w.status || 'idle'),
            task: w.currentTask || taskByAgent[w.id] || '', line: w.currentTask || taskByAgent[w.id] || w.status,
            calls: w.calls || 0,
          });
        }
        for (const t of tasks) {
          if (t.status === 'claimed' && t.agent && !disc.has(t.agent)) {
            const col = classifyCol(t);
            disc.set(t.agent, {
              id: t.agent, role: t.area || 'agent', status: col === 'review' ? 'review' : 'working',
              task: t.task, line: `${t.task} ${col === 'review' ? 'reviewing' : 'working'}`, calls: 0,
            });
          }
        }
        liveWorkers = Array.from(disc.values());

        const setKpi = (id, v) => { const el = document.getElementById(id); if (el) el.textContent = String(v); };
        setKpi('stageKpiPending', pending);
        setKpi('stageKpiClaimed', claimed);
        setKpi('stageKpiDone', done);
        setKpi('stageKpiFailed', failed);
        setKpi('stageKpiCalls', lastTotalCalls || (s.worker?.totalCalls || 0));
      }
    } catch (_) {}
    renderDOM();
  }

  function step(dt) {
    // In Demo mode, gently cycle an agent between cards for living energy.
    if ((forceDemo || liveTasks.length === 0) && !reducedMotion) {
      demoTick += dt;
      if (demoTick > 3.6) {
        demoTick = 0;
        const moving = DEMO_TASKS.filter((t) => t.col === 'working' || t.col === 'review');
        if (moving.length) {
          const t = moving[Math.floor(Math.random() * moving.length)];
          t.progress = Math.min(98, (t.progress || 20) + 12);
          if (t.progress >= 96 && t.col === 'working') {
            t.col = 'review';
            t.progress = 84;
          } else if (t.progress >= 96 && t.col === 'review') {
            t.col = 'working';
            t.progress = 38;
          }
          renderDOM();
        }
      }
    }

    for (const a of agents.values()) {
      const anc = anchorForAgent(a);
      a.tx = anc.x;
      a.ty = anc.y;
      a.blinkTimer -= dt;
      if (a.blinkTimer < -0.14) a.blinkTimer = 2.2 + Math.random() * 3.0;
      const dx = a.tx - a.x;
      const dy = a.ty - a.y;
      const dist = Math.hypot(dx, dy);
      if (dist > 2) {
        const move = Math.min(dist, 220 * dt);
        a.x += (dx / dist) * move;
        a.y += (dy / dist) * move;
        a.hopPhase += dt * 13;
        a.jumpH = Math.abs(Math.sin(a.hopPhase)) * 12;
        a.squash = 0.88;
      } else {
        a.hopPhase += dt * (a.status === 'working' ? 8 : 3.5);
        a.jumpH = Math.max(0, Math.sin(a.hopPhase)) * (a.status === 'working' ? 3.5 : 2);
        a.squash += (1 - a.squash) * Math.min(1, dt * 12);
      }
    }

    for (let i = particles.length - 1; i >= 0; i--) {
      const p = particles[i];
      p.life -= dt;
      if (p.life <= 0) { particles.splice(i, 1); continue; }
      p.x += p.vx * dt;
      p.y += p.vy * dt;
      p.vy += 150 * dt;
    }
  }

  function drawAgent(a) {
    const x = a.x;
    const y = a.y - a.jumpH;
    const sx = 1 / a.squash;
    const sy = a.squash;

    // Ground shadow on card edge
    ctx.save();
    ctx.fillStyle = 'rgba(0,0,0,0.32)';
    ctx.beginPath();
    ctx.ellipse(x, a.y + 6, 11, 4, 0, 0, Math.PI * 2);
    ctx.fill();
    ctx.restore();

    ctx.save();
    ctx.translate(x, y);
    ctx.scale(sx, sy);

    // Candy/pastel chibi body
    ctx.fillStyle = a.palette.body;
    ctx.strokeStyle = '#0d0e11';
    ctx.lineWidth = 1.6;
    ctx.beginPath();
    ctx.arc(0, -4, 11, 0, Math.PI * 2);
    ctx.fill();
    ctx.stroke();

    // Cute ear nubs
    ctx.beginPath();
    ctx.arc(-7, -12, 3.2, 0, Math.PI * 2);
    ctx.arc(7, -12, 3.2, 0, Math.PI * 2);
    ctx.fill();
    ctx.stroke();

    // Eyes (with blink)
    ctx.fillStyle = '#0d0e11';
    if (a.blinkTimer > 0) {
      ctx.beginPath();
      ctx.arc(-3.6, -5, 1.8, 0, Math.PI * 2);
      ctx.arc(3.6, -5, 1.8, 0, Math.PI * 2);
      ctx.fill();
    } else {
      ctx.fillRect(-5.5, -5.5, 3.8, 1.4);
      ctx.fillRect(1.7, -5.5, 3.8, 1.4);
    }

    // Contextual action prop!
    if (a.status === 'working') {
      // Mini laptop glowing
      ctx.fillStyle = '#1e293b';
      ctx.fillRect(-8, 1, 16, 7);
      ctx.fillStyle = '#38bdf8';
      ctx.fillRect(-6, 2.5, 12, 4);
    } else if (a.status === 'review') {
      // Mini magnifying glass
      ctx.strokeStyle = '#e2e8f0';
      ctx.lineWidth = 1.6;
      ctx.beginPath();
      ctx.arc(9, 1, 4.2, 0, Math.PI * 2);
      ctx.stroke();
      ctx.beginPath();
      ctx.moveTo(12, 4);
      ctx.lineTo(15, 7.5);
      ctx.stroke();
    }

    // Name pill above head
    ctx.font = '600 9.5px system-ui, -apple-system, sans-serif';
    const tw = ctx.measureText(a.id).width + 8;
    ctx.fillStyle = 'rgba(13, 14, 17, 0.88)';
    ctx.fillRect(-tw / 2, -29, tw, 12);
    ctx.fillStyle = '#f8fafc';
    ctx.textAlign = 'center';
    ctx.fillText(a.id, 0, -20);
    ctx.restore();
  }

  function renderFrame(now) {
    const dt = Math.min(0.05, (now - lastTime) / 1000) * speedMul;
    lastTime = now;
    if (!paused) step(dt);

    ctx.clearRect(0, 0, width, height);
    const sorted = Array.from(agents.values()).sort((a, b) => a.y - b.y);
    for (const a of sorted) drawAgent(a);

    for (const p of particles) {
      ctx.save();
      ctx.globalAlpha = Math.max(0, p.life / p.maxLife);
      ctx.fillStyle = p.color;
      ctx.fillRect(p.x, p.y, p.r, p.r * 1.3);
      ctx.restore();
    }
    requestAnimationFrame(renderFrame);
  }

  modeBtn?.addEventListener('click', () => { forceDemo = !forceDemo; renderDOM(); });
  speedBtn?.addEventListener('click', () => { speedMul = speedMul === 1 ? 2 : 1; speedBtn.textContent = `${speedMul}x`; });
  partyBtn?.addEventListener('click', () => {
    for (const a of agents.values()) { a.jumpH = 20; spawnConfetti(a.x, a.y - 6, 12); }
  });
  if (pauseBtn) {
    pauseBtn.textContent = paused ? 'Play' : 'Pause';
    pauseBtn.addEventListener('click', () => {
      paused = !paused;
      pauseBtn.textContent = paused ? 'Play' : 'Pause';
    });
  }
  searchInp?.addEventListener('input', (e) => { searchQuery = e.target.value || ''; renderDOM(); });
  window.addEventListener('resize', resize);

  renderDOM();
  pollSwarm();
  setInterval(pollSwarm, 3000);
  requestAnimationFrame(renderFrame);
}

if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', initAgentStage);
} else {
  initAgentStage();
}
