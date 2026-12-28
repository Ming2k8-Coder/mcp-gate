(() => {
  'use strict';

  const meta = document.querySelector('meta[name="mcp-gate-admin"]');
  const ADMIN = meta ? meta.content : '';
  let reveal = false;
  let realMcpUrl = '';
  let tunCfgDirty = false;
  let allowedCmds = [];
  let allowlistFilter = '';
  let editingCmdIdx = null;
  let allowlistSaving = false;
  let lastAllowlistRenderKey = '';

  const $ = (id) => document.getElementById(id);
  const THEME_KEY = 'mcp-gate-theme';
  const colorSchemeMedia = window.matchMedia('(prefers-color-scheme: dark)');

  function effectiveTheme() {
    const saved = document.documentElement.dataset.theme;
    if (saved === 'dark' || saved === 'light') return saved;
    return colorSchemeMedia.matches ? 'dark' : 'light';
  }

  function syncThemeBtn() {
    const mode = effectiveTheme();
    const label = mode === 'dark' ? 'Dark' : 'Light';
    const title = mode === 'dark' ? 'Switch to light theme' : 'Switch to dark theme';
    ['themeBtn', 'themeBtnMobile'].forEach((id) => {
      const btn = $(id);
      if (!btn) return;
      btn.textContent = label;
      btn.title = title;
    });
  }

  function initTheme() {
    try {
      const saved = localStorage.getItem(THEME_KEY);
      if (saved === 'dark' || saved === 'light') {
        document.documentElement.dataset.theme = saved;
      }
    } catch (_) {}
    syncThemeBtn();
  }

  function toggleTheme() {
    const next = effectiveTheme() === 'dark' ? 'light' : 'dark';
    document.documentElement.dataset.theme = next;
    try {
      localStorage.setItem(THEME_KEY, next);
    } catch (_) {}
    syncThemeBtn();
  }

  function esc(s) {
    return String(s ?? '').replace(/[&<>"']/g, (c) => ({
      '&': '&amp;',
      '<': '&lt;',
      '>': '&gt;',
      '"': '&quot;',
      "'": '&#39;',
    }[c]));
  }

  function hdrs(json) {
    return json
      ? { 'Content-Type': 'application/json', 'X-MCP-Gate-Admin': ADMIN }
      : { 'X-MCP-Gate-Admin': ADMIN };
  }

  function renderUrl() {
    const el = $('mcpUrl');
    if (!realMcpUrl) {
      el.value = '(waiting for tunnel URL...)';
      return;
    }
    el.value = reveal
      ? realMcpUrl
      : realMcpUrl.replace(/(\/mcp\/)[^/?#]+/, '$1••••••••••••');
  }

  function toggleReveal() {
    reveal = !reveal;
    $('revealBtn').textContent = reveal ? 'Hide' : 'Show';
    renderUrl();
  }

  function flashBtn(btn, label, variant) {
    if (!btn) return;
    const orig = btn.dataset.orig || btn.textContent;
    btn.dataset.orig = orig;
    if (btn._flashTimer) clearTimeout(btn._flashTimer);
    btn.classList.remove('btn-saved', 'btn-error');
    if (variant === 'saved') btn.classList.add('btn-saved');
    if (variant === 'error') btn.classList.add('btn-error');
    btn.textContent = label;
    btn._flashTimer = setTimeout(() => {
      btn.textContent = orig;
      btn.classList.remove('btn-saved', 'btn-error');
      btn._flashTimer = null;
    }, 1600);
  }

  async function copyText(text, btn) {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      flashBtn(btn, 'Copied!');
    } catch (_) {
      const ta = document.createElement('textarea');
      ta.value = text;
      document.body.appendChild(ta);
      ta.select();
      document.execCommand('copy');
      document.body.removeChild(ta);
      flashBtn(btn, 'Copied!');
    }
  }

  function copyLink(btn) {
    copyText(realMcpUrl, btn);
  }

  function copyToken(btn) {
    const m = realMcpUrl.match(/\/mcp\/([^/?#]+)/);
    if (!m) return;
    copyText(decodeURIComponent(m[1]), btn);
  }

  function fmtUptime(s) {
    if (s < 60) return s + 's';
    if (s < 3600) return Math.floor(s / 60) + 'm ' + (s % 60) + 's';
    return Math.floor(s / 3600) + 'h ' + Math.floor((s % 3600) / 60) + 'm';
  }

  function fmtTime(iso) {
    if (!iso) return '';
    const dt = new Date(iso);
    if (Number.isNaN(dt.getTime())) return String(iso).slice(11, 19);
    return dt.toLocaleTimeString('en-GB', { hour12: false });
  }

  function fmtDuration(c) {
    if (typeof c.us === 'number' && c.us > 0 && c.us < 1000) {
      return c.us + 'µs';
    }
    if (typeof c.us === 'number' && c.us >= 1000 && c.us < 10000) {
      return (c.us / 1000).toFixed(1) + 'ms';
    }
    return (c.ms || 0) + 'ms';
  }

  function fmtTokens(c) {
    if (typeof c.accessTokens === 'number' || typeof c.refreshTokens === 'number') {
      return (c.accessTokens || 0) + 'A / ' + (c.refreshTokens || 0) + 'R';
    }
    return String(c.tokens ?? 0);
  }

  async function setTunnel(mode) {
    realMcpUrl = '';
    renderUrl();
    const r = await fetch('/api/set-tunnel', {
      method: 'POST',
      headers: hdrs(true),
      body: JSON.stringify({ mode }),
    });
    const d = await r.json();
    $('tunErr').textContent = d.success ? '' : (d.error || 'Failed');
    tick();
  }

  async function saveTunnelConfig(btn) {
    const publicUrl = $('publicUrlInput').value.trim();
    const cloudflareTunnel = $('cfTunnelInput').value.trim();
    const orig = btn ? (btn.dataset.orig || btn.textContent) : '';
    if (btn) {
      btn.dataset.orig = orig;
      btn.disabled = true;
      btn.textContent = 'Saving...';
    }
    try {
      const r = await fetch('/api/set-tunnel', {
        method: 'POST',
        headers: hdrs(true),
        body: JSON.stringify({ publicUrl, cloudflareTunnel }),
      });
      const d = await r.json();
      $('tunErr').textContent = d.success ? '' : (d.error || 'Failed');
      if (d.success) {
        tunCfgDirty = false;
        flashBtn(btn, 'Saved!', 'saved');
      } else {
        flashBtn(btn, 'Failed', 'error');
      }
      tick();
    } catch (err) {
      $('tunErr').textContent = err && err.message ? err.message : 'Failed to save tunnel config';
      flashBtn(btn, 'Failed', 'error');
    } finally {
      if (btn) btn.disabled = false;
    }
  }

  async function addWorkspace(overridePath) {
    const p = (overridePath || $('projectPath').value).trim();
    const name = overridePath ? '' : $('wsName').value.trim();
    if (!p) return;
    const r = await fetch('/api/workspaces', {
      method: 'POST',
      headers: hdrs(true),
      body: JSON.stringify({ name, path: p }),
    });
    const d = await r.json();
    $('projMsg').textContent = d.success ? '' : (d.error || 'Failed');
    if (d.success && !overridePath) {
      $('wsName').value = '';
      $('projectPath').value = '';
    }
    tick();
  }

  async function removeWorkspace(name) {
    if (!name) return;
    const r = await fetch('/api/workspaces/remove', {
      method: 'POST',
      headers: hdrs(true),
      body: JSON.stringify({ name }),
    });
    const d = await r.json();
    $('projMsg').textContent = d.success ? '' : (d.error || 'Failed');
    tick();
  }

  async function addSkillsDir() {
    const p = $('skillsDirInput').value.trim();
    if (!p) return;
    const r = await fetch('/api/skills-dirs', {
      method: 'POST',
      headers: hdrs(true),
      body: JSON.stringify({ path: p }),
    });
    const d = await r.json();
    $('skillsMsg').textContent = d.success ? '' : (d.error || 'Failed');
    if (d.success) $('skillsDirInput').value = '';
    tick();
  }

  async function removeSkillsDir(p) {
    if (!p) return;
    const r = await fetch('/api/skills-dirs/remove', {
      method: 'POST',
      headers: hdrs(true),
      body: JSON.stringify({ path: p }),
    });
    const d = await r.json();
    $('skillsMsg').textContent = d.success ? '' : (d.error || 'Failed');
    tick();
  }

  async function saveSetting(key, val) {
    const body = {};
    body[key] = val;
    await fetch('/api/settings', {
      method: 'POST',
      headers: hdrs(true),
      body: JSON.stringify(body),
    });
    tick();
  }

  async function confirmToggle(el, key, val, msg) {
    if (val && !confirm(msg)) {
      el.checked = false;
      return;
    }
    await saveSetting(key, val);
  }

  function isValidCmdName(name) {
    return !!name && !/[\s/\\]/.test(name);
  }

  function setAllowlistErr(msg) {
    const el = $('allowlistErr');
    if (el) el.textContent = msg || '';
  }

  function renderAllowlist(force) {
    const box = $('allowlistChips');
    if (!box) return;
    const q = allowlistFilter.trim().toLowerCase();
    const key = JSON.stringify(allowedCmds) + '|' + q + '|' + String(editingCmdIdx);
    if (!force && key === lastAllowlistRenderKey) return;
    lastAllowlistRenderKey = key;

    const visible = [];
    for (let i = 0; i < allowedCmds.length; i++) {
      const cmd = allowedCmds[i];
      if (!q || cmd.toLowerCase().includes(q)) {
        visible.push({ cmd, idx: i });
      }
    }

    const pill = $('allowlistCountPill');
    if (pill) {
      pill.textContent = q
        ? visible.length + ' / ' + allowedCmds.length + ' commands'
        : allowedCmds.length + ' command' + (allowedCmds.length === 1 ? '' : 's');
    }

    if (!visible.length) {
      box.innerHTML = '<div class="muted cmd-empty">' +
        (allowedCmds.length ? 'No commands match "' + esc(allowlistFilter.trim()) + '".' : 'No commands in allowlist.') +
        '</div>';
      return;
    }

    box.innerHTML = visible.map(({ cmd, idx }) => {
      if (editingCmdIdx === idx) {
        return '<span class="cmd-chip editing" data-cmd-idx="' + idx + '">' +
          '<input type="text" class="cmd-chip-edit mono" data-cmd-edit="' + idx + '" value="' + esc(cmd) + '" aria-label="Rename command ' + esc(cmd) + '">' +
          '</span>';
      }
      return '<span class="cmd-chip" data-cmd-idx="' + idx + '">' +
        '<button type="button" class="cmd-chip-name mono" data-cmd-start-edit="' + idx + '" title="Click to rename">' + esc(cmd) + '</button>' +
        '<button type="button" class="cmd-chip-rm" data-cmd-remove="' + idx + '" aria-label="Remove ' + esc(cmd) + '" title="Remove">×</button>' +
        '</span>';
    }).join('');

    if (editingCmdIdx !== null) {
      const inp = box.querySelector('input[data-cmd-edit]');
      if (inp) {
        inp.focus();
        inp.select();
      }
    }
  }

  async function persistAllowlist(nextList, prevList) {
    allowlistSaving = true;
    allowedCmds = nextList;
    renderAllowlist(true);
    try {
      const r = await fetch('/api/settings', {
        method: 'POST',
        headers: hdrs(true),
        body: JSON.stringify({ allowedCommands: nextList }),
      });
      if (!r.ok) {
        let msg = 'HTTP ' + r.status;
        try {
          const d = await r.json();
          if (d && d.error) msg = d.error;
        } catch (_) {}
        throw new Error(msg);
      }
      const d = await r.json();
      if (Array.isArray(d.allowedCommands)) {
        allowedCmds = d.allowedCommands;
      }
      renderAllowlist(true);
      return true;
    } catch (err) {
      if (prevList) {
        allowedCmds = prevList;
        renderAllowlist(true);
      }
      setAllowlistErr(err && err.message ? err.message : 'Failed to save allowlist');
      return false;
    } finally {
      allowlistSaving = false;
    }
  }

  async function addAllowlistCommands() {
    const inp = $('allowlistAddInput');
    if (!inp) return;
    const raw = inp.value;
    const tokens = raw.split(/[\s,;]+/).map((s) => s.trim()).filter(Boolean);
    if (!tokens.length) return;

    const existing = new Set(allowedCmds);
    const added = [];
    const invalid = [];
    const dupes = [];
    for (const tok of tokens) {
      if (!isValidCmdName(tok)) {
        invalid.push(tok);
      } else if (existing.has(tok)) {
        dupes.push(tok);
      } else {
        existing.add(tok);
        added.push(tok);
      }
    }

    if (!added.length) {
      const msgs = [];
      if (invalid.length) msgs.push('Invalid base name(s): ' + invalid.join(', '));
      if (dupes.length) msgs.push('Already in allowlist: ' + dupes.join(', '));
      setAllowlistErr(msgs.join(' · '));
      return;
    }

    const prev = allowedCmds.slice();
    const next = allowedCmds.concat(added);
    const ok = await persistAllowlist(next, prev);
    if (ok) {
      inp.value = '';
      const notes = [];
      if (invalid.length) notes.push('Skipped invalid: ' + invalid.join(', '));
      if (dupes.length) notes.push('Skipped duplicate: ' + dupes.join(', '));
      setAllowlistErr(notes.join(' · '));
      flashBtn($('addAllowlistBtn'), 'Added!', 'saved');
    }
  }

  async function removeAllowlistCommand(idx) {
    if (idx < 0 || idx >= allowedCmds.length) return;
    editingCmdIdx = null;
    setAllowlistErr('');
    const prev = allowedCmds.slice();
    const next = allowedCmds.filter((_, i) => i !== idx);
    await persistAllowlist(next, prev);
  }

  function startEditAllowlistCommand(idx) {
    if (idx < 0 || idx >= allowedCmds.length) return;
    setAllowlistErr('');
    editingCmdIdx = idx;
    renderAllowlist(true);
  }

  function cancelEditAllowlistCommand() {
    if (editingCmdIdx === null) return;
    editingCmdIdx = null;
    renderAllowlist(true);
  }

  async function commitEditAllowlistCommand(idx, rawVal) {
    if (editingCmdIdx !== idx) return;
    editingCmdIdx = null;
    const nextName = String(rawVal || '').trim();
    const prevName = allowedCmds[idx];
    if (!nextName || nextName === prevName) {
      renderAllowlist(true);
      return;
    }
    if (!isValidCmdName(nextName)) {
      setAllowlistErr('Invalid command name "' + nextName + '" (base name only, no spaces or slashes).');
      renderAllowlist(true);
      return;
    }
    if (allowedCmds.some((c, i) => i !== idx && c === nextName)) {
      setAllowlistErr('"' + nextName + '" is already in the allowlist.');
      renderAllowlist(true);
      return;
    }
    setAllowlistErr('');
    const prev = allowedCmds.slice();
    const next = allowedCmds.slice();
    next[idx] = nextName;
    await persistAllowlist(next, prev);
  }

  async function resetAllowlistDefaults(btn) {
    if (!confirm('Reset Command Allowlist to default commands?')) return;
    editingCmdIdx = null;
    allowlistSaving = true;
    setAllowlistErr('');
    try {
      const r = await fetch('/api/settings', {
        method: 'POST',
        headers: hdrs(true),
        body: JSON.stringify({ resetAllowedCommands: true }),
      });
      if (!r.ok) throw new Error('HTTP ' + r.status);
      const d = await r.json();
      allowedCmds = Array.isArray(d.allowedCommands) ? d.allowedCommands : [];
      allowlistFilter = '';
      if ($('allowlistFilterInput')) $('allowlistFilterInput').value = '';
      renderAllowlist(true);
      flashBtn(btn, 'Reset!', 'saved');
    } catch (err) {
      setAllowlistErr(err && err.message ? err.message : 'Failed to reset allowlist');
      flashBtn(btn, 'Failed', 'error');
    } finally {
      allowlistSaving = false;
    }
  }

  async function stopJob(id) {
    await fetch('/api/stop-job', {
      method: 'POST',
      headers: hdrs(true),
      body: JSON.stringify({ id }),
    });
    tick();
  }

  async function revokeClient(id) {
    await fetch('/api/oauth/revoke', {
      method: 'POST',
      headers: hdrs(true),
      body: JSON.stringify({ clientId: id }),
    });
    tick();
  }

  async function tick() {
    try {
      const r = await fetch('/api/dashboard', { headers: hdrs(false) });
      if (!r.ok) throw new Error('HTTP ' + r.status);
      const d = await r.json();

      $('statusDot').className = 'dot';
      $('statusText').textContent = 'ONLINE v' + d.version;
      $('uptimePill').textContent = 'Uptime: ' + fmtUptime(d.uptimeSec);

      $('jailBanner').style.display = d.skipJail ? 'block' : 'none';
      $('rawBanner').style.display = (d.shellEnabled && d.allowRawShell) ? 'block' : 'none';

      realMcpUrl = d.mcpUrl || d.localMcpUrl || '';
      renderUrl();
      const pubIn = $('publicUrlInput');
      if (pubIn && !tunCfgDirty && document.activeElement !== pubIn) pubIn.value = d.staticPublicUrl || '';
      const cfIn = $('cfTunnelInput');
      if (cfIn && !tunCfgDirty && document.activeElement !== cfIn) cfIn.value = d.cloudflareTunnel || '';
      if (d.configFile && $('cfgFilePath')) $('cfgFilePath').textContent = d.configFile;
      $('tunErr').textContent = d.tunnelError || '';
      $('tunCF').classList.toggle('active', d.tunnelMode === 'cloudflare');
      $('tunTS').classList.toggle('active', d.tunnelMode === 'funnel');
      $('tunNone').classList.toggle('active', d.tunnelMode === 'none');

      $('stTools').textContent = d.toolsCount;
      $('stCalls').textContent = d.totalCalls;
      $('stErrors').textContent = d.totalErrors;
      $('stSessions').textContent = d.sseSessions;
      $('stClients').textContent = (d.oauthClients || []).length;
      if ($('stRespBytes')) $('stRespBytes').textContent = fmtBytes(d.totalRespBytes || 0);
      if ($('stTruncRate')) {
        const rate = d.totalCalls > 0 ? ((d.totalTruncated || 0) * 100 / d.totalCalls).toFixed(1) + '%' : '0%';
        $('stTruncRate').textContent = rate;
      }

      if ($('navWsBadge')) $('navWsBadge').textContent = (d.workspaces || []).length;
      if ($('navSkillsBadge')) $('navSkillsBadge').textContent = d.skillsCount || 0;

      // Per-tool telemetry breakdown table
      if ($('toolStatsBody')) {
        const entries = Object.entries(d.byTool || {}).sort((a, b) => (b[1].calls - a[1].calls) || a[0].localeCompare(b[0]));
        if ($('toolStatsPill')) $('toolStatsPill').textContent = entries.length + ' active tool(s)';
        $('toolStatsBody').innerHTML = entries.length ? entries.map(([name, st]) =>
          '<tr><td class="mono">' + esc(name) +
          '</td><td>' + st.calls +
          '</td><td class="' + (st.errors > 0 ? 'fail' : 'muted') + '">' + st.errors +
          '</td><td class="mono muted">' + esc(fmtBytes(st.totalRespBytes)) +
          '</td><td class="mono muted">' + esc(fmtBytes(st.maxRespBytes)) +
          '</td><td>' + (st.truncated > 0 ? '<span class="trunc-badge">' + st.truncated + '</span>' : '<span class="muted">0</span>') +
          '</td></tr>'
        ).join('') : '<tr><td colspan="6" class="muted">No tool calls recorded yet.</td></tr>';
      }

      $('togRO').checked = d.readOnly;
      $('togShell').checked = d.shellEnabled;
      if ($('togLSP')) $('togLSP').checked = !!d.lspEnabled;
      if ($('lspDesc')) {
        const avail = Object.values(d.lspAvailable || {});
        const active = (d.lspActive || []).map((x) => x.language + ':' + x.binary);
        const parts = [];
        if (avail.length) parts.push('Detected: ' + avail.join(', '));
        if (active.length) parts.push('Active: ' + active.join(', '));
        $('lspDesc').textContent = parts.length
          ? parts.join(' · ') + ' (idle auto-stop 5m).'
          : 'No language servers detected on PATH (gopls, vtsls, rust-analyzer, pyright, clangd).';
      }
      $('togRaw').checked = d.allowRawShell;
      $('togJail').checked = d.skipJail;

      const alState = $('allowlistStatePill');
      if (alState) {
        if (!d.shellEnabled) {
          alState.textContent = 'INACTIVE · SHELL OFF';
          alState.className = 'pill pill-muted';
          alState.style.display = '';
        } else if (d.allowRawShell) {
          alState.textContent = 'BYPASSED · RAW SHELL';
          alState.className = 'pill pill-warn';
          alState.style.display = '';
        } else {
          alState.style.display = 'none';
        }
      }

      if (!allowlistSaving && editingCmdIdx === null) {
        allowedCmds = Array.isArray(d.allowedCommands) ? d.allowedCommands.slice() : [];
        renderAllowlist(false);
      }

      const workspaces = d.workspaces || [];
      const wsPaths = new Set(workspaces.map((w) => w.path));
      $('wsModePill').textContent = d.workspaceRequired
        ? workspaces.length + ' · param required'
        : (workspaces.length === 1 ? '1 · optional' : '0 registered');

      $('wsList').innerHTML = workspaces.length ? workspaces.map((w) =>
        '<div class="ws-item">' +
          '<div class="ws-meta">' +
            '<span class="ws-badge mono">' + esc(w.name) + '</span>' +
            '<span class="ws-path mono" title="' + esc(w.path) + '">' + esc(w.path) + '</span>' +
          '</div>' +
          '<button class="danger ws-rm-btn" data-ws-remove="' + esc(w.name) + '"' +
          (workspaces.length <= 1 ? ' disabled title="Cannot remove the only workspace"' : '') +
          '>Remove</button>' +
        '</div>'
      ).join('') : '<div class="muted">No workspaces registered.</div>';

      const extraRecents = (d.recentProjects || []).filter((p) => !wsPaths.has(p)).slice(0, 4);
      $('recents').innerHTML = extraRecents.length ? extraRecents.map((p) =>
        '<button class="recent-btn" data-project="' + esc(p) + '"><span>' + esc(p) + '</span><span>+ ADD</span></button>'
      ).join('') : '';

      const skillsDirs = d.skillsDirs || [];
      $('skillsCountPill').textContent = (d.skillsCount || 0) + ' skill(s)';
      $('skillsDirsList').innerHTML = skillsDirs.length ? skillsDirs.map((p) =>
        '<div class="ws-item">' +
          '<div class="ws-meta"><span class="ws-path mono" title="' + esc(p) + '">' + esc(p) + '</span></div>' +
          '<button class="danger ws-rm-btn" data-skills-remove="' + esc(p) + '">Remove</button>' +
        '</div>'
      ).join('') : '<div class="muted">No skills directories configured.</div>';

      const pend = d.oauthPending || [];
      $('oauthPending').innerHTML = pend.length ? pend.map((p) =>
        '<div class="row pending-item"><span class="mono">' +
        esc(p.ClientName || p.ClientID) + ' → ' + esc(p.RedirectURI) + '</span></div>'
      ).join('') : '';

      const clients = d.oauthClients || [];
      $('oauthBody').innerHTML = clients.length ? clients.map((c) =>
        '<tr><td class="mono">' + esc(c.clientId) + '</td><td>' + esc(c.clientName || '-') +
        '</td><td>' + esc(c.authMethod) + '</td><td>' + esc(fmtTokens(c)) +
        '</td><td><button class="danger" data-revoke="' + esc(c.clientId) + '">Revoke</button></td></tr>'
      ).join('') : '<tr><td colspan="5" class="muted">No registered OAuth clients.</td></tr>';

      const jobs = d.jobs || [];
      const runningJobs = jobs.filter((j) => j.status === 'running').length;
      const jobsBadge = $('navJobsBadge');
      if (jobsBadge) {
        const badgeCount = runningJobs || jobs.length;
        jobsBadge.textContent = badgeCount;
        jobsBadge.style.display = badgeCount > 0 ? '' : 'none';
      }
      if ($('jobsCountPill')) $('jobsCountPill').textContent = runningJobs ? runningJobs + ' running' : jobs.length + ' job(s)';
      $('jobsBody').innerHTML = jobs.length ? jobs.map((j) =>
        '<tr><td class="mono">' + esc(j.id) + '</td><td class="mono muted">' + esc(j.workspace || '-') +
        '</td><td class="mono">' + esc(j.command) +
        '</td><td>' + esc(j.status) + '</td><td>' +
        (j.status === 'running'
          ? '<button class="danger" data-stop-job="' + esc(j.id) + '">Stop</button>'
          : '') +
        '</td></tr>'
      ).join('') : '<tr><td colspan="5" class="muted">No background jobs.</td></tr>';

      const lspActive = d.lspActive || [];
      if ($('lspCountPill')) $('lspCountPill').textContent = lspActive.length + ' active';
      if ($('lspBody')) {
        $('lspBody').innerHTML = lspActive.length ? lspActive.map((s) =>
          '<tr><td class="mono">' + esc(s.workspace) +
          '</td><td>' + esc(s.language) +
          '</td><td class="mono muted">' + esc(s.binary) +
          '</td><td class="muted">' + esc(fmtUptime(s.idleSec || 0)) +
          '</td></tr>'
        ).join('') : '<tr><td colspan="4" class="muted">No active LSP servers (enable LSP Diagnostics in Workspaces &amp; Security).</td></tr>';
      }

      function fmtBytes(n) {
        if (!n) return '-';
        if (n < 1024) return n + ' B';
        if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
        return (n / (1024 * 1024)).toFixed(2) + ' MB';
      }

      const calls = d.recentCalls || [];
      $('callsBody').innerHTML = calls.length ? calls.slice(0, 30).map((c) =>
        '<tr><td class="muted mono">' + esc(fmtTime(c.ts)) +
        '</td><td class="mono muted">' + esc(c.workspace || '-') +
        '</td><td class="mono">' + esc(c.tool) + '</td><td class="' +
        (c.ok ? 'ok' : 'fail') + '">' + (c.ok ? 'OK' : 'ERR') +
        '</td><td class="muted">' + esc(fmtDuration(c)) +
        '</td><td class="muted mono">' + esc(fmtBytes(c.respBytes)) +
        (c.truncated ? ' <span class="trunc-badge">TRUNC</span>' : '') +
        '</td><td class="muted mono">' +
        esc(c.detail || '') + '</td></tr>'
      ).join('') : '<tr><td colspan="7" class="muted">No tool calls yet.</td></tr>';
    } catch (_) {
      $('statusDot').className = 'dot err';
      $('statusText').textContent = 'DISCONNECTED';
    }
  }

  // Navigation tabs (sidebar on desktop, underline tabs on narrow screens)
  const TAB_ORDER = ['overview', 'security', 'skills', 'activity', 'swarm'];
  function setActiveTab(name, updateHash) {
    if (!TAB_ORDER.includes(name)) name = 'overview';
    document.querySelectorAll('.nav-item[data-tab]').forEach((btn) => {
      const on = btn.dataset.tab === name;
      btn.classList.toggle('active', on);
      btn.setAttribute('aria-selected', on ? 'true' : 'false');
    });
    document.querySelectorAll('.tab-panel[data-panel]').forEach((panel) => {
      panel.classList.toggle('active', panel.dataset.panel === name);
    });
    try { localStorage.setItem('mcp-gate-tab', name); } catch (_) {}
    if (updateHash && location.hash !== '#' + name) {
      history.replaceState(null, '', '#' + name);
    }
  }
  function initTabs() {
    const hashTab = (location.hash || '').replace(/^#/, '');
    let saved = '';
    try { saved = localStorage.getItem('mcp-gate-tab') || ''; } catch (_) {}
    setActiveTab(TAB_ORDER.includes(hashTab) ? hashTab : (TAB_ORDER.includes(saved) ? saved : 'overview'), false);
    document.querySelectorAll('.nav-item[data-tab]').forEach((btn) => {
      btn.addEventListener('click', () => setActiveTab(btn.dataset.tab, true));
    });
    window.addEventListener('hashchange', () => {
      const next = (location.hash || '').replace(/^#/, '');
      if (TAB_ORDER.includes(next)) setActiveTab(next, false);
    });
    window.addEventListener('keydown', (e) => {
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      const tag = (document.activeElement && document.activeElement.tagName) || '';
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return;
      const idx = parseInt(e.key, 10) - 1;
      if (idx >= 0 && idx < TAB_ORDER.length) setActiveTab(TAB_ORDER[idx], true);
    });
  }

  // Static event bindings
  $('themeBtn').addEventListener('click', toggleTheme);
  if ($('themeBtnMobile')) $('themeBtnMobile').addEventListener('click', toggleTheme);
  if (colorSchemeMedia.addEventListener) {
    colorSchemeMedia.addEventListener('change', syncThemeBtn);
  }
  document.querySelectorAll('[data-tunnel]').forEach((btn) => {
    btn.addEventListener('click', () => setTunnel(btn.dataset.tunnel));
  });
  $('revealBtn').addEventListener('click', toggleReveal);
  $('copyTokBtn').addEventListener('click', (e) => copyToken(e.currentTarget));
  $('copyLinkBtn').addEventListener('click', (e) => copyLink(e.currentTarget));
  $('saveTunCfgBtn').addEventListener('click', (e) => saveTunnelConfig(e.currentTarget));
  $('publicUrlInput').addEventListener('input', () => { tunCfgDirty = true; });
  $('cfTunnelInput').addEventListener('input', () => { tunCfgDirty = true; });
  $('publicUrlInput').addEventListener('keydown', (e) => {
    if (e.key === 'Enter') saveTunnelConfig($('saveTunCfgBtn'));
  });
  $('cfTunnelInput').addEventListener('keydown', (e) => {
    if (e.key === 'Enter') saveTunnelConfig($('saveTunCfgBtn'));
  });
  $('addWsBtn').addEventListener('click', () => addWorkspace());
  $('projectPath').addEventListener('keydown', (e) => {
    if (e.key === 'Enter') addWorkspace();
  });
  $('wsName').addEventListener('keydown', (e) => {
    if (e.key === 'Enter') addWorkspace();
  });
  $('togRO').addEventListener('change', (e) => saveSetting('readOnly', e.target.checked));
  $('togShell').addEventListener('change', (e) => saveSetting('shellEnabled', e.target.checked));
  if ($('togLSP')) $('togLSP').addEventListener('change', (e) => saveSetting('lspEnabled', e.target.checked));
  $('togRaw').addEventListener('change', (e) =>
    confirmToggle(
      e.target,
      'allowRawShell',
      e.target.checked,
      'Enable Raw Shell (/bin/sh -c)? Any command can run on this machine.'
    )
  );
  $('togJail').addEventListener('change', (e) =>
    confirmToggle(
      e.target,
      'skipJail',
      e.target.checked,
      'Disable Folder Jail? AI clients will access your entire filesystem.'
    )
  );
  if ($('addAllowlistBtn')) $('addAllowlistBtn').addEventListener('click', addAllowlistCommands);
  if ($('allowlistAddInput')) {
    $('allowlistAddInput').addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        addAllowlistCommands();
      }
    });
  }
  if ($('allowlistFilterInput')) {
    $('allowlistFilterInput').addEventListener('input', (e) => {
      allowlistFilter = e.target.value || '';
      renderAllowlist(false);
    });
  }
  if ($('resetAllowlistBtn')) {
    $('resetAllowlistBtn').addEventListener('click', (e) => resetAllowlistDefaults(e.currentTarget));
  }
  if ($('allowlistChips')) {
    $('allowlistChips').addEventListener('click', (e) => {
      const rmBtn = e.target.closest('button[data-cmd-remove]');
      if (rmBtn) {
        removeAllowlistCommand(Number(rmBtn.dataset.cmdRemove));
        return;
      }
      const editBtn = e.target.closest('button[data-cmd-start-edit]');
      if (editBtn) {
        startEditAllowlistCommand(Number(editBtn.dataset.cmdStartEdit));
      }
    });
    $('allowlistChips').addEventListener('keydown', (e) => {
      const inp = e.target.closest('input[data-cmd-edit]');
      if (!inp) return;
      if (e.key === 'Enter') {
        e.preventDefault();
        commitEditAllowlistCommand(Number(inp.dataset.cmdEdit), inp.value);
      } else if (e.key === 'Escape') {
        e.preventDefault();
        cancelEditAllowlistCommand();
      }
    });
    $('allowlistChips').addEventListener('focusout', (e) => {
      const inp = e.target.closest('input[data-cmd-edit]');
      if (!inp) return;
      commitEditAllowlistCommand(Number(inp.dataset.cmdEdit), inp.value);
    });
  }
  $('addSkillsDirBtn').addEventListener('click', addSkillsDir);
  $('skillsDirInput').addEventListener('keydown', (e) => {
    if (e.key === 'Enter') addSkillsDir();
  });

  // Delegated listeners for dynamically rendered lists
  $('skillsDirsList').addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-skills-remove]');
    if (btn) removeSkillsDir(btn.dataset.skillsRemove);
  });
  $('wsList').addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-ws-remove]');
    if (btn) removeWorkspace(btn.dataset.wsRemove);
  });
  $('recents').addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-project]');
    if (btn) addWorkspace(btn.dataset.project);
  });
  $('oauthBody').addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-revoke]');
    if (btn) revokeClient(btn.dataset.revoke);
  });
  $('jobsBody').addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-stop-job]');
    if (btn) stopJob(btn.dataset.stopJob);
  });

  initTheme();
  initTabs();
  tick();
  setInterval(tick, 2000);
})();

