// --- Interactive Overview Diagram ---
(function initOverviewDiagram() {
  const diagram = document.getElementById('ovDiagram');
  const inspector = document.getElementById('ovInspector');
  if (!diagram || !inspector) return;

  const titleEl = document.getElementById('ovInsTitle');
  const bodyEl = document.getElementById('ovInsBody');
  const actionsEl = document.getElementById('ovInsActions');
  const closeBtn = document.getElementById('ovInsClose');

  const switchTab = (tab) => {
    const btn = document.querySelector(`.nav-item[data-tab="${tab}"]`);
    if (btn) btn.click();
  };

  function syncLabels() {
    const tools = document.getElementById('stTools')?.textContent || '0';
    const calls = document.getElementById('stCalls')?.textContent || '0';
    const status = document.getElementById('statusText')?.textContent || 'ready';
    const workers = document.getElementById('swWorkers')?.textContent || '0';
    const pending = document.getElementById('swPending')?.textContent || '0';
    const elT = document.getElementById('ovTunnelSub');
    const elH = document.getElementById('ovHubSub');
    const elS = document.getElementById('ovSwarmSub');
    if (elT) elT.textContent = status;
    if (elH) elH.textContent = `${tools} tools · ${calls} calls`;
    if (elS && !elS.dataset.orchManaged) elS.textContent = `${workers} workers · ${pending} pending`;
  }

  function showNode(key) {
    diagram.querySelectorAll('.ov-node').forEach((n) => n.classList.toggle('selected', n.getAttribute('data-ov-node') === key));
    actionsEl.innerHTML = '';
    if (key === 'tunnel') {
      titleEl.textContent = 'Endpoint / Tunnel';
      bodyEl.textContent = `Status: ${document.getElementById('statusText')?.textContent || 'unknown'}. Manage Cloudflare / Tailscale Funnel / Local mode below.`;
      const b = document.createElement('button');
      b.type = 'button'; b.textContent = 'Open Workspaces';
      b.onclick = () => switchTab('security');
      actionsEl.appendChild(b);
    } else if (key === 'hub') {
      titleEl.textContent = 'swarm-gate Core';
      bodyEl.textContent = `${document.getElementById('stTools')?.textContent || '0'} tools · ${document.getElementById('stCalls')?.textContent || '0'} calls · ${document.getElementById('stErrors')?.textContent || '0'} errors · ${document.getElementById('stRespBytes')?.textContent || '0 B'}.`;
      const b = document.createElement('button');
      b.type = 'button'; b.textContent = 'Jobs & Activity';
      b.onclick = () => switchTab('activity');
      actionsEl.appendChild(b);
    } else if (key === 'swarm') {
      titleEl.textContent = 'Swarm & Workers';
      bodyEl.textContent = `${document.getElementById('swWorkers')?.textContent || '0'} workers · ${document.getElementById('swPending')?.textContent || '0'} pending · ${document.getElementById('swClaimed')?.textContent || '0'} claimed · ${document.getElementById('swDone')?.textContent || '0'} done.`;
      const b = document.createElement('button');
      b.type = 'button'; b.textContent = 'Open Swarm Tab';
      b.onclick = () => switchTab('swarm');
      actionsEl.appendChild(b);
    } else if (key === 'security') {
      titleEl.textContent = 'Security & Tools';
      bodyEl.textContent = 'Manage folder jail, read-only mode, allowlist commands, and OAuth clients.';
      const b = document.createElement('button');
      b.type = 'button'; b.textContent = 'Open Security Tab';
      b.onclick = () => switchTab('security');
      actionsEl.appendChild(b);
    }
    inspector.hidden = false;
  }

  diagram.querySelectorAll('.ov-node').forEach((btn) => {
    btn.addEventListener('click', () => showNode(btn.getAttribute('data-ov-node')));
  });
  if (closeBtn) closeBtn.addEventListener('click', () => {
    inspector.hidden = true;
    diagram.querySelectorAll('.ov-node').forEach((n) => n.classList.remove('selected'));
  });

  syncLabels();
  setInterval(syncLabels, 3000);
})();

