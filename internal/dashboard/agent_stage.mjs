// Live Agent Workshop (2.5D playful sprite canvas for swarm-gate).
// Offline-safe, zero dependencies, DPR-aware, dark/light theme reactive.

const metaAdmin = document.querySelector('meta[name="swarm-gate-admin"]');
const ADMIN = metaAdmin ? metaAdmin.content : '';

const STATIONS = [
  { id: 'queue',  label: 'Queue',   icon: '📋', rx: 0.12, ry: 0.38, accent: '#f59e0b' },
  { id: 'code',   label: 'Code',    icon: '💻', rx: 0.36, ry: 0.34, accent: '#3b82f6' },
  { id: 'build',  label: 'Build',   icon: '⚡', rx: 0.62, ry: 0.34, accent: '#8b5cf6' },
  { id: 'ship',   label: 'Ship PR', icon: '🚀', rx: 0.86, ry: 0.38, accent: '#10b981' },
  { id: 'lounge', label: 'Lounge',  icon: '☕', rx: 0.50, ry: 0.78, accent: '#ec4899' },
];

const AGENT_PALETTES = [
  { body: '#6366f1', visor: '#e0e7ff', hat: 'crown' },
  { body: '#0ea5e9', visor: '#e0f2fe', hat: 'antenna' },
  { body: '#10b981', visor: '#d1fae5', hat: 'leaf' },
  { body: '#f59e0b', visor: '#fef3c7', hat: 'bolt' },
  { body: '#ec4899', visor: '#fce7f3', hat: 'spark' },
  { body: '#8b5cf6', visor: '#ede9fe', hat: 'antenna' },
];

const DEMO_AGENTS = [
  { id: 'leader-1',  role: 'leader', status: 'busy',     task: 'triaging board' },
  { id: 'coder-go',  role: 'worker', status: 'busy',     task: 'apply_edits' },
  { id: 'ui-bot',    role: 'worker', status: 'busy',     task: 'styling stage' },
  { id: 'qa-runner', role: 'qa',     status: 'busy',     task: 'go test -race' },
  { id: 'gemini-1',  role: 'gemini', status: 'cooldown', task: 'sipping ☕' },
];

const DEMO_LINES = {
  queue:  ['claiming task!', 'checking backlog', 'picking #419'],
  code:   ['apply_edits ✍️', 'batch_search 🔍', 'refactoring...'],
  build:  ['go test -race ⚡', 'go vet ./...', 'compiling!'],
  ship:   ['PR merged 🚀', 'all green ✅', 'shipping!'],
  lounge: ['sipping ☕', 'recharging...', 'zzZ 💤'],
};

function isDarkTheme() {
  const saved = document.documentElement.dataset.theme;
  if (saved === 'dark') return true;
  if (saved === 'light') return false;
  return window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
}

function hashStr(s) {
  let h = 0;
  for (let i = 0; i < s.length; i++) h = ((h << 5) - h + s.charCodeAt(i)) | 0;
  return Math.abs(h);
}

function pickRandom(arr) {
  return arr[Math.floor(Math.random() * arr.length)];
}

function roundRect(ctx, x, y, w, h, r) {
  const rad = Math.min(r, w / 2, h / 2);
  ctx.beginPath();
  ctx.moveTo(x + rad, y);
  ctx.arcTo(x + w, y, x + w, y + h, rad);
  ctx.arcTo(x + w, y + h, x, y + h, rad);
  ctx.arcTo(x, y + h, x, y, rad);
  ctx.arcTo(x, y, x + w, y, rad);
  ctx.closePath();
}

