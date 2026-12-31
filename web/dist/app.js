const state = {
  range: '1d',
  customStart: 0,
  customEnd: 0,
  stepSec: 300,
  view: 'detail',
  hideDirect: false,
  groupDomain: true,
  primaryTab: 'nodes',
  primaryQuery: '',
  primaryKey: '',
  primaryName: '',
  secondaryTab: 'hosts',
  secondaryQuery: '',
  secondaryKey: '',
  secondaryName: '',
  page: 'monitor',
  refreshSeq: 0,
  series: { total: true, down: true, up: true },
  lastTrend: [],
  refreshError: '',
  offlineWarn: false,
  lastUpdatedText: '',
  syncing: false,
  abortCtrl: null,
  refreshSec: 10
};

const MIN_REFRESH_SEC = 3;
const MAX_REFRESH_SEC = 3600;
let refreshTimer = null;

const tabNames = { devices: '设备', hosts: '目标主机', nodes: '代理', rules: '规则' };
const primaryTitles = { devices: '设备排行', hosts: '域名排行', nodes: '代理排行', rules: '规则排行' };
const protoColors = { 1: '#6366f1', 2: '#10b981', 3: '#f59e0b', 0: '#94a3b8' };

function shortIPv4(ip) {
  const s = String(ip || '').trim();
  const parts = s.split('.');
  if (parts.length === 4 && parts.every(p => /^\d{1,3}$/.test(p))) return `${parts[2]}.${parts[3]}`;
  return s;
}

function formatDeviceLabel(r) {
  const ip = r.key || '';
  const name = String(r.name || '').trim();
  const shortIP = shortIPv4(ip);
  if (name) return `${name} (${shortIP})`;
  return shortIP || ip;
}