// --- Orchestra Auto-Discovery & Real-Event Packet Animation ---
(function initOrchestraPackets() {
  const adminMeta = document.querySelector('meta[name="swarm-gate-admin"]');
  const adminToken = adminMeta ? adminMeta.getAttribute('content') || '' : '';
  const knownAgents = new Set();
  let lastEventKey = '';
  let initialized = false;

  const firePacket = (id) => {
    const el = document.getElementById(id);
    if (!el) return;
    el.classList.remove('firing');
    void el.offsetWidth;
    el.classList.add('firing');
  };

  async function pollOrchestra() {
    try {
      const res = await fetch('/api/swarm', { headers: { 'X-Swarm-Gate-Admin': adminToken } });
      if (!res.ok) return;
      const data = await res.json();
      const board = data.board || {};
      const events = Array.isArray(board.events) ? board.events : [];
      const workers = Array.isArray(data.worker?.workers) ? data.worker.workers : [];
      const tasks = Array.isArray(board.tasks) ? board.tasks : [];

      const discovered = new Map();
      workers.forEach((w) => discovered.set(w.id, { id: w.id, role: w.role, status: w.status, calls: w.calls || 0 }));
      events.forEach((ev) => {
        if (ev.agent && !discovered.has(ev.agent)) {
          discovered.set(ev.agent, { id: ev.agent, role: ev.room || 'agent', status: 'idle', calls: 0 });
        }
      });

      let newestKey = '';
      if (events.length > 0) {
        const last = events[events.length - 1];
        newestKey = `${last.ts}|${last.agent}|${last.tag}|${last.msg}`;
      }

      if (events.length > 0 && (!initialized || newestKey !== lastEventKey)) {
        firePacket('orchPacket1');
        setTimeout(() => firePacket('orchPacket2'), 180);
      }
      lastEventKey = newestKey;
      initialized = true;

      const wNodes = document.getElementById('swWorkerNodes');
      if (wNodes && discovered.size > 0) {
        const esc = (s) => String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
        wNodes.innerHTML = [...discovered.values()].slice(0, 12).map((a) => {
          const isNew = !knownAgents.has(a.id);
          knownAgents.add(a.id);
          return `<div class="swarm-node swarm-status-${esc(a.status)}${isNew ? ' orch-new' : ''}"><div class="swarm-node-title">${esc(a.id)}</div><div class="swarm-node-sub">${esc(a.role)} · ${esc(a.status)}${a.calls ? ' · ' + a.calls + ' calls' : ''}</div></div>`;
        }).join('');
      }

      const ovS = document.getElementById('ovSwarmSub');
      if (ovS) {
        ovS.dataset.orchManaged = '1';
        ovS.textContent = `${discovered.size} agents · ${tasks.filter((t) => t.status === 'pending').length} pending`;
      }
    } catch (_) {}
  }

  pollOrchestra();
  setInterval(pollOrchestra, 3000);
})();