export function initAgentStage() {
  const canvas = document.getElementById('agentStageCanvas');
  if (!canvas) return;
  const ctx = canvas.getContext('2d');
  if (!ctx) return;

  const modeBtn = document.getElementById('stageModeBtn');
  const speedBtn = document.getElementById('stageSpeedBtn');
  const partyBtn = document.getElementById('stagePartyBtn');
  const pauseBtn = document.getElementById('stagePauseBtn');
  const infoEl = document.getElementById('stageInfo');
  const badgeEl = document.getElementById('stageModeBadge');

  const reducedMotion = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  let paused = Boolean(reducedMotion);
  let speedMul = 1;
  let forceDemo = false;
  let liveWorkers = [];
  let boardCounts = { pending: 3, claimed: 2, done: 5, failed: 0 };
  let lastTotalCalls = 0;
  let lastDoneCount = 0;
  let selectedAgentId = null;

  const agents = new Map();
  const particles = [];
  const packets = [];
  let width = 820;
  let height = 270;
  let lastTime = performance.now();
  let demoTimer = 0;
  let codeScroll = 0;

  function resize() {
    const rect = canvas.getBoundingClientRect();
    if (!rect.width) return;
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    width = Math.max(320, Math.floor(rect.width));
    height = Math.max(220, Math.floor(rect.height));
    canvas.width = Math.floor(width * dpr);
    canvas.height = Math.floor(height * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  }

  function stationPos(id) {
    const st = STATIONS.find((s) => s.id === id) || STATIONS[1];
    return { x: st.rx * width, y: st.ry * height, st };
  }

  function spawnDust(x, y, color) {
    for (let i = 0; i < 4; i++) {
      particles.push({
        x: x + (Math.random() - 0.5) * 14,
        y: y + 10,
        vx: (Math.random() - 0.5) * 32,
        vy: -10 - Math.random() * 20,
        r: 2 + Math.random() * 2.5,
        life: 0.45 + Math.random() * 0.2,
        maxLife: 0.65,
        color,
        kind: 'dust',
      });
    }
  }

  function spawnConfetti(x, y, count = 16) {
    const colors = ['#f59e0b', '#10b981', '#3b82f6', '#ec4899', '#8b5cf6', '#f43f5e'];
    for (let i = 0; i < count; i++) {
      const ang = -Math.PI * Math.random();
      const spd = 65 + Math.random() * 95;
      particles.push({
        x,
        y: y - 10,
        vx: Math.cos(ang) * spd + (Math.random() - 0.5) * 40,
        vy: Math.sin(ang) * spd - 35,
        r: 3 + Math.random() * 2.5,
        life: 0.9 + Math.random() * 0.5,
        maxLife: 1.4,
        color: colors[i % colors.length],
        kind: 'confetti',
      });
    }
  }

  function spawnPacket(fromId, toId, color) {
    const a = stationPos(fromId);
    const b = stationPos(toId);
    packets.push({
      x0: a.x, y0: a.y - 8,
      x1: b.x, y1: b.y - 8,
      t: 0,
      dur: 0.75 + Math.random() * 0.35,
      color: color || a.st.accent,
    });
  }

  function targetStationFor(w) {
    const st = (w.status || '').toLowerCase();
    if (st === 'cooldown' || st === 'paused' || st === 'idle') return 'lounge';
    const task = (w.task || '').toLowerCase();
    if (task.includes('test') || task.includes('vet') || task.includes('build')) return 'build';
    if (task.includes('pr') || task.includes('merge') || task.includes('ship')) return 'ship';
    if (task.includes('triage') || task.includes('queue') || task.includes('claim')) return 'queue';
    return 'code';
  }

  function upsertAgent(spec, idx) {
    const pal = AGENT_PALETTES[hashStr(spec.id) % AGENT_PALETTES.length];
    const destId = targetStationFor(spec);
    const dest = stationPos(destId);
    const jitterX = ((idx % 3) - 1) * 26;
    const jitterY = 24 + (idx % 2) * 14;

    let a = agents.get(spec.id);
    if (!a) {
      a = {
        id: spec.id,
        role: spec.role || 'worker',
        status: spec.status || 'idle',
        task: spec.task || '',
        calls: spec.calls || 0,
        errors: spec.errors || 0,
        palette: pal,
        x: dest.x + jitterX,
        y: dest.y + jitterY,
        tx: dest.x + jitterX,
        ty: dest.y + jitterY,
        station: destId,
        hopPhase: Math.random() * Math.PI * 2,
        jumpH: 0,
        squash: 1,
        blinkTimer: 1.5 + Math.random() * 3,
        mood: 'normal',
        bubble: spec.task || 'ready!',
        bubbleTimer: 3 + Math.random() * 3,
        facing: 1,
      };
      agents.set(spec.id, a);
    } else {
      a.role = spec.role || a.role;
      a.status = spec.status || a.status;
      a.calls = spec.calls ?? a.calls;
      a.errors = spec.errors ?? a.errors;
      if (spec.task && spec.task !== a.task) {
        a.task = spec.task;
        a.bubble = spec.task;
        a.bubbleTimer = 4.5;
      }
      if (!forceDemo && liveWorkers.length > 0 && a.station !== destId) {
        sendAgentTo(a, destId, spec.task);
      }
    }
  }

  function sendAgentTo(a, stationId, customBubble) {
    const dest = stationPos(stationId);
    const angle = Math.random() * Math.PI * 2;
    const rad = 18 + Math.random() * 18;
    a.station = stationId;
    a.tx = Math.max(38, Math.min(width - 38, dest.x + Math.cos(angle) * rad));
    a.ty = Math.max(66, Math.min(height - 32, dest.y + 24 + Math.sin(angle) * 12));
    if (customBubble) {
      a.bubble = customBubble;
      a.bubbleTimer = 4.2;
    } else if (DEMO_LINES[stationId]) {
      a.bubble = pickRandom(DEMO_LINES[stationId]);
      a.bubbleTimer = 3.8;
    }
    a.mood = stationId === 'ship' ? 'happy' : stationId === 'lounge' ? 'sleepy' : 'focused';
    if (stationId === 'ship') {
      spawnConfetti(dest.x, dest.y, 12);
    }
  }

  function syncAgentRoster() {
    const usingDemo = forceDemo || liveWorkers.length === 0;
    const list = usingDemo ? DEMO_AGENTS : liveWorkers;
    const validIds = new Set(list.map((w) => w.id));
    for (const id of Array.from(agents.keys())) {
      if (!validIds.has(id)) agents.delete(id);
    }
    list.forEach((w, i) => upsertAgent(w, i));
    if (badgeEl) {
      badgeEl.textContent = usingDemo
        ? `Demo Swarm · ${list.length} agents`
        : `Live Swarm · ${list.length} agents`;
    }
    if (modeBtn) {
      modeBtn.textContent = forceDemo ? 'Mode: Demo' : (liveWorkers.length > 0 ? 'Mode: Live' : 'Mode: Auto (Demo)');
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
        const totalCalls = d.stats?.totalCalls || 0;
        if (lastTotalCalls > 0 && totalCalls > lastTotalCalls) {
          spawnPacket('code', 'build', '#3b82f6');
          const recent = d.stats?.recentCalls?.[0];
          if (recent && recent.tool) {
            const first = agents.values().next().value;
            if (first) {
              first.bubble = `${recent.tool} ${recent.ok ? '✅' : '⚠️'}`;
              first.bubbleTimer = 3.5;
              if (!recent.ok) first.mood = 'dizzy';
            }
          }
        }
        lastTotalCalls = totalCalls;
      }
      if (swarmRes.ok) {
        const s = await swarmRes.json();
        const tasks = s.board?.tasks || [];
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
          const ship = stationPos('ship');
          spawnPacket('build', 'ship', '#10b981');
          spawnConfetti(ship.x, ship.y, 22);
        }
        lastDoneCount = done;
        boardCounts = { pending, claimed, done, failed };

        const workers = s.worker?.workers || s.pool?.workers || [];
        const discovered = new Map();
        for (const w of workers) {
          discovered.set(w.id, {
            id: w.id,
            role: w.role || 'worker',
            status: w.status || 'idle',
            task: w.currentTask || taskByAgent[w.id] || '',
            calls: w.calls || 0,
            errors: w.errors || 0,
          });
        }
        // Also auto-discover agents seen on claimed tasks or recent board events.
        for (const t of tasks) {
          if (t.status === 'claimed' && t.agent && !discovered.has(t.agent)) {
            discovered.set(t.agent, {
              id: t.agent, role: t.area || 'agent', status: 'busy', task: t.task, calls: 0, errors: 0,
            });
          }
        }
        for (const ev of (s.board?.events || []).slice(-30)) {
          if (ev.agent && ev.agent !== 'coordinator' && !discovered.has(ev.agent)) {
            discovered.set(ev.agent, {
              id: ev.agent, role: ev.room || 'agent', status: 'idle', task: taskByAgent[ev.agent] || '', calls: 0, errors: 0,
            });
          }
        }
        liveWorkers = Array.from(discovered.values());

        const setKpi = (id, v) => { const el = document.getElementById(id); if (el) el.textContent = String(v); };
        setKpi('stageKpiPending', pending);
        setKpi('stageKpiClaimed', claimed);
        setKpi('stageKpiDone', done);
        setKpi('stageKpiFailed', failed);
        setKpi('stageKpiCalls', lastTotalCalls || (s.worker?.totalCalls || 0));
      }
    } catch (_) {
      // Offline or unauthenticated — keep demo choreography running smoothly.
    }
    syncAgentRoster();
  }

  function triggerParty() {
    for (const a of agents.values()) {
      a.mood = 'happy';
      a.bubble = pickRandom(['🎉 Woohoo!', '🚀 Shipping!', '✨ All green!', '⚡ Let\'s go!']);
      a.bubbleTimer = 3.2;
      a.jumpH = 22;
      spawnConfetti(a.x, a.y - 10, 12);
    }
    spawnPacket('queue', 'code', '#f59e0b');
    spawnPacket('code', 'build', '#3b82f6');
    spawnPacket('build', 'ship', '#10b981');
  }

  function step(dt) {
    codeScroll = (codeScroll + dt * 28) % 24;
    const usingDemo = forceDemo || liveWorkers.length === 0;

    if (usingDemo && !reducedMotion) {
      demoTimer += dt;
      if (demoTimer > 2.2) {
        demoTimer = 0;
        const list = Array.from(agents.values());
        if (list.length > 0) {
          const a = pickRandom(list);
          const flow = ['queue', 'code', 'build', 'ship', 'lounge'];
          const curIdx = flow.indexOf(a.station);
          const nextId = Math.random() < 0.72
            ? flow[(curIdx + 1) % flow.length]
            : pickRandom(flow);
          spawnPacket(a.station, nextId, stationPos(nextId).st.accent);
          sendAgentTo(a, nextId);
        }
      }
    }

    for (const a of agents.values()) {
      a.blinkTimer -= dt;
      if (a.blinkTimer < -0.14) a.blinkTimer = 2.2 + Math.random() * 3.2;
      if (a.bubbleTimer > 0) a.bubbleTimer -= dt;

      const dx = a.tx - a.x;
      const dy = a.ty - a.y;
      const dist = Math.hypot(dx, dy);
      if (dist > 3) {
        const speed = 105;
        const stepLen = Math.min(dist, speed * dt);
        a.x += (dx / dist) * stepLen;
        a.y += (dy / dist) * stepLen;
        a.facing = dx >= 0 ? 1 : -1;
        const prevSin = Math.sin(a.hopPhase);
        a.hopPhase += dt * 13;
        const curSin = Math.sin(a.hopPhase);
        a.jumpH = Math.abs(curSin) * 16;
        if (prevSin > 0 && curSin <= 0) {
          a.squash = 0.78;
          spawnDust(a.x, a.y, isDarkTheme() ? 'rgba(148,163,184,0.35)' : 'rgba(100,116,139,0.28)');
        }
      } else {
        // Gentle idle bobbing or typing bounce
        a.hopPhase += dt * (a.mood === 'focused' ? 9 : 4);
        const bob = Math.max(0, Math.sin(a.hopPhase));
        a.jumpH = a.mood === 'focused' ? bob * 5 : bob * 2.5;
      }
      a.squash += (1 - a.squash) * Math.min(1, dt * 12);
    }

    for (let i = packets.length - 1; i >= 0; i--) {
      const p = packets[i];
      p.t += dt / p.dur;
      if (p.t >= 1) packets.splice(i, 1);
    }

    for (let i = particles.length - 1; i >= 0; i--) {
      const p = particles[i];
      p.life -= dt;
      if (p.life <= 0) {
        particles.splice(i, 1);
        continue;
      }
      p.x += p.vx * dt;
      p.y += p.vy * dt;
      if (p.kind === 'confetti') p.vy += 180 * dt;
    }
  }

  function drawBackground(dark) {
    // Cozy Star-Office / Pixel-Agents inspired workshop room
    const grad = ctx.createLinearGradient(0, 0, 0, height);
    if (dark) {
      grad.addColorStop(0, '#14192a');
      grad.addColorStop(0.24, '#111524');
      grad.addColorStop(1, '#0b0e18');
    } else {
      grad.addColorStop(0, '#eef2ff');
      grad.addColorStop(0.24, '#f8fafc');
      grad.addColorStop(1, '#edf2fb');
    }
    ctx.fillStyle = grad;
    ctx.fillRect(0, 0, width, height);

    // Top wall + baseboard trim
    const wallH = Math.max(32, Math.floor(height * 0.16));
    ctx.fillStyle = dark ? 'rgba(30, 38, 60, 0.72)' : 'rgba(224, 231, 255, 0.65)';
    ctx.fillRect(0, 0, width, wallH);
    ctx.fillStyle = dark ? 'rgba(99, 102, 241, 0.25)' : 'rgba(79, 70, 229, 0.18)';
    ctx.fillRect(0, wallH - 2, width, 2);

    // Soft window panes & diagonal ambient light beams
    const winCount = width > 640 ? 3 : 2;
    for (let i = 0; i < winCount; i++) {
      const wx = ((i + 0.5) / winCount) * width - 34;
      const wy = 7;
      const ww = 68;
      const wh = Math.max(16, wallH - 15);
      ctx.fillStyle = dark ? 'rgba(129, 140, 248, 0.14)' : 'rgba(255, 255, 255, 0.85)';
      roundRect(ctx, wx, wy, ww, wh, 5);
      ctx.fill();
      // Light beam spilling onto floor
      ctx.save();
      const beam = ctx.createLinearGradient(wx, wallH, wx + 28, wallH + 92);
      beam.addColorStop(0, dark ? 'rgba(129, 140, 248, 0.08)' : 'rgba(255, 255, 255, 0.42)');
      beam.addColorStop(1, 'rgba(129, 140, 248, 0)');
      ctx.fillStyle = beam;
      ctx.beginPath();
      ctx.moveTo(wx, wallH);
      ctx.lineTo(wx + ww, wallH);
      ctx.lineTo(wx + ww + 32, wallH + 92);
      ctx.lineTo(wx - 12, wallH + 92);
      ctx.closePath();
      ctx.fill();
      ctx.restore();
    }

    // Subtle tile floor grid (below wall)
    ctx.strokeStyle = dark ? 'rgba(148, 163, 184, 0.06)' : 'rgba(79, 70, 229, 0.065)';
    ctx.lineWidth = 1;
    const stepX = 36;
    const stepY = 26;
    for (let x = 0; x < width; x += stepX) {
      ctx.beginPath();
      ctx.moveTo(x, wallH);
      ctx.lineTo(x, height);
      ctx.stroke();
    }
    for (let y = wallH; y < height; y += stepY) {
      ctx.beginPath();
      ctx.moveTo(0, y);
      ctx.lineTo(width, y);
      ctx.stroke();
    }

    // Cozy oval rug beneath the Lounge station
    const lounge = stationPos('lounge');
    ctx.save();
    ctx.fillStyle = dark ? 'rgba(236, 72, 153, 0.11)' : 'rgba(236, 72, 153, 0.09)';
    ctx.strokeStyle = dark ? 'rgba(236, 72, 153, 0.28)' : 'rgba(236, 72, 153, 0.22)';
    ctx.lineWidth = 1.5;
    ctx.beginPath();
    ctx.ellipse(lounge.x, lounge.y + 8, Math.min(118, width * 0.16), 34, 0, 0, Math.PI * 2);
    ctx.fill();
    ctx.stroke();
    ctx.restore();

    // Decorative corner potted plants
    const drawPlant = (px, py) => {
      ctx.save();
      ctx.fillStyle = dark ? 'rgba(0,0,0,0.28)' : 'rgba(15,23,42,0.10)';
      ctx.beginPath(); ctx.ellipse(px, py + 9, 10, 4, 0, 0, Math.PI * 2); ctx.fill();
      ctx.fillStyle = dark ? '#7c2d12' : '#c2410c';
      roundRect(ctx, px - 7, py - 2, 14, 10, 3); ctx.fill();
      ctx.fillStyle = '#10b981';
      ctx.beginPath(); ctx.arc(px - 4, py - 6, 6, 0, Math.PI * 2); ctx.fill();
      ctx.fillStyle = '#34d399';
      ctx.beginPath(); ctx.arc(px + 4, py - 7, 5.5, 0, Math.PI * 2); ctx.fill();
      ctx.fillStyle = '#059669';
      ctx.beginPath(); ctx.arc(px, py - 11, 5.5, 0, Math.PI * 2); ctx.fill();
      ctx.restore();
    };
    drawPlant(24, height - 24);
    drawPlant(width - 24, height - 24);

    // Dotted conveyor paths connecting stations
    ctx.save();
    ctx.setLineDash([5, 7]);
    ctx.strokeStyle = dark ? 'rgba(165, 180, 252, 0.25)' : 'rgba(79, 70, 229, 0.22)';
    ctx.lineWidth = 2;
    ctx.beginPath();
    const order = ['queue', 'code', 'build', 'ship'];
    order.forEach((id, idx) => {
      const p = stationPos(id);
      if (idx === 0) ctx.moveTo(p.x, p.y);
      else ctx.lineTo(p.x, p.y);
    });
    ctx.stroke();
    ctx.restore();
  }

  function drawStations(dark) {
    for (const st of STATIONS) {
      const x = st.rx * width;
      const y = st.ry * height;
      const w = 96;
      const h = 44;

      // Soft station glow pad
      ctx.fillStyle = dark ? 'rgba(30, 41, 59, 0.86)' : 'rgba(255, 255, 255, 0.92)';
      ctx.strokeStyle = st.accent;
      ctx.lineWidth = 1.6;
      roundRect(ctx, x - w / 2, y - h / 2, w, h, 12);
      ctx.fill();
      ctx.stroke();

      // Mini animated monitor on Code / Build stations
      if (st.id === 'code' || st.id === 'build') {
        ctx.fillStyle = dark ? '#0b1020' : '#1e293b';
        roundRect(ctx, x - 34, y - 13, 24, 16, 3);
        ctx.fill();
        ctx.fillStyle = st.id === 'code' ? '#38bdf8' : '#a78bfa';
        for (let line = 0; line < 3; line++) {
          const ly = y - 10 + ((line * 5 + Math.floor(codeScroll / 4)) % 12);
          ctx.fillRect(x - 31, ly, 12 + ((line * 5) % 7), 2);
        }
      }

      // Label + icon
      ctx.fillStyle = dark ? '#eef2ff' : '#111827';
      ctx.font = '600 11px ui-sans-serif, system-ui, sans-serif';
      ctx.textAlign = 'center';
      ctx.fillText(`${st.icon} ${st.label}`, st.id === 'code' || st.id === 'build' ? x + 12 : x, y + 4);

      // Live counter badge on Queue & Ship
      let badge = '';
      if (st.id === 'queue') badge = `${boardCounts.pending} queued`;
      if (st.id === 'ship') badge = `${boardCounts.done} done`;
      if (st.id === 'code') badge = `${boardCounts.claimed} active`;
      if (badge) {
        ctx.fillStyle = dark ? '#94a3b8' : '#4b5563';
        ctx.font = '500 9.5px ui-monospace, monospace';
        ctx.fillText(badge, x, y + 17);
      }
    }
  }

  function drawPackets() {
    for (const p of packets) {
      const t = p.t;
      const x = p.x0 + (p.x1 - p.x0) * t;
      const y = p.y0 + (p.y1 - p.y0) * t - Math.sin(t * Math.PI) * 32;
      ctx.save();
      ctx.fillStyle = p.color;
      ctx.shadowColor = p.color;
      ctx.shadowBlur = 10;
      ctx.beginPath();
      ctx.arc(x, y, 4.2, 0, Math.PI * 2);
      ctx.fill();
      ctx.restore();
    }
  }

  function drawAgent(a, dark) {
    const x = a.x;
    const y = a.y;
    const jumpY = y - a.jumpH;

    // Ground shadow shrinks as agent jumps higher
    const shadowScale = Math.max(0.45, 1 - a.jumpH / 34);
    ctx.fillStyle = dark ? 'rgba(0,0,0,0.45)' : 'rgba(15,23,42,0.16)';
    ctx.beginPath();
    ctx.ellipse(x, y + 12, 13 * shadowScale, 4.5 * shadowScale, 0, 0, Math.PI * 2);
    ctx.fill();

    // Selection ring
    if (selectedAgentId === a.id) {
      ctx.strokeStyle = '#f59e0b';
      ctx.lineWidth = 2;
      ctx.beginPath();
      ctx.ellipse(x, y + 12, 18, 7, 0, 0, Math.PI * 2);
      ctx.stroke();
    }

    ctx.save();
    ctx.translate(x, jumpY);
    const sx = 1 + (1 - a.squash) * 0.5;
    const sy = a.squash;
    ctx.scale(sx, sy);

    // Chibi robot body (rounded pill)
    ctx.fillStyle = a.palette.body;
    roundRect(ctx, -13, -15, 26, 25, 10);
    ctx.fill();

    // Cute little feet
    ctx.fillStyle = dark ? '#0f172a' : '#1e293b';
    const footSwing = Math.sin(a.hopPhase) * 2.5;
    ctx.beginPath();
    ctx.arc(-5, 10 + footSwing, 3.2, 0, Math.PI * 2);
    ctx.arc(5, 10 - footSwing, 3.2, 0, Math.PI * 2);
    ctx.fill();

    // Face visor
    ctx.fillStyle = a.palette.visor;
    roundRect(ctx, -9.5, -10, 19, 12, 5);
    ctx.fill();

    // Expressive eyes
    ctx.fillStyle = '#0f172a';
    ctx.strokeStyle = '#0f172a';
    ctx.lineWidth = 1.8;
    const eyeShift = a.facing * 1.2;
    if (a.blinkTimer < 0 || a.mood === 'sleepy') {
      ctx.beginPath();
      ctx.moveTo(-6 + eyeShift, -4); ctx.lineTo(-2 + eyeShift, -4);
      ctx.moveTo(2 + eyeShift, -4);  ctx.lineTo(6 + eyeShift, -4);
      ctx.stroke();
    } else if (a.mood === 'happy') {
      ctx.beginPath();
      ctx.arc(-4 + eyeShift, -3, 2.5, Math.PI, 0);
      ctx.stroke();
      ctx.beginPath();
      ctx.arc(4 + eyeShift, -3, 2.5, Math.PI, 0);
      ctx.stroke();
    } else if (a.mood === 'dizzy') {
      ctx.font = 'bold 7px monospace';
      ctx.textAlign = 'center';
      ctx.fillText('x  x', eyeShift, -2);
    } else {
      ctx.beginPath();
      ctx.arc(-4 + eyeShift, -4.5, 2.1, 0, Math.PI * 2);
      ctx.arc(4 + eyeShift, -4.5, 2.1, 0, Math.PI * 2);
      ctx.fill();
    }

    // Role accessory on head
    if (a.role === 'leader' || a.palette.hat === 'crown') {
      ctx.fillStyle = '#fbbf24';
      ctx.beginPath();
      ctx.moveTo(-6, -15);
      ctx.lineTo(-4, -22);
      ctx.lineTo(0, -17);
      ctx.lineTo(4, -22);
      ctx.lineTo(6, -15);
      ctx.closePath();
      ctx.fill();
    } else {
      ctx.strokeStyle = a.palette.body;
      ctx.lineWidth = 2;
      ctx.beginPath();
      ctx.moveTo(0, -15);
      ctx.lineTo(0, -21);
      ctx.stroke();
      ctx.fillStyle = a.mood === 'happy' ? '#10b981' : '#38bdf8';
      ctx.beginPath();
      ctx.arc(0, -22, 2.8, 0, Math.PI * 2);
      ctx.fill();
    }
    ctx.restore();

    // Name tag below feet
    ctx.fillStyle = dark ? '#cbd5e1' : '#334155';
    ctx.font = '600 10px ui-monospace, monospace';
    ctx.textAlign = 'center';
    ctx.fillText(a.id, x, y + 24);

    // Floating speech bubble
    if (a.bubble && a.bubbleTimer > 0) {
      const alpha = Math.min(1, a.bubbleTimer / 0.5);
      ctx.save();
      ctx.globalAlpha = alpha;
      ctx.font = '500 10px ui-sans-serif, system-ui, sans-serif';
      const txt = a.bubble.length > 22 ? a.bubble.slice(0, 21) + '…' : a.bubble;
      const tw = ctx.measureText(txt).width + 12;
      const bx = Math.max(8, Math.min(width - tw - 8, x - tw / 2));
      const by = Math.max(6, jumpY - 42);
      ctx.fillStyle = dark ? 'rgba(15, 23, 42, 0.92)' : 'rgba(255, 255, 255, 0.96)';
      ctx.strokeStyle = a.palette.body;
      ctx.lineWidth = 1.2;
      roundRect(ctx, bx, by, tw, 18, 7);
      ctx.fill();
      ctx.stroke();
      ctx.fillStyle = dark ? '#f8fafc' : '#0f172a';
      ctx.textAlign = 'center';
      ctx.fillText(txt, bx + tw / 2, by + 12);
      ctx.restore();
    }
  }

  function drawParticles() {
    for (const p of particles) {
      ctx.save();
      ctx.globalAlpha = Math.max(0, p.life / p.maxLife);
      ctx.fillStyle = p.color;
      if (p.kind === 'confetti') {
        ctx.fillRect(p.x, p.y, p.r, p.r * 1.4);
      } else {
        ctx.beginPath();
        ctx.arc(p.x, p.y, p.r, 0, Math.PI * 2);
        ctx.fill();
      }
      ctx.restore();
    }
  }

  function renderFrame(now) {
    const dt = Math.min(0.05, (now - lastTime) / 1000) * speedMul;
    lastTime = now;
    if (!paused) step(dt);

    const dark = isDarkTheme();
    drawBackground(dark);
    drawStations(dark);
    drawPackets();

    // Depth-sort agents by Y so front agents overlap back agents naturally
    const sorted = Array.from(agents.values()).sort((a, b) => a.y - b.y);
    for (const a of sorted) drawAgent(a, dark);
    drawParticles();

    requestAnimationFrame(renderFrame);
  }

  canvas.addEventListener('click', (e) => {
    const rect = canvas.getBoundingClientRect();
    const cx = e.clientX - rect.left;
    const cy = e.clientY - rect.top;

    // Check if user clicked an agent
    let hit = null;
    for (const a of agents.values()) {
      if (Math.hypot(a.x - cx, (a.y - a.jumpH) - cy) <= 22) {
        hit = a;
        break;
      }
    }
    if (hit) {
      selectedAgentId = hit.id;
      hit.jumpH = 18;
      hit.mood = 'happy';
      hit.bubble = hit.task ? `${hit.task}` : `Hi! I'm ${hit.id} 👋`;
      hit.bubbleTimer = 3.5;
      spawnConfetti(hit.x, hit.y - 8, 8);
      if (infoEl) {
        const inspector = document.getElementById('stageInspector');
        if (inspector) {
          inspector.replaceChildren();
          const addChip = (label, value, strong) => {
            const chip = document.createElement('span');
            chip.className = 'stage-kpi';
            chip.textContent = label + ' ';
            const val = document.createElement(strong ? 'strong' : 'span');
            val.textContent = String(value);
            chip.appendChild(val);
            inspector.appendChild(chip);
          };
          addChip('Agent', hit.id, true);
          addChip('Role', hit.role, false);
          addChip('Status', hit.status, true);
          addChip('Station', hit.station, false);
          addChip('Calls', hit.calls, true);
          addChip('Errors', hit.errors, hit.errors > 0);
          if (hit.task) addChip('Task', hit.task, false);
        } else {
          infoEl.textContent = `${hit.id} (${hit.role}) · ${hit.status} · station: ${hit.station} · calls: ${hit.calls} · errors: ${hit.errors}`;
        }
      }
      return;
    }

    // Otherwise beckon nearest agent to hop over and wave!
    let nearest = null;
    let bestD = Infinity;
    for (const a of agents.values()) {
      const d = Math.hypot(a.x - cx, a.y - cy);
      if (d < bestD) { bestD = d; nearest = a; }
    }
    if (nearest) {
      nearest.tx = Math.max(32, Math.min(width - 32, cx));
      nearest.ty = Math.max(54, Math.min(height - 28, cy));
      nearest.bubble = '👋 Coming!';
      nearest.bubbleTimer = 2.6;
      nearest.mood = 'happy';
      spawnDust(cx, cy, '#6366f1');
    }
  });

  if (modeBtn) {
    modeBtn.addEventListener('click', () => {
      forceDemo = !forceDemo;
      syncAgentRoster();
    });
  }
  if (speedBtn) {
    speedBtn.addEventListener('click', () => {
      speedMul = speedMul === 1 ? 2 : 1;
      speedBtn.textContent = `${speedMul}x`;
    });
  }
  if (partyBtn) {
    partyBtn.addEventListener('click', triggerParty);
  }
  if (pauseBtn) {
    pauseBtn.textContent = paused ? 'Play' : 'Pause';
    pauseBtn.addEventListener('click', () => {
      paused = !paused;
      pauseBtn.textContent = paused ? 'Play' : 'Pause';
    });
  }

  window.addEventListener('resize', resize);
  resize();
  syncAgentRoster();
  pollSwarm();
  setInterval(pollSwarm, 2500);
  requestAnimationFrame(renderFrame);
}

if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', initAgentStage);
} else {
  initAgentStage();
}