function fmtBytes(n) {
  if (!n || n <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0; let v = n;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return (v >= 10 || i === 0 ? v.toFixed(0) : v.toFixed(1)) + ' ' + units[i];
}

function fmtCount(n) {
  if (!n) return '0';
  if (n >= 1000) return (n / 1000).toFixed(1) + 'K';
  return String(n);
}

function fmtStepText(sec, count) {
  let u = '每 1 分钟';
  if (sec >= 86400) u = '按天';
  else if (sec >= 3600) u = `每 ${Math.round(sec / 3600)} 小时`;
  else if (sec > 60) u = `每 ${Math.round(sec / 60)} 分钟`;
  return `${u} · ${count} 点`;
}

function fmtAxisTime(ts, showDate) {
  const d = new Date(ts * 1000);
  const pad = v => String(v).padStart(2, '0');
  const md = `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  if (state.stepSec >= 86400) return md;
  if (showDate) return `${md} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  if (state.stepSec < 3600) return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  return `${md} ${pad(d.getHours())}h`;
}

function fmtLocalInput(dateObj) {
  const pad = v => String(v).padStart(2, '0');
  return `${dateObj.getFullYear()}-${pad(dateObj.getMonth() + 1)}-${pad(dateObj.getDate())}T${pad(dateObj.getHours())}:${pad(dateObj.getMinutes())}`;
}

function esc(s) {
  return String(s || '').replace(/[&<>"']/g, c => ({ '&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;' }[c]));
}

async function fetchJSON(url, signal) {
  const ctrl = new AbortController();
  const onAbort = () => ctrl.abort();
  if (signal) {
    if (signal.aborted) ctrl.abort();
    else signal.addEventListener('abort', onAbort, { once: true });
  }
  const timer = setTimeout(() => ctrl.abort(), 12000);
  try {
    const res = await fetch(url, { signal: ctrl.signal });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    return await res.json();
  } catch (e) {
    if (signal?.aborted) throw e;
    throw e?.name === 'AbortError' ? new Error('请求超时') : e;
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener('abort', onAbort);
  }
}

function beginCycle() {
  state.abortCtrl?.abort();
  const ctrl = new AbortController();
  state.abortCtrl = ctrl;
  return { seq: ++state.refreshSeq, signal: ctrl.signal };
}

function fmtDuration(sec) {
  sec = Math.max(0, Math.round(sec || 0));
  if (sec < 60) return sec + ' 秒';
  if (sec < 3600) return Math.floor(sec / 60) + ' 分钟';
  if (sec < 86400) return Math.floor(sec / 3600) + ' 小时';
  return Math.floor(sec / 86400) + ' 天';
}

function fmtFullTime(ts) {
  const d = new Date(ts * 1000);
  const pad = v => String(v).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

function fmtSessionTime(ts) {
  const d = new Date(ts * 1000);
  const now = new Date();
  const pad = v => String(v).padStart(2, '0');
  const sameDay = d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate();
  if (sameDay) return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function fmtSessionRange(s) {
  const start = fmtSessionTime(s.start_ts);
  const end = s.is_closed ? fmtSessionTime(s.last_seen_ts) : '进行中';
  return `${start} → ${end}`;
}

function commonQS() {
  let qs = `range=${state.range}&hide_direct=${state.hideDirect ? 1 : 0}&group_domain=${state.groupDomain ? 1 : 0}`;
  if (state.range === 'custom' && state.customStart > 0 && state.customEnd > state.customStart) {
    qs += `&start=${state.customStart}&end=${state.customEnd}`;
  }
  return qs;
}

function polylinePath(coords) {
  if (!coords.length) return '';
  return 'M' + coords.map(c => `${c[0].toFixed(1)},${c[1].toFixed(1)}`).join(' L');
}

function renderTrend(points) {
  state.lastTrend = points || [];
  const box = document.getElementById('chart-box');
  const svg = document.getElementById('trend-svg');
  const tip = document.getElementById('trend-tip');
  const rawW = box.clientWidth || 900;
  const isNarrow = rawW < 480;
  const W = Math.max(300, rawW - 12);
  const H = Math.max(165, (box.clientHeight || 220) - 8);
  const padL = isNarrow ? 44 : 56, padR = 12, padT = 10, padB = 26;
  const cw = W - padL - padR;
  const ch = H - padT - padB;
  const baseY = padT + ch;

  svg.setAttribute('viewBox', `0 0 ${W} ${H}`);

  if (!points || !points.length) {
    svg.innerHTML = `<text x="${W/2}" y="${H/2}" text-anchor="middle" fill="#94a3b8" font-size="12.5">正在等待采样数据…</text>`;
    return;
  }

  let maxVal = 0;
  points.forEach(p => {
    if (state.series.total) {
      const tot = (p.upload_bytes || 0) + (p.download_bytes || 0);
      if (tot > maxVal) maxVal = tot;
    }
    if (state.series.down && (p.download_bytes || 0) > maxVal) maxVal = p.download_bytes;
    if (state.series.up && (p.upload_bytes || 0) > maxVal) maxVal = p.upload_bytes;
  });
  if (maxVal <= 0) maxVal = 1024;

  const n = points.length;
  const stepX = n > 1 ? cw / (n - 1) : 0;
  const firstDate = new Date(points[0].ts * 1000);
  const lastDate = new Date(points[n - 1].ts * 1000);
  const spansDays = (points[n - 1].ts - points[0].ts) >= 86400 || firstDate.toDateString() !== lastDate.toDateString();

  const totPts = points.map((p, i) => [padL + i * stepX, baseY - (((p.upload_bytes || 0) + (p.download_bytes || 0)) / maxVal) * ch]);
  const downPts = points.map((p, i) => [padL + i * stepX, baseY - ((p.download_bytes || 0) / maxVal) * ch]);
  const upPts = points.map((p, i) => [padL + i * stepX, baseY - ((p.upload_bytes || 0) / maxVal) * ch]);

  const totLine = polylinePath(totPts);
  const downLine = polylinePath(downPts);
  const upLine = polylinePath(upPts);
  const totArea = totLine + ` L${totPts[n - 1][0].toFixed(1)},${baseY} L${totPts[0][0].toFixed(1)},${baseY} Z`;

  const parts = [
    `<defs>
      <linearGradient id="grad-total" x1="0" y1="0" x2="0" y2="1">
        <stop offset="0%" stop-color="#6366f1" stop-opacity="0.22"/>
        <stop offset="100%" stop-color="#6366f1" stop-opacity="0.01"/>
      </linearGradient>
    </defs>`
  ];

  [0, 0.25, 0.5, 0.75, 1].forEach(frac => {
    const y = padT + ch * (1 - frac);
    parts.push(`<line x1="${padL}" y1="${y.toFixed(1)}" x2="${W - padR}" y2="${y.toFixed(1)}" stroke="${frac === 0 ? 'var(--border)' : 'rgba(148,163,184,0.18)'}" />`);
    if (frac === 0 || frac === 1) {
      parts.push(`<text x="${padL - 7}" y="${(y + 4).toFixed(1)}" text-anchor="end" fill="#64748b" font-size="10.5">${fmtBytes(maxVal * frac)}</text>`);
    }
  });

  const ticks = Math.min(isNarrow ? 3 : 5, n);
  for (let t = 0; t < ticks; t++) {
    const idx = ticks === 1 ? 0 : Math.round((t / (ticks - 1)) * (n - 1));
    const x = padL + idx * stepX;
    if (t > 0 && t < ticks - 1) {
      parts.push(`<line x1="${x.toFixed(1)}" y1="${padT}" x2="${x.toFixed(1)}" y2="${baseY}" stroke="rgba(148,163,184,0.22)" stroke-dasharray="3 3" />`);
    }
    const anchor = t === 0 ? 'start' : (t === ticks - 1 ? 'end' : 'middle');
    parts.push(`<text x="${x.toFixed(1)}" y="${H - 6}" text-anchor="${anchor}" fill="var(--muted)" font-size="10.5" font-weight="500">${fmtAxisTime(points[idx].ts, spansDays)}</text>`);
  }

  if (state.series.total) {
    parts.push(`<path d="${totArea}" fill="url(#grad-total)"/>`);
    parts.push(`<path d="${totLine}" fill="none" stroke="#6366f1" stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round"/>`);
  }
  if (state.series.down) {
    parts.push(`<path d="${downLine}" fill="none" stroke="#10b981" stroke-width="1.5" stroke-linejoin="round" stroke-linecap="round"/>`);
  }
  if (state.series.up) {
    parts.push(`<path d="${upLine}" fill="none" stroke="#0ea5e9" stroke-width="1.4" stroke-linejoin="round" stroke-linecap="round"/>`);
  }

  parts.push(`<line id="hover-line" x1="0" y1="${padT}" x2="0" y2="${baseY}" stroke="#94a3b8" stroke-width="1" stroke-dasharray="3 3" style="display:none"/>`);
  parts.push(`<circle id="hover-tot" r="4" fill="#6366f1" stroke="#fff" stroke-width="1.8" style="display:none"/>`);
  parts.push(`<circle id="hover-down" r="3.4" fill="#10b981" stroke="#fff" stroke-width="1.5" style="display:none"/>`);
  parts.push(`<circle id="hover-up" r="3.2" fill="#0ea5e9" stroke="#fff" stroke-width="1.5" style="display:none"/>`);
  parts.push(`<rect id="hover-overlay" x="${padL}" y="${padT}" width="${cw}" height="${ch}" fill="transparent" style="cursor:crosshair;touch-action:none"/>`);

  svg.innerHTML = parts.join('');

  const overlay = svg.querySelector('#hover-overlay');
  const hLine = svg.querySelector('#hover-line');
  const hTot = svg.querySelector('#hover-tot');
  const hDown = svg.querySelector('#hover-down');
  const hUp = svg.querySelector('#hover-up');

  function showAt(clientX) {
    const rect = box.getBoundingClientRect();
    const mx = clientX - rect.left;
    const idx = stepX > 0 ? Math.max(0, Math.min(n - 1, Math.round((mx - padL) / stepX))) : 0;
    const p = points[idx];
    const px = totPts[idx][0];
    const ty = state.series.total ? totPts[idx][1] : (state.series.down ? downPts[idx][1] : upPts[idx][1]);

    hLine.setAttribute('x1', px.toFixed(1));
    hLine.setAttribute('x2', px.toFixed(1));
    hLine.style.display = '';
    if (state.series.total) { hTot.setAttribute('cx', px.toFixed(1)); hTot.setAttribute('cy', totPts[idx][1].toFixed(1)); hTot.style.display = ''; } else { hTot.style.display = 'none'; }
    if (state.series.down) { hDown.setAttribute('cx', px.toFixed(1)); hDown.setAttribute('cy', downPts[idx][1].toFixed(1)); hDown.style.display = ''; } else { hDown.style.display = 'none'; }
    if (state.series.up) { hUp.setAttribute('cx', px.toFixed(1)); hUp.setAttribute('cy', upPts[idx][1].toFixed(1)); hUp.style.display = ''; } else { hUp.style.display = 'none'; }

    const tot = (p.upload_bytes || 0) + (p.download_bytes || 0);
    tip.innerHTML =
      `<strong>${fmtFullTime(p.ts).slice(0, 16)}</strong><br/>` +
      `总计：${fmtBytes(tot)}<br/>` +
      `下载：${fmtBytes(p.download_bytes)} · 上传：${fmtBytes(p.upload_bytes)}<br/>` +
      `代理：${fmtBytes(p.proxy_bytes)} · 直连：${fmtBytes(p.direct_bytes)}`;
    tip.style.display = 'block';

    let left = px + 14;
    if (left + 210 > rect.width) left = px - 210;
    tip.style.left = Math.max(8, left) + 'px';
    tip.style.top = Math.max(8, ty - 16) + 'px';
  }

  function hideTip() {
    hLine.style.display = 'none';
    hTot.style.display = 'none';
    hDown.style.display = 'none';
    hUp.style.display = 'none';
    tip.style.display = 'none';
  }

  overlay.addEventListener('mousemove', e => showAt(e.clientX));
  overlay.addEventListener('mouseleave', hideTip);
  overlay.addEventListener('touchstart', e => { if (e.touches[0]) showAt(e.touches[0].clientX); }, { passive: true });
  overlay.addEventListener('touchmove', e => { if (e.touches[0]) showAt(e.touches[0].clientX); }, { passive: true });
  overlay.addEventListener('touchend', hideTip);
}

function setLoading(on) {
  state.syncing = on;
  document.getElementById('load-bar').classList.toggle('active', on);
}

function updateBanner() {
  const el = document.getElementById('status-banner');
  const txt = document.getElementById('banner-text');
  if (state.refreshError) {
    el.className = 'banner error show';
    txt.textContent = state.refreshError;
  } else if (state.offlineWarn) {
    el.className = 'banner warn show';
    txt.textContent = 'mihomo 内核离线或数据长时间未同步，当前展示可能不是最新数据。';
  } else {
    el.className = 'banner';
    txt.textContent = '';
  }
}

async function runSafe(task, label) {
  const { seq, signal } = beginCycle();
  setLoading(true);
  try {
    await task(signal);
    if (seq !== state.refreshSeq) return;
    state.refreshError = '';
  } catch (e) {
    if (seq !== state.refreshSeq) return;
    console.error(`[${label}]`, e);
    state.refreshError = `${label}失败：${e?.message ?? e}，请检查监控后端或稍后重试。`;
  } finally {
    if (seq === state.refreshSeq) {
      updateBanner();
      setLoading(false);
    }
  }
}

async function refreshSelection() {
  const { seq, signal } = beginCycle();
  setLoading(true);
  const results = await Promise.allSettled([loadDrilldown(signal), loadSessions(signal)]);
  if (seq !== state.refreshSeq) return;
  const labels = ['命中分布', '连接明细'];
  const failed = results.flatMap((r, i) => (r.status === 'rejected' ? [labels[i]] : []));
  for (const r of results) if (r.status === 'rejected') console.error('[selection] 刷新失败:', r.reason);
  state.refreshError = failed.length
    ? `数据刷新失败（${failed.join('、')}），请检查监控后端或稍后重试。`
    : '';
  updateBanner();
  setLoading(false);
}

function showSkeletons() {
  const listEl = document.getElementById('primary-list');
  listEl.innerHTML = Array.from({ length: 6 }).map(() =>
    `<div class="sk-card"><div class="skeleton sk-line" style="width:72%"></div><div class="skeleton sk-line" style="width:46%"></div></div>`
  ).join('');
  const skRows = (cols) => Array.from({ length: 6 }).map(() =>
    `<tr><td colspan="${cols}"><div class="sk-row"><div class="skeleton sk-line"></div><div class="skeleton sk-line"></div></div></td></tr>`
  ).join('');
  document.getElementById('secondary-tbody').innerHTML = skRows(3);
  document.getElementById('session-tbody').innerHTML = skRows(3);
}

function updateSyncStatus(meta, serverNow) {
  const chip = document.getElementById('sync-chip');
  const el = document.getElementById('core-sync');
  chip.classList.remove('warn', 'bad');
  if (!meta.online) {
    el.textContent = '离线';
    chip.classList.add('bad');
    state.offlineWarn = true;
    return;
  }
  if (!meta.last_sync_ts) {
    el.textContent = '等待数据';
    chip.classList.add('warn');
    state.offlineWarn = true;
    return;
  }
  const lag = Math.max(0, (serverNow ?? Math.floor(Date.now() / 1000)) - meta.last_sync_ts);
  el.textContent = lag <= 2 ? '刚刚' : fmtDuration(lag) + '前';
  if (lag > 30) {
    chip.classList.add('bad');
    state.offlineWarn = true;
  } else if (lag > 10) {
    chip.classList.add('warn');
    state.offlineWarn = false;
  } else {
    state.offlineWarn = false;
  }
}

function renderSecondaryTabs() {
  const opts = ['devices', 'hosts', 'nodes', 'rules'].filter(t => t !== state.primaryTab);
  if (!opts.includes(state.secondaryTab)) state.secondaryTab = opts[0];
  document.getElementById('primary-title').textContent = primaryTitles[state.primaryTab] || '一级排行';
  document.getElementById('sec-col-name').textContent = tabNames[state.secondaryTab] || '目标';

  const el = document.getElementById('secondary-tabs');
  el.innerHTML = opts.map(t => `<button data-tab="${t}" class="${t === state.secondaryTab ? 'active' : ''}">${tabNames[t]}</button>`).join('');
  el.querySelectorAll('button').forEach(btn => {
    btn.addEventListener('click', () => {
      state.secondaryTab = btn.dataset.tab;
      state.secondaryKey = '';
      state.secondaryName = '';
      renderSecondaryTabs();
      void refreshSelection();
    });
  });
}

async function loadOverview(signal) {
  const data = await fetchJSON(`./api/overview?${commonQS()}`, signal);
  const m = data.meta ?? {};
  const sp = data.split ?? {};
  const trend = data.trend ?? [];
  state.stepSec = data.step || 300;

  const badge = document.getElementById('core-status');
  badge.textContent = m.online ? '运行中' : '离线';
  badge.className = 'pill' + (m.online ? '' : ' off');

  document.getElementById('core-ver').textContent = m.version || '--';
  document.getElementById('core-mem').textContent = fmtBytes(m.memory_bytes || 0);
  document.getElementById('core-conns').textContent = m.active_conns || 0;
  document.getElementById('core-rules').textContent = m.rule_count ? `${m.rule_groups || 0}组/${m.rule_count.toLocaleString()}` : '--';
  updateSyncStatus(m, data.now);
  updateBanner();

  const upBytes = state.hideDirect ? (sp.proxy_upload_bytes || 0) : (sp.upload_bytes || 0);
  const downBytes = state.hideDirect ? (sp.proxy_download_bytes || 0) : (sp.download_bytes || 0);
  const totalBytes = upBytes + downBytes;
  const upPct = totalBytes > 0 ? (upBytes * 100 / totalBytes).toFixed(1) : '0';
  const downPct = totalBytes > 0 ? (downBytes * 100 / totalBytes).toFixed(1) : '0';
  const rangeLabel = data.label ?? state.range;

  document.getElementById('kpi-range-label').textContent = state.hideDirect ? `${rangeLabel} · 仅代理` : rangeLabel;
  document.getElementById('kpi-total').textContent = fmtBytes(totalBytes);
  document.getElementById('kpi-up').textContent = fmtBytes(upBytes);
  document.getElementById('kpi-down').textContent = fmtBytes(downBytes);
  document.getElementById('kpi-total-sub').textContent = state.hideDirect
    ? `已隐藏直连 ${fmtBytes(sp.direct_bytes || 0)}`
    : `代理 ${fmtBytes(sp.proxy_bytes || 0)} · 直连 ${fmtBytes(sp.direct_bytes || 0)}`;
  document.getElementById('kpi-up-sub').textContent = `占总流量 ${upPct}%`;
  document.getElementById('kpi-down-sub').textContent = `占总流量 ${downPct}%`;

  document.getElementById('range-label').textContent = rangeLabel;
  document.getElementById('trend-sub').textContent = fmtStepText(state.stepSec, trend.length);
  document.getElementById('active-table').textContent = data.table || 'agg_minute';
  document.getElementById('info-table').textContent = data.table || 'agg_minute';
  document.getElementById('info-ver').textContent = m.version || '--';
  document.getElementById('info-mem').textContent = fmtBytes(m.memory_bytes || 0);
  document.getElementById('info-path').textContent = window.location.pathname || '/';

  const pRatio = (sp.proxy_ratio || 0).toFixed(1);
  document.getElementById('proxy-ratio').textContent = pRatio + '% 代理';
  document.getElementById('proxy-bar').style.width = pRatio + '%';
  document.getElementById('proxy-bytes').textContent = fmtBytes(sp.proxy_bytes || 0);
  document.getElementById('direct-bytes').textContent = fmtBytes(sp.direct_bytes || 0);
  document.getElementById('total-conns').textContent = fmtCount(sp.conns || 0) + ' 连接';

  const protos = data.proto ?? [];
  document.getElementById('proto-bar').innerHTML = protos.map(p =>
    `<div style="width:${(p.ratio || 0).toFixed(1)}%;background:${protoColors[p.id] || '#94a3b8'}"></div>`
  ).join('');
  document.getElementById('proto-legend').innerHTML = protos.map(p =>
    `<span><i class="dot" style="background:${protoColors[p.id] || '#94a3b8'}"></i>${esc(p.label)} ${(p.ratio || 0).toFixed(0)}%</span>`
  ).join('');

  renderTrend(trend);
}

async function loadPrimary(signal) {
  const data = await fetchJSON(`./api/ranking?${commonQS()}&tab=${state.primaryTab}&q=${encodeURIComponent(state.primaryQuery)}&limit=50`, signal);
  const countEl = document.getElementById('primary-count');
  countEl.textContent = state.primaryTab === 'hosts' && typeof data.total_count === 'number'
    ? `共 ${data.total_count.toLocaleString()} 个域名`
    : '';
  const items = data.items ?? [];
  const listEl = document.getElementById('primary-list');
  if (!items.length) {
    state.primaryKey = '';
    state.primaryName = '';
    state.secondaryKey = '';
    state.secondaryName = '';
    listEl.innerHTML = '<div class="empty">暂无匹配记录</div>';
    return;
  }
  const foundPrimary = items.some(it => it.key === state.primaryKey);
  if (!state.primaryKey || !foundPrimary) {
    state.primaryKey = items[0].key;
    state.primaryName = state.primaryTab === 'devices'
      ? formatDeviceLabel(items[0])
      : (items[0].name || items[0].key || '');
    state.secondaryKey = '';
    state.secondaryName = '';
  }
  const isDeviceTab = state.primaryTab === 'devices';
  listEl.innerHTML = items.map((r, i) => {
    const active = r.key === state.primaryKey ? ' active' : '';
    const label = isDeviceTab ? formatDeviceLabel(r) : (r.name || r.key || '');
    const title = isDeviceTab && r.name ? `${r.name} (${r.key})` : label;
    return `<div class="rank-card${active}" data-key="${esc(r.key)}" data-name="${esc(label)}">
      <div class="rc-top">
        <div class="rc-left">
          <span class="idx-badge">${i + 1}</span>
          <span class="rc-name" title="${esc(title)}">${esc(label)}</span>
        </div>
        <span class="rc-total">${fmtBytes(r.total_bytes)}</span>
      </div>
      <div class="rc-sub">
        <span>↑ ${fmtBytes(r.up_bytes)}</span>
        <span>↓ ${fmtBytes(r.down_bytes)}</span>
        <span>· ${fmtCount(r.conns)} 连接</span>
      </div>
    </div>`;
  }).join('');

  listEl.querySelectorAll('.rank-card').forEach(el => {
    el.addEventListener('click', () => {
      state.primaryKey = el.dataset.key;
      state.primaryName = el.dataset.name;
      state.secondaryKey = '';
      state.secondaryName = '';
      listEl.querySelectorAll('.rank-card').forEach(x => x.classList.remove('active'));
      el.classList.add('active');
      void refreshSelection();
    });
  });
}

async function loadDrilldown(signal) {
  const titleEl = document.getElementById('secondary-title');
  const tb = document.getElementById('secondary-tbody');
  if (!state.primaryKey) {
    titleEl.textContent = '命中分布';
    tb.innerHTML = '<tr><td colspan="3" class="empty">点击左侧任意项查看分布</td></tr>';
    return;
  }
  titleEl.textContent = `${state.primaryName} 命中的${tabNames[state.secondaryTab]}`;
  const url = `./api/drilldown?${commonQS()}&primary_tab=${state.primaryTab}&primary_key=${encodeURIComponent(state.primaryKey)}&secondary_tab=${state.secondaryTab}&q=${encodeURIComponent(state.secondaryQuery)}&limit=50`;
  const data = await fetchJSON(url, signal);
  const items = data.items ?? [];
  if (!items.length) {
    tb.innerHTML = '<tr><td colspan="3" class="empty">该项暂无二级分布</td></tr>';
    return;
  }
  const isDeviceSecondary = state.secondaryTab === 'devices';
  tb.innerHTML = items.map((r, i) => {
    const active = r.key === state.secondaryKey ? ' class="active"' : '';
    const pct = Math.max(0, Math.min(100, r.ratio || 0)).toFixed(1);
    const label = isDeviceSecondary ? formatDeviceLabel(r) : (r.name || r.key || '');
    return `<tr${active} data-key="${esc(r.key)}" data-name="${esc(label)}">
      <td><span class="idx-badge">${i + 1}</span></td>
      <td class="host-mono ratio-cell"><div class="ratio-bg" style="width:${pct}%"></div><span class="ratio-content">${esc(label)}</span></td>
      <td class="num">
        <div class="bytes-stack">
          <span class="bytes-main">${fmtBytes(r.total_bytes)}</span>
          <span class="bytes-sub">↑ ${fmtBytes(r.up_bytes)} &nbsp;↓ ${fmtBytes(r.down_bytes)}</span>
        </div>
      </td>
    </tr>`;
  }).join('');

  tb.querySelectorAll('tr').forEach(tr => {
    tr.addEventListener('click', () => {
      if (state.secondaryKey === tr.dataset.key) {
        state.secondaryKey = '';
        state.secondaryName = '';
      } else {
        state.secondaryKey = tr.dataset.key;
        state.secondaryName = tr.dataset.name;
      }
      tb.querySelectorAll('tr').forEach(x => x.classList.toggle('active', x.dataset.key === state.secondaryKey));
      void runSafe((signal) => loadSessions(signal), '连接明细刷新');
    });
  });
}

async function loadSessions(signal) {
  if (state.view === 'summary') return;
  const params = new URLSearchParams({
    range: state.range,
    limit: '80',
    hide_direct: state.hideDirect ? '1' : '0',
    group_domain: state.groupDomain ? '1' : '0'
  });
  if (state.range === 'custom' && state.customStart > 0 && state.customEnd > state.customStart) {
    params.set('start', String(state.customStart));
    params.set('end', String(state.customEnd));
  }
  const scopes = [];
  const tabParam = { devices: 'device', hosts: 'host', nodes: 'node', rules: 'rule' };
  if (state.primaryKey) {
    params.set(tabParam[state.primaryTab], state.primaryKey);
    scopes.push(`${tabNames[state.primaryTab]}=${state.primaryName}`);
  }
  if (state.secondaryKey) {
    params.set(tabParam[state.secondaryTab], state.secondaryKey);
    scopes.push(`${tabNames[state.secondaryTab]}=${state.secondaryName}`);
  }
  document.getElementById('session-scope').textContent = '当前筛选：' + (scopes.length ? scopes.join(' / ') : '全部');
  document.getElementById('clear-drill').style.display = state.secondaryKey ? 'inline' : 'none';

  const data = await fetchJSON('./api/sessions?' + params.toString(), signal);
  const items = data.items ?? [];
  const tb = document.getElementById('session-tbody');
  if (!items.length) {
    tb.innerHTML = '<tr><td colspan="3" class="empty">暂无匹配的连接明细</td></tr>';
    return;
  }
  tb.innerHTML = items.map(s => {
    const isDir = String(s.node ?? '').toUpperCase() === 'DIRECT';
    const rangeTitle = `开始：${fmtFullTime(s.start_ts)} / ${s.is_closed ? '结束：' + fmtFullTime(s.last_seen_ts) : '进行中'}`;
    return `<tr>
      <td style="white-space:nowrap;font-size:11px" title="${rangeTitle}"><span class="state-dot${s.is_closed ? ' closed' : ''}"></span>${fmtSessionRange(s)}</td>
      <td>
        <div class="host-mono" style="font-size:12px">${esc(s.host)}</div>
        <div class="rule-sub" title="${esc(s.rule)}"><span class="route-tag${isDir ? ' direct' : ''}">${esc(s.node)}</span> &nbsp;${esc(s.rule)}</div>
      </td>
      <td class="num" style="white-space:nowrap">
        <div class="bytes-stack">
          <span class="bytes-main">${fmtBytes(s.upload + s.download)}</span>
          <span class="bytes-sub">↑ ${fmtBytes(s.upload)} ↓ ${fmtBytes(s.download)}</span>
        </div>
      </td>
    </tr>`;
  }).join('');
}

async function refreshAll() {
  const { seq, signal } = beginCycle();
  setLoading(true);
  const failed = [];
  const run = async (name, fn) => {
    try {
      await fn();
    } catch (e) {
      if (seq !== state.refreshSeq) return;
      failed.push(name);
      console.error(`[refresh] ${name} 失败:`, e);
    }
  };

  await run('概览', () => loadOverview(signal));
  if (seq !== state.refreshSeq) return;
  if (failed.includes('概览')) {
    document.getElementById('core-status').textContent = '后端未连接';
    document.getElementById('core-status').className = 'pill off';
    const syncEl = document.getElementById('core-sync');
    syncEl.textContent = '--';
    document.getElementById('sync-chip').classList.remove('warn');
    document.getElementById('sync-chip').classList.add('bad');
  }
  await run('排行', () => loadPrimary(signal));
  if (seq !== state.refreshSeq) return;
  const settled = await Promise.allSettled([loadDrilldown(signal), loadSessions(signal)]);
  if (seq !== state.refreshSeq) return;
  settled.forEach((r, i) => {
    if (r.status === 'rejected') {
      failed.push(i === 0 ? '命中分布' : '连接明细');
      console.error(`[refresh] ${i === 0 ? '命中分布' : '连接明细'} 失败:`, r.reason);
    }
  });

  state.refreshError = failed.length
    ? `数据刷新失败（${failed.join('、')}），请检查监控后端或稍后重试。`
    : '';
  updateBanner();

  const now = new Date().toLocaleTimeString();
  if (failed.length) {
    document.getElementById('last-updated').textContent = state.lastUpdatedText
      ? `刷新失败 · 上次成功 ${state.lastUpdatedText}`
      : '刷新失败';
  } else {
    state.lastUpdatedText = now;
    document.getElementById('last-updated').textContent = '更新于 ' + now;
  }
  setLoading(false);
}

const rangeSelect = document.getElementById('range-select');
const customBox = document.getElementById('custom-range');
const customStartEl = document.getElementById('custom-start');
const customEndEl = document.getElementById('custom-end');

document.getElementById('banner-retry').addEventListener('click', () => void refreshAll());

document.querySelectorAll('.quick-btn').forEach(btn => {
  btn.addEventListener('click', () => {
    rangeSelect.value = btn.dataset.quick;
    rangeSelect.dispatchEvent(new Event('change'));
  });
});

rangeSelect.addEventListener('change', () => {
  state.range = rangeSelect.value;
  if (state.range === 'custom') {
    const now = new Date();
    const prev = new Date(now.getTime() - 3 * 3600 * 1000);
    if (!customStartEl.value) customStartEl.value = fmtLocalInput(prev);
    if (!customEndEl.value) customEndEl.value = fmtLocalInput(now);
    customBox.classList.add('show');
    return;
  }
  customBox.classList.remove('show');
  void refreshAll();
});

document.getElementById('custom-apply').addEventListener('click', () => {
  const s = new Date(customStartEl.value).getTime();
  const e = new Date(customEndEl.value).getTime();
  if (!s || !e || e <= s) {
    alert('请选择有效的开始和结束时间（结束时间需晚于开始时间）');
    return;
  }
  state.customStart = Math.floor(s / 1000);
  state.customEnd = Math.floor(e / 1000);
  void refreshAll();
});

document.querySelectorAll('#view-seg button').forEach(btn => {
  btn.addEventListener('click', () => {
    document.querySelectorAll('#view-seg button').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    state.view = btn.dataset.view;
    document.getElementById('drill-grid').classList.toggle('summary-only', state.view === 'summary');
    if (state.view === 'detail') void runSafe((signal) => loadSessions(signal), '连接明细刷新');
  });
});

document.querySelectorAll('#primary-tabs button').forEach(btn => {
  btn.addEventListener('click', () => {
    document.querySelectorAll('#primary-tabs button').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    state.primaryTab = btn.dataset.tab;
    state.primaryKey = '';
    state.primaryName = '';
    state.secondaryKey = '';
    state.secondaryName = '';
    renderSecondaryTabs();
    void refreshAll();
  });
});

document.getElementById('opt-hide-direct').addEventListener('change', e => {
  state.hideDirect = e.target.checked;
  savePrefs();
  void refreshAll();
});

document.getElementById('opt-group-domain').addEventListener('change', e => {
  state.groupDomain = e.target.checked;
  state.primaryKey = '';
  state.secondaryKey = '';
  savePrefs();
  void refreshAll();
});

function debounce(fn, ms) {
  let t;
  return (...args) => { clearTimeout(t); t = setTimeout(() => fn(...args), ms); };
}

const pSearch = document.getElementById('primary-search');
const pClear = document.getElementById('primary-clear');
const debouncedPrimary = debounce(() => void refreshAll(), 200);
pSearch.addEventListener('input', e => {
  state.primaryQuery = e.target.value;
  pClear.classList.toggle('show', !!e.target.value);
  debouncedPrimary();
});
pClear.addEventListener('click', () => {
  pSearch.value = '';
  state.primaryQuery = '';
  pClear.classList.remove('show');
  void refreshAll();
});

const sSearch = document.getElementById('secondary-search');
const sClear = document.getElementById('secondary-clear');
const debouncedSecondary = debounce(() => void runSafe((signal) => loadDrilldown(signal), '命中分布刷新'), 200);
sSearch.addEventListener('input', e => {
  state.secondaryQuery = e.target.value;
  sClear.classList.toggle('show', !!e.target.value);
  debouncedSecondary();
});
sClear.addEventListener('click', () => {
  sSearch.value = '';
  state.secondaryQuery = '';
  sClear.classList.remove('show');
  void runSafe((signal) => loadDrilldown(signal), '命中分布刷新');
});

document.querySelectorAll('#trend-legend button').forEach(btn => {
  btn.addEventListener('click', () => {
    const k = btn.dataset.series;
    state.series[k] = !state.series[k];
    btn.classList.toggle('off', !state.series[k]);
    renderTrend(state.lastTrend ?? []);
  });
});

document.getElementById('clear-drill').addEventListener('click', () => {
  state.secondaryKey = '';
  state.secondaryName = '';
  void refreshSelection();
});

window.addEventListener('resize', () => renderTrend(state.lastTrend ?? []));

const PREF_KEY = 'mihomo_monitor_prefs';
function normalizeRefreshSec(raw) {
  const n = Number(raw);
  if (!Number.isFinite(n)) return state.refreshSec;
  return Math.min(MAX_REFRESH_SEC, Math.max(MIN_REFRESH_SEC, Math.round(n)));
}
function loadPrefs() {
  try {
    const raw = localStorage.getItem(PREF_KEY);
    if (!raw) return;
    const p = JSON.parse(raw);
    if (typeof p.hideDirect === 'boolean') state.hideDirect = p.hideDirect;
    if (typeof p.groupDomain === 'boolean') state.groupDomain = p.groupDomain;
    if (p.refreshSec != null) state.refreshSec = normalizeRefreshSec(p.refreshSec);
  } catch (e) {}
}
function savePrefs() {
  try {
    localStorage.setItem(PREF_KEY, JSON.stringify({
      hideDirect: state.hideDirect,
      groupDomain: state.groupDomain,
      refreshSec: state.refreshSec
    }));
  } catch (e) {}
}
function updateRefreshLabel() {
  document.getElementById('refresh-interval-label').textContent = `每 ${state.refreshSec} 秒自动刷新`;
}
function scheduleAutoRefresh() {
  if (refreshTimer != null) clearInterval(refreshTimer);
  refreshTimer = setInterval(() => {
    if (!document.hidden && state.page !== 'settings' && !state.syncing) void refreshAll();
  }, state.refreshSec * 1000);
}

function setPage(page) {
  state.page = page;
  const isSettings = page === 'settings';
  document.querySelectorAll('#page-seg button').forEach(b => b.classList.toggle('active', b.dataset.page === page));
  document.getElementById('page-monitor').style.display = isSettings ? 'none' : 'flex';
  document.getElementById('page-settings').classList.toggle('show', isSettings);
  document.getElementById('monitor-controls').style.display = isSettings ? 'none' : 'flex';
  if (!isSettings) {
    renderTrend(state.lastTrend ?? []);
  } else {
    document.getElementById('info-path').textContent = window.location.pathname || '/';
  }
}

document.querySelectorAll('#page-seg button').forEach(btn => {
  btn.addEventListener('click', () => setPage(btn.dataset.page));
});

const refreshInput = document.getElementById('opt-refresh-sec');
refreshInput.addEventListener('change', () => {
  state.refreshSec = normalizeRefreshSec(refreshInput.value);
  refreshInput.value = String(state.refreshSec);
  savePrefs();
  updateRefreshLabel();
  scheduleAutoRefresh();
});

loadPrefs();
document.getElementById('opt-hide-direct').checked = state.hideDirect;
document.getElementById('opt-group-domain').checked = state.groupDomain;
refreshInput.value = String(state.refreshSec);
updateRefreshLabel();
document.getElementById('info-path').textContent = window.location.pathname || '/';

renderSecondaryTabs();
showSkeletons();
await refreshAll();
scheduleAutoRefresh();