// --- Scoped Agent Links (Generate / Revoke) ---
(function initAgentLinks() {
  const adminMeta = document.querySelector('meta[name="swarm-gate-admin"]');
  const adminToken = adminMeta ? adminMeta.getAttribute('content') || '' : '';
  const headers = { 'Content-Type': 'application/json', 'X-Swarm-Gate-Admin': adminToken };
  const esc = (s) => String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  const sessionTokens = new Map();

  async function loadLinks() {
    const body = document.getElementById('agentLinksBody');
    const pill = document.getElementById('agentLinksCountPill');
    if (!body) return;
    try {
      const res = await fetch('/api/agent-links', { headers: { 'X-Swarm-Gate-Admin': adminToken } });
      if (!res.ok) return;
      const data = await res.json();
      const links = Array.isArray(data.links) ? data.links : [];
      if (pill) pill.textContent = links.length + ' links';
      body.innerHTML = links.length
        ? links.map((l) => {
            const tok = sessionTokens.get(l.id);
            const copyBtn = tok ? `<button type="button" data-copy-id="${esc(l.id)}">Copy Token</button>` : '';
            return `<tr>
              <td><code>${esc(l.id)}</code></td>
              <td>${esc(l.role || '-')}</td>
              <td>${esc((l.createdAt || '').replace('T', ' ').slice(0, 19))}</td>
              <td><div class="sw-actions">${copyBtn}<button type="button" data-revoke-id="${esc(l.id)}">Revoke</button></div></td>
            </tr>`;
          }).join('')
        : '<tr><td colspan="4" class="muted">No scoped links yet.</td></tr>';
      body.querySelectorAll('button[data-copy-id]').forEach((btn) => {
        btn.addEventListener('click', async () => {
          const tok = sessionTokens.get(btn.getAttribute('data-copy-id'));
          if (!tok) return;
          try {
            await navigator.clipboard.writeText(tok);
            btn.textContent = 'Copied!';
            setTimeout(() => { btn.textContent = 'Copy Token'; }, 1200);
          } catch (_) {}
        });
      });
      body.querySelectorAll('button[data-revoke-id]').forEach((btn) => {
        btn.addEventListener('click', async () => {
          const id = btn.getAttribute('data-revoke-id');
          sessionTokens.delete(id);
          await fetch('/api/agent-links/revoke', {
            method: 'POST', headers,
            body: JSON.stringify({ id })
          });
          loadLinks();
        });
      });
    } catch (_) {}
  }

  const genBtn = document.getElementById('genAgentLinkBtn');
  if (genBtn) {
    genBtn.addEventListener('click', async () => {
      const id = (document.getElementById('agentLinkIdInput')?.value || '').trim();
      const role = (document.getElementById('agentLinkRoleInput')?.value || '').trim();
      const readOnly = !!document.getElementById('agentLinkReadOnly')?.checked;
      const allowShell = document.getElementById('agentLinkAllowShell')?.checked !== false;
      const out = document.getElementById('agentLinkOut');
      const res = await fetch('/api/agent-links/generate', {
        method: 'POST', headers,
        body: JSON.stringify({ id, role, readOnly, allowShell })
      });
      const data = await res.json();
      if (out && data.ok) {
        sessionTokens.set(data.entry.id, data.token);
        const base = (document.getElementById('mcpUrl')?.value || '').split('?')[0];
        out.style.color = '#16a34a';
        out.textContent = `Token (${data.entry.id}): ${data.token}` + (base.startsWith('http') ? `  |  URL: ${base}?token=${data.token}` : '');
        loadLinks();
      }
    });
  }

  loadLinks();
})();

// --- Send to Gemini Web (with quick Resume button) ---
(function initGeminiSend() {
  const adminMeta = document.querySelector('meta[name="swarm-gate-admin"]');
  const adminToken = adminMeta ? adminMeta.getAttribute('content') || '' : '';
  const headers = { 'Content-Type': 'application/json', 'X-Swarm-Gate-Admin': adminToken };
  const out = document.getElementById('gemSendOut');

  async function sendPrompt(promptText) {
    const convId = (document.getElementById('gemConvIdInput')?.value || '').trim();
    const prompt = (promptText || document.getElementById('gemPromptInput')?.value || '').trim();
    if (!prompt) return;
    if (out) { out.style.color = ''; out.textContent = 'Sending...'; }
    try {
      const res = await fetch('/api/gemini/send', {
        method: 'POST', headers,
        body: JSON.stringify({ convId, prompt })
      });
      const data = await res.json();
      if (out) {
        if (res.ok && data.ok) {
          out.style.color = '#16a34a';
          out.textContent = `Sent (${data.bytes} bytes)`;
        } else {
          out.style.color = '#dc2626';
          out.textContent = data.error || 'Failed to send';
        }
      }
    } catch (err) {
      if (out) { out.style.color = '#dc2626'; out.textContent = String(err); }
    }
  }

  document.getElementById('gemSendBtn')?.addEventListener('click', () => sendPrompt());
  document.getElementById('gemResumeBtn')?.addEventListener('click', () => sendPrompt('Resume your current board task and continue from your last checkpoint.'));
})();