// --- Swarm Tab (Live Diagram + Worker Pool + Board Queue) ---
(function initSwarmTab() {
  const adminMeta = document.querySelector('meta[name="mcp-gate-admin"]');
  const adminToken = adminMeta ? adminMeta.getAttribute('content') || '' : '';
  const headers = { 'Content-Type': 'application/json', 'X-MCP-Gate-Admin': adminToken };

  const esc = (s) => String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'
  }[c]));

  async function swarmAction(target, payload) {
    try {
      await fetch('/api/swarm/action', {
        method: 'POST',
        headers,
        body: JSON.stringify({ target, payload }),
      });
      await loadSwarm();
    } catch (_) {}
  }

  async function loadSwarm() {
    if (!document.getElementById('tab-swarm')) return;
    try {
      const res = await fetch('/api/swarm', { headers: { 'X-MCP-Gate-Admin': adminToken } });
      if (!res.ok) return;
      const data = await res.json();
      const board = data.board || {};
      const counts = board.counts || {};
      const tasks = Array.isArray(board.tasks) ? board.tasks : [];
      const worker = data.worker || {};
      const workers = Array.isArray(worker.workers) ? worker.workers : [];

      const setTxt = (id, v) => { const el = document.getElementById(id); if (el) el.textContent = String(v); };
      setTxt('swPending', counts.pending || 0);
      setTxt('swClaimed', counts.claimed || 0);
      setTxt('swDone', counts.done || 0);
      setTxt('swFailed', counts.failed || 0);
      setTxt('swWorkers', workers.length);
      setTxt('swCalls', worker.totalCalls || 0);
      setTxt('navSwarmBadge', (counts.pending || 0) + (counts.claimed || 0));
      setTxt('swPoolPill', workers.length + ' workers');
      setTxt('swBoardPill', tasks.length + ' tasks');
      const toolsEl = document.getElementById('stTools');
      setTxt('swHubSub', (toolsEl ? toolsEl.textContent : '0') + ' tools');

      const wNodes = document.getElementById('swWorkerNodes');
      if (wNodes) {
        wNodes.innerHTML = workers.length
          ? workers.slice(0, 8).map((w) => `<div class="swarm-node swarm-status-${esc(w.status)}"><div class="swarm-node-title">${esc(w.id)}</div><div class="swarm-node-sub">${esc(w.role)} · ${esc(w.status)} · ${w.calls || 0} calls</div></div>`).join('')
          : '<div class="swarm-node muted">No workers registered</div>';
      }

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
            swarmAction('worker_pool', payload);
          });
        });
      }

      const boardBody = document.getElementById('swBoardBody');
      if (boardBody) {
        boardBody.innerHTML = tasks.length
          ? tasks.map((t) => `<tr>
              <td><code>${esc(t.task)}</code></td>
              <td>${esc(t.area)}</td>
              <td>${esc(t.status)}</td>
              <td>${esc(t.agent || '-')}</td>
              <td><code>${esc(t.branch || '-')}</code></td>
              <td>${t.priority || 0}</td>
            </tr>`).join('')
          : '<tr><td colspan="6" class="muted">No tasks in board.</td></tr>';
      }
    } catch (_) {}
  }

  const refreshBtn = document.getElementById('swarmRefreshBtn');
  if (refreshBtn) refreshBtn.addEventListener('click', loadSwarm);
  const reapBtn = document.getElementById('swarmReapBtn');
  if (reapBtn) reapBtn.addEventListener('click', () => swarmAction('board', { action: 'reap' }));

  loadSwarm();
  setInterval(() => {
    const panel = document.getElementById('tab-swarm');
    if (panel && panel.classList.contains('active')) loadSwarm();
  }, 5000);
})();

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
      titleEl.textContent = 'mcp-gate Core';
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
  const adminMeta = document.querySelector('meta[name="mcp-gate-admin"]');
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
      const res = await fetch('/api/swarm', { headers: { 'X-MCP-Gate-Admin': adminToken } });
      if (!res.ok) return;
      const data = await res.json();
      const board = data.board || {};
      const events = Array.isArray(board.events) ? board.events : [];
      const workers = Array.isArray(data.worker?.workers) ? data.worker.workers : [];
      const tasks = Array.isArray(board.tasks) ? board.tasks : [];

      // Discover agents from both worker_pool and board events (e.g. join/say/claim)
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
  const adminMeta = document.querySelector('meta[name="mcp-gate-admin"]');
  const adminToken = adminMeta ? adminMeta.getAttribute('content') || '' : '';
  const headers = { 'Content-Type': 'application/json', 'X-MCP-Gate-Admin': adminToken };
  const esc = (s) => String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  const sessionTokens = new Map();

  async function loadLinks() {
    const body = document.getElementById('agentLinksBody');
    const pill = document.getElementById('agentLinksCountPill');
    if (!body) return;
    try {
      const res = await fetch('/api/agent-links', { headers: { 'X-MCP-Gate-Admin': adminToken } });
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
      const out = document.getElementById('agentLinkOut');
      const res = await fetch('/api/agent-links/generate', {
        method: 'POST', headers,
        body: JSON.stringify({ id, role })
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
  const adminMeta = document.querySelector('meta[name="mcp-gate-admin"]');
  const adminToken = adminMeta ? adminMeta.getAttribute('content') || '' : '';
  const headers = { 'Content-Type': 'application/json', 'X-MCP-Gate-Admin': adminToken };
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
