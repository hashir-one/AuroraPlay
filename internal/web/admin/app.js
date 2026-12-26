(function () {
  'use strict';

  const ADMIN_BASE = (typeof window !== 'undefined' && typeof window.auroraAdminBase === 'string' && window.auroraAdminBase)
    ? window.auroraAdminBase.replace(/\/+$/, '')
    : '/ops';
  const INITIAL_PAGE = (typeof window !== 'undefined' && typeof window.auroraAdminInitialPage === 'string' && window.auroraAdminInitialPage)
    ? window.auroraAdminInitialPage
    : 'overview';
  const NODE_MODE_INIT = (typeof window !== 'undefined' && typeof window.auroraAdminNodeMode === 'string' && window.auroraAdminNodeMode)
    ? window.auroraAdminNodeMode.toLowerCase()
    : 'full';
  const WORKER_ALLOWED_PAGES = new Set(['overview', 'updates', 'logs', 'settings']);

  const PAGES = {
    overview: {
      group: 'Monitoring',
      title: 'Overview',
      desc: 'Live audience, cluster topology, node vitals, and real-time telemetry.',
    },
    users: {
      group: 'Monitoring',
      title: 'Live Users',
      desc: 'Unique active viewers, streaming, downloading, music, Watch Party, and recent signups.',
    },
    mail: {
      group: 'System',
      title: 'Mail & Signups',
      desc: 'Gmail App Password / SMTP relay, instant signup emails, alert triggers, and delivery log.',
    },
    updates: {
      group: 'Monitoring',
      title: 'Updates & Continuous Delivery',
      desc: 'Jenkins-style build matrix, GitHub Releases & Actions status, poller logs, and 50/50 wave rollouts.',
    },
    cluster: {
      group: 'Infrastructure',
      title: 'Cluster, VPS Fleet & Local Workers',
      desc: 'Remote 3-tier node telemetry, rolling GitHub upgrades, local MTProto pool, and Keep-Alive pinger.',
    },
    onboarding: {
      group: 'Infrastructure',
      title: 'Zero-Touch Onboarding Wizard',
      desc: 'Validate BotFather tokens, auto-promote via Owner Telegram, and provision new VPS nodes.',
    },
    bots: {
      group: 'Infrastructure',
      title: 'Central Bot Pool Manager',
      desc: 'Encrypted PostgreSQL bot leases, pinned assignments, warm pool balance, and batch import.',
    },
    catalog: {
      group: 'Media & Delivery',
      title: 'Catalog Channels & Viewer Accounts',
      desc: 'Archive channel ingestion cursors, TMDB enrichment, duplicate policy, and app viewer logins.',
    },
    releases: {
      group: 'Media & Delivery',
      title: 'Android Releases & OTA Updates',
      desc: 'Publish signed AuroraPlay APK builds across the website, Telegram /app, and in-app updater.',
    },
    files: {
      group: 'Media & Delivery',
      title: 'Recent Direct-Linked Files',
      desc: 'Inspect recently streamed media links, open player pages, or prune stale file records.',
    },
    logs: {
      group: 'Monitoring',
      title: 'System Logs Console',
      desc: 'Live ring-buffer logs with instant text search, severity filter, and pause toggle.',
    },
    settings: {
      group: 'System',
      title: 'Settings, Routing & Stealth Security',
      desc: 'Tune live streaming, 3-tier elastic routing, access limits, stealth /sso path, and export .env.',
    },
  };

  let currentNodeMode = NODE_MODE_INIT === 'worker' ? 'worker' : 'full';
  let currentPage = Object.prototype.hasOwnProperty.call(PAGES, INITIAL_PAGE) ? INITIAL_PAGE : 'overview';
  let authenticated = false;
  let primaryPollTimer = null;
  let logsPollTimer = null;
  let cdPollTimer = null;
  let obJobPollTimer = null;
  let fleetJobPollTimer = null;
  let cdDetailPollTimer = null;
  let toastTimer = null;

  let primaryBuild = { version: '', commit: '', version_label: '' };
  let overviewSnap = null;
  let lastCDStatus = null;
  let selectedCDJobId = '';
  let lastPingMap = {};
  let lastBotPoolSummary = null;
  let botPoolFilter = 'all';
  let botPoolView = 'cards';
  let lastFleetNodes = [];
  let vpsFleetFilter = 'all';
  let attachEditHost = '';
  let pendingRemoveNode = null;
  let cachedFiles = [];
  let cachedBwPoints = [];
  let logsPaused = false;
  let cpRange = '5m';
  let cpLivePaused = false;
  let cpHeroMetric = 'bps';
  let cpLastVisibleLogs = '';
  let cpLuTab = 'sessions';
  let cpLuFilter = 'all';
  let cpLuView = 'cards';
  let cpLuMaskIP = true;
  let cpLastLiveUsers = { total_users: 0, streaming_app: 0, streaming_watch: 0, downloading: 0, music: 0, total_threads: 0, sessions: [] };
  let cpLastAppUsers = [];
  let cpMailPreset = 'gmail';
  let cpInspectorTab = 'overview';
  let cpInspectorNode = null;
  let activeObJobId = '';
  let obKnownChats = [];
  let settingsDirty = false;
  let settingsSnapshot = null;

  function $(id) {
    return document.getElementById(id);
  }

  function el(tag, text, cls) {
    const node = document.createElement(tag);
    if (text !== undefined && text !== null) node.textContent = String(text);
    if (cls) node.className = cls;
    return node;
  }

  function showToast(msg) {
    const t = $('toast');
    if (!t) return;
    t.textContent = msg;
    t.classList.add('show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => t.classList.remove('show'), 2800);
  }

  function fmtBytes(n) {
    const v = Number(n || 0);
    if (!Number.isFinite(v) || v <= 0) return '0 B';
    const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
    let val = v;
    let idx = 0;
    while (val >= 1024 && idx < units.length - 1) {
      val /= 1024;
      idx++;
    }
    return `${val.toFixed(idx === 0 ? 0 : 2)} ${units[idx]}`;
  }

  function fmtDuration(sec) {
    const s = Math.max(0, Math.floor(Number(sec || 0)));
    const d = Math.floor(s / 86400);
    const h = Math.floor((s % 86400) / 3600);
    const m = Math.floor((s % 3600) / 60);
    const rem = s % 60;
    if (d > 0) return `${d}d ${h}h ${m}m`;
    if (h > 0) return `${h}h ${m}m ${rem}s`;
    if (m > 0) return `${m}m ${rem}s`;
    return `${rem}s`;
  }

  function fmtList(arr) {
    return Array.isArray(arr) ? arr.join(', ') : '';
  }

  function fmtLines(arr) {
    return Array.isArray(arr) ? arr.join('\n') : '';
  }

  function parseList(raw) {
    return String(raw || '')
      .split(/[\n,]+/)
      .map((s) => s.trim())
      .filter(Boolean);
  }

  function parseIDList(raw) {
    return parseList(raw)
      .map((s) => parseInt(s, 10))
      .filter((n) => Number.isFinite(n));
  }

  function hostFromNodeUrl(nodeUrl) {
    try {
      return new URL(nodeUrl).hostname;
    } catch (_) {
      return String(nodeUrl || '');
    }
  }

  function safeTime(iso) {
    if (!iso) return '-';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime()) || d.getUTCFullYear() <= 1970) return '-';
    return d.toLocaleTimeString();
  }

  function setAuthVisible(isAuthed) {
    authenticated = !!isAuthed;
    $('loginView')?.classList.toggle('hidden', authenticated);
    $('appView')?.classList.toggle('hidden', !authenticated);
    $('mobileDock')?.classList.toggle('hidden', !authenticated);
  }

  async function api(url, opts = {}) {
    const hasBody = opts.body !== undefined && !(opts.body instanceof FormData);
    const headers = { ...(opts.headers || {}) };
    if (hasBody && !headers['Content-Type']) {
      headers['Content-Type'] = 'application/json';
    }
    const res = await fetch(url, {
      credentials: 'same-origin',
      ...opts,
      headers,
    });
    const text = await res.text();
    let data = {};
    if (text) {
      try {
        data = JSON.parse(text);
      } catch (_) {
        data = { raw: text };
      }
    }
    if (res.status === 401) {
      stopPolling();
      setAuthVisible(false);
      throw new Error(data.error || 'Session expired — sign in again');
    }
    if (!res.ok) {
      throw new Error(data.error || data.raw || `HTTP ${res.status}`);
    }
    return data;
  }

  // Theme
  function applyTheme(theme) {
    const mode = theme === 'light' ? 'light' : 'dark';
    document.documentElement.setAttribute('data-theme', mode);
    try {
      localStorage.setItem('aurora_admin_theme', mode);
    } catch (_) {}
    const btn = $('themeToggleBtn');
    if (btn) btn.textContent = mode === 'dark' ? 'Light Glass' : 'Obsidian';
  }

  function initTheme() {
    let saved = 'dark';
    try {
      saved = localStorage.getItem('aurora_admin_theme') || 'dark';
    } catch (_) {}
    applyTheme(saved);
    $('themeToggleBtn')?.addEventListener('click', () => {
      const cur = document.documentElement.getAttribute('data-theme') || 'dark';
      applyTheme(cur === 'dark' ? 'light' : 'dark');
    });
  }

  function isWorkerMode() {
    return currentNodeMode === 'worker';
  }

  function applyNodeModeUI(mode) {
    currentNodeMode = String(mode || '').toLowerCase() === 'worker' ? 'worker' : 'full';
    const worker = isWorkerMode();
    document.querySelectorAll('[data-main-only="1"]').forEach((elNode) => {
      elNode.classList.toggle('hidden', worker);
    });
    document.querySelectorAll('[data-worker-only="1"]').forEach((elNode) => {
      elNode.classList.toggle('hidden', !worker);
    });
    if ($('hdrSubMeta')) {
      $('hdrSubMeta').textContent = worker
        ? 'Worker Node Runtime & Stream Control'
        : 'Multi-Page Cluster Ops, Onboarding & Elastic Control';
    }
    if (worker) {
      PAGES.overview.title = 'Worker Node Overview';
      PAGES.updates.title = 'Node Build & Update Status';
      PAGES.updates.desc = 'Active worker binary build, upstream release comparison, and coordinator rollout status.';
      PAGES.settings.title = 'Worker Node Settings';
      PAGES.settings.desc = 'Tune worker streaming, cache, access security, and inspect environment config.';
      if (!WORKER_ALLOWED_PAGES.has(currentPage)) {
        navigateTo('overview', { skipFetch: true });
      }
    }
  }

  // Router & Multi-Page Navigation
  function resolveSlugFromLocation() {
    const p = (window.location.pathname || '').replace(/\/+$/, '');
    const base = ADMIN_BASE.replace(/\/+$/, '');
    const normalize = (seg) => {
      const s = String(seg || '').toLowerCase();
      if (s === 'cd') return 'updates';
      if (Object.prototype.hasOwnProperty.call(PAGES, s)) return s;
      return '';
    };
    let candidate = '';
    if (!p || p === base) {
      candidate = normalize(String(window.location.hash || '').replace(/^#/, ''));
    } else {
      const prefix = `${base}/`;
      if (p.startsWith(prefix)) {
        candidate = normalize(p.slice(prefix.length).split('/')[0]);
      }
    }
    if (!candidate) {
      candidate = normalize(INITIAL_PAGE) || 'overview';
    }
    if (isWorkerMode() && !WORKER_ALLOWED_PAGES.has(candidate)) {
      return 'overview';
    }
    return candidate;
  }

  function closeOverlays() {
    $('moreSheet')?.classList.add('hidden');
    $('jumpModal')?.classList.add('hidden');
  }

  function navigateTo(slug, opts = {}) {
    let target = String(slug || '').toLowerCase() === 'cd' ? 'updates' : slug;
    target = Object.prototype.hasOwnProperty.call(PAGES, target) ? target : 'overview';
    if (isWorkerMode() && !WORKER_ALLOWED_PAGES.has(target)) {
      target = 'overview';
    }
    currentPage = target;
    closeOverlays();

    document.querySelectorAll('.admin-page').forEach((sec) => {
      sec.classList.toggle('hidden', sec.id !== `page-${target}`);
    });
    document.querySelectorAll('.nav-link[data-page]').forEach((a) => {
      a.classList.toggle('active', a.dataset.page === target);
    });
    document.querySelectorAll('.mob-tab[data-page]').forEach((b) => {
      b.classList.toggle('active', b.dataset.page === target);
    });

    const meta = PAGES[target];
    if ($('crumbGroup')) $('crumbGroup').textContent = meta.group;
    if ($('crumbRoute')) $('crumbRoute').textContent = `${ADMIN_BASE}/${target}`;
    if ($('pageTitle')) $('pageTitle').textContent = meta.title;
    if ($('pageDesc')) $('pageDesc').textContent = meta.desc;

    if (!opts.skipHistory) {
      const nextUrl = `${ADMIN_BASE}/${target}`;
      if (window.location.pathname.replace(/\/+$/, '') !== nextUrl) {
        try {
          window.history.pushState({ page: target }, '', nextUrl);
        } catch (_) {}
      }
    }

    if (authenticated && !opts.skipFetch) {
      refreshPageData(target);
    }
  }

  function refreshPageData(slug) {
    loadOverview();
    switch (slug) {
      case 'overview':
        loadOverview();
        break;
      case 'users':
        loadLiveUsersPage();
        break;
      case 'mail':
        loadMailPage();
        break;
      case 'updates':
        loadCDStatus(false);
        break;
      case 'cluster':
        loadVpsFleet();
        break;
      case 'onboarding':
        loadPromoterStatus();
        loadOnboardingJobs();
        break;
      case 'catalog':
        loadCatalogSources();
        loadLiveTvStatus();
        loadSettings();
        loadAppUsers();
        break;
      case 'releases':
        loadSettings();
        break;
      case 'files':
        loadFiles();
        break;
      case 'logs':
        loadLogs(true);
        break;
      case 'settings':
        if (!settingsDirty) loadSettings();
        break;
      default:
        break;
    }
  }

  function startPolling() {
    stopPolling();
    primaryPollTimer = setInterval(() => {
      if (!authenticated || document.hidden || cpLivePaused) return;
      loadOverview();
      if (currentPage === 'users') loadLiveUsersPage();
      else if (currentPage === 'cluster') loadVpsFleet();
      else if (currentPage === 'onboarding') {
        loadPromoterStatus();
        loadOnboardingJobs();
      } else if (currentPage === 'catalog') {
        loadCatalogSources();
        loadLiveTvStatus();
      } else if (currentPage === 'files') {
        loadFiles();
      }
    }, 2500);

    logsPollTimer = setInterval(() => {
      if (!authenticated || document.hidden || logsPaused) return;
      if (currentPage === 'logs') loadLogs(false);
    }, 3000);

    cdPollTimer = setInterval(() => {
      if (!authenticated || document.hidden) return;
      if (currentPage === 'updates') loadCDStatus(false);
    }, 5000);
  }

  function stopPolling() {
    clearInterval(primaryPollTimer);
    clearInterval(logsPollTimer);
    clearInterval(cdPollTimer);
    clearInterval(obJobPollTimer);
    clearInterval(fleetJobPollTimer);
    clearInterval(cdDetailPollTimer);
  }

  // Overview & Throughput Chart
  function renderChart(points) {
    const svg = $('bwChart');
    if (!svg) return;
    cachedBwPoints = Array.isArray(points) ? points : [];
    if (!cachedBwPoints.length) {
      svg.innerHTML = '';
      if ($('chartPeak')) $('chartPeak').textContent = 'Peak: 0.00 MiB/s';
      if ($('chartHoverBadge')) $('chartHoverBadge').textContent = 'Hover chart';
      return;
    }
    if (cachedBwPoints.length < 2) {
      svg.innerHTML = '';
      return;
    }
    const metricColors = {
      bps: 'var(--primary)',
      users: 'var(--primary)',
      ttfb_ms: 'var(--warn)',
      cpu_pct: 'var(--violet)',
      ram_pct: 'var(--sky)',
    };
    const metricUnits = {
      bps: 'MiB/s',
      users: 'users',
      ttfb_ms: 'ms',
      cpu_pct: '%',
      ram_pct: '%',
    };
    const strokeCol = metricColors[cpHeroMetric] || 'var(--primary)';
    const unit = metricUnits[cpHeroMetric] || 'MiB/s';
    const rawVals = cachedBwPoints.map((p) => {
      if (cpHeroMetric === 'bps') return Number(p.bytes !== undefined ? p.bytes : (p.bps || 0)) / 1048576;
      return Number(p[cpHeroMetric] || 0);
    });
    const maxVal = Math.max(...rawVals);
    const minVal = Math.min(...rawVals);
    const avgVal = rawVals.reduce((a, b) => a + b, 0) / Math.max(1, rawVals.length);
    const scaleMax = (cpHeroMetric === 'cpu_pct' || cpHeroMetric === 'ram_pct') ? 100 : Math.max(cpHeroMetric === 'bps' ? 1 : 4, maxVal * 1.18);
    const fmtM = (v) => cpHeroMetric === 'users' ? String(Math.round(v)) : (cpHeroMetric === 'bps' ? v.toFixed(2) : v.toFixed(1));
    if ($('chartPeak')) $('chartPeak').textContent = `${fmtM(maxVal)} ${unit}`;
    if ($('chartHoverBadge')) $('chartHoverBadge').textContent = `Peak: ${fmtM(maxVal)} ${unit}`;
    if ($('chartMin')) $('chartMin').textContent = `${fmtM(minVal)} ${unit}`;
    if ($('chartAvg')) $('chartAvg').textContent = `${fmtM(avgVal)} ${unit}`;
    const lastVal = (cpHeroMetric === 'bps' && overviewSnap && overviewSnap.live_bps !== undefined)
      ? Number(overviewSnap.live_bps || 0) / 1048576
      : (rawVals[rawVals.length - 1] || 0);
    if ($('heroMetricVal')) $('heroMetricVal').textContent = fmtM(lastVal);
    if ($('heroMetricUnit')) $('heroMetricUnit').textContent = unit;

    const w = 680;
    const h = 200;
    const pL = 38;
    const pR = 12;
    const pT = 14;
    const pB = 20;
    const pW = w - pL - pR;
    const pH = h - pT - pB;
    const xs = rawVals.map((_, i) => pL + (i / Math.max(1, rawVals.length - 1)) * pW);
    const ys = rawVals.map((v) => pT + pH - ((v / scaleMax) * pH));
    let dPath = `M${xs[0].toFixed(1)},${ys[0].toFixed(1)}`;
    for (let i = 1; i < xs.length; i++) {
      const cx = ((xs[i - 1] + xs[i]) / 2).toFixed(1);
      dPath += ` C${cx},${ys[i - 1].toFixed(1)} ${cx},${ys[i].toFixed(1)} ${xs[i].toFixed(1)},${ys[i].toFixed(1)}`;
    }
    const areaD = `${dPath} L${xs[xs.length - 1].toFixed(1)},${pT + pH} L${xs[0].toFixed(1)},${pT + pH} Z`;

    const ns = 'http://www.w3.org/2000/svg';
    svg.innerHTML = '';

    const defs = document.createElementNS(ns, 'defs');
    const grad = document.createElementNS(ns, 'linearGradient');
    grad.setAttribute('id', 'bwGrad');
    grad.setAttribute('x1', '0');
    grad.setAttribute('y1', '0');
    grad.setAttribute('x2', '0');
    grad.setAttribute('y2', '1');
    const s1 = document.createElementNS(ns, 'stop');
    s1.setAttribute('offset', '0%');
    s1.setAttribute('stop-color', strokeCol);
    s1.setAttribute('stop-opacity', '0.26');
    const s2 = document.createElementNS(ns, 'stop');
    s2.setAttribute('offset', '100%');
    s2.setAttribute('stop-color', strokeCol);
    s2.setAttribute('stop-opacity', '0.01');
    grad.append(s1, s2);
    defs.appendChild(grad);
    svg.appendChild(defs);

    [0, 0.5, 1].forEach((t) => {
      const gy = pT + pH - t * pH;
      const gl = document.createElementNS(ns, 'line');
      gl.setAttribute('x1', String(pL));
      gl.setAttribute('y1', gy.toFixed(1));
      gl.setAttribute('x2', String(w - pR));
      gl.setAttribute('y2', gy.toFixed(1));
      gl.setAttribute('stroke', 'var(--grid-line)');
      svg.appendChild(gl);
      const gt = document.createElementNS(ns, 'text');
      gt.setAttribute('x', String(pL - 6));
      gt.setAttribute('y', (gy + 3.5).toFixed(1));
      gt.setAttribute('text-anchor', 'end');
      gt.setAttribute('font-size', '10');
      gt.setAttribute('fill', 'var(--muted)');
      gt.textContent = (scaleMax * t).toFixed(0);
      svg.appendChild(gt);
    });

    const polyArea = document.createElementNS(ns, 'path');
    polyArea.setAttribute('d', areaD);
    polyArea.setAttribute('fill', 'url(#bwGrad)');
    svg.appendChild(polyArea);

    const line = document.createElementNS(ns, 'path');
    line.setAttribute('d', dPath);
    line.setAttribute('fill', 'none');
    line.setAttribute('stroke', strokeCol);
    line.setAttribute('stroke-width', '2.1');
    line.setAttribute('stroke-linecap', 'round');
    svg.appendChild(line);
  }

  function initChartHover() {
    const svg = $('bwChart');
    if (!svg) return;
    const inspectAt = (clientX) => {
      if (!cachedBwPoints.length) return;
      const rect = svg.getBoundingClientRect();
      if (!rect.width) return;
      const ratio = Math.min(1, Math.max(0, (clientX - rect.left) / rect.width));
      const idx = Math.min(cachedBwPoints.length - 1, Math.round(ratio * (cachedBwPoints.length - 1)));
      const pt = cachedBwPoints[idx];
      if (!pt) return;
      const badge = $('chartHoverBadge');
      if (!badge) return;
      if (cpHeroMetric === 'bps') {
        const raw = Number(pt.bytes !== undefined ? pt.bytes : (pt.bps || 0));
        const mib = (raw / 1048576).toFixed(2);
        const mbps = ((raw * 8) / 1000000).toFixed(1);
        badge.textContent = `${mib} MiB/s (${mbps} Mbps)`;
      } else {
        const units = { users: 'users', ttfb_ms: 'ms', cpu_pct: '%', ram_pct: '%' };
        const val = Number(pt[cpHeroMetric] || 0);
        badge.textContent = `${cpHeroMetric === 'users' ? Math.round(val) : val.toFixed(1)} ${units[cpHeroMetric] || ''}`;
      }
    };
    svg.addEventListener('mousemove', (e) => inspectAt(e.clientX));
    svg.addEventListener('touchmove', (e) => {
      if (e.touches && e.touches[0]) inspectAt(e.touches[0].clientX);
    }, { passive: true });
  }

  async function loadOverview() {
    try {
      const d = await api(`${ADMIN_BASE}/api/overview?range=${encodeURIComponent(cpRange)}`);
      overviewSnap = d;
      if (d.bot_mode) applyNodeModeUI(d.bot_mode);

      if ($('hdrBrand')) $('hdrBrand').textContent = d.brand_name || 'tg-dirl';
      const readyBadge = $('hdrReadyBadge');
      if (readyBadge) {
        readyBadge.textContent = d.ready ? 'Ready' : 'Starting';
        readyBadge.className = 'badge ' + (d.ready ? 'badge-ok' : 'badge-warn');
      }
      primaryBuild = {
        version: d.version || '',
        commit: d.commit || '',
        version_label: d.version_label || '',
      };
      const verBadge = $('hdrVersionBadge');
      if (verBadge) {
        verBadge.textContent = primaryBuild.version_label || '';
        verBadge.classList.toggle('hidden', !primaryBuild.version_label);
      }
      $('hdrMaintBadge')?.classList.toggle('hidden', !d.maintenance_mode);
      if ($('quickMaintBtn')) {
        $('quickMaintBtn').textContent = d.maintenance_mode ? 'Maint: ON' : 'Maint';
      }

      const liveBps = Number(d.live_bps || 0);
      const mibs = (liveBps / 1048576).toFixed(2);
      const mbit = ((liveBps * 8) / 1000000).toFixed(1);
      if ($('kpiBw')) $('kpiBw').textContent = `${mibs} MiB/s`;
      if ($('kpiBwMbps')) $('kpiBwMbps').textContent = `${mbit} Mbps (3s avg)`;
      if ($('kpiBwShare')) $('kpiBwShare').textContent = `${mbit} Mbps`;
      if ($('kpiBwBar')) $('kpiBwBar').style.width = `${Math.min(100, Math.round((Number(mbit) / 1000) * 100))}%`;

      const stats = d.stats || {};
      const activeStreams = Number(stats.active_streams || 0);
      const maxStreams = Math.max(1, Number(d.max_concurrent_streams || 1));
      const utilPct = Math.min(100, Math.round((activeStreams / maxStreams) * 100));
      if ($('kpiActive')) $('kpiActive').textContent = String(activeStreams);
      if ($('kpiActiveUtil')) $('kpiActiveUtil').textContent = `${utilPct}%`;
      if ($('kpiActiveBar')) $('kpiActiveBar').style.width = `${utilPct}%`;
      if ($('kpiActiveCap')) {
        const split = `App ${stats.active_app_streams || 0} • Watch ${stats.active_watch_streams || 0} • DL ${stats.active_downloads || 0}`;
        $('kpiActiveCap').textContent = `Max ${maxStreams} (${d.max_streams_per_ip || 0}/IP) • ${split}`;
      }
      if ($('kpiBytes')) $('kpiBytes').textContent = fmtBytes(stats.bytes_served);
      if ($('kpiReqs')) $('kpiReqs').textContent = `${stats.total_requests || 0} requests`;

      const workers = d.workers || [];
      const botHealthy = workers.filter((w) => w.healthy).length;
      if ($('kpiWorkers')) $('kpiWorkers').textContent = `${botHealthy} / ${workers.length}`;
      if ($('kpiWorkersSub')) $('kpiWorkersSub').textContent = `${botHealthy} Local Bot(s) Ready (0-4 GB)`;

      const cache = d.cache || {};
      if ($('kpiUptime')) $('kpiUptime').textContent = fmtDuration(d.uptime_sec);
      if ($('kpiCache')) $('kpiCache').textContent = `${cache.entries || 0}/${cache.capacity_mb || 0} MB | ${cache.hits || 0} hits`;

      // Nav & Sidebar Health
      const remotes = d.remote_workers || [];
      const remoteHealthy = remotes.filter((n) => n.healthy).length;
      if ($('navBadgeStreams')) $('navBadgeStreams').textContent = String(activeStreams);
      if ($('navBadgeNodes')) $('navBadgeNodes').textContent = `${remoteHealthy}/${remotes.length}`;
      if ($('navBadgeBots')) {
        $('navBadgeBots').textContent = d.bot_pool ? `${d.bot_pool.leased_tokens || 0}/${d.bot_pool.total_tokens || 0}` : String(botHealthy);
      }

      const dbInfo = d.database || {};
      const railDb = $('railDbStatus');
      if (railDb) {
        railDb.textContent = dbInfo.configured ? (dbInfo.connected ? 'Online' : 'Offline') : 'Local';
        railDb.style.color = dbInfo.configured ? (dbInfo.connected ? 'var(--ok)' : 'var(--err)') : 'var(--muted)';
      }
      if (d.bot_pool) {
        const bp = d.bot_pool;
        const tot = Math.max(1, Number(bp.total_tokens || 0));
        if ($('railWarmBots')) $('railWarmBots').textContent = `${bp.free_tokens || 0} free / ${bp.leased_tokens || 0} leased`;
        if ($('railVpsLoad')) $('railVpsLoad').textContent = `${bp.vps_load_pct || 0}%`;
        if ($('railPoolLeased')) $('railPoolLeased').style.width = `${Math.round(((bp.leased_tokens || 0) / tot) * 100)}%`;
        if ($('railPoolFree')) $('railPoolFree').style.width = `${Math.round(((bp.free_tokens || 0) / tot) * 100)}%`;
      } else {
        if ($('railWarmBots')) $('railWarmBots').textContent = `${botHealthy} local`;
        if ($('railVpsLoad')) $('railVpsLoad').textContent = `${utilPct}%`;
        if ($('railPoolLeased')) $('railPoolLeased').style.width = `${utilPct}%`;
        if ($('railPoolFree')) $('railPoolFree').style.width = '0%';
      }

      const histPts = Array.isArray(d.history) && d.history.length >= 2 ? d.history : [];
      if (cpHeroMetric === 'bps' && !histPts.length) {
        renderChart(d.bandwidth_series || []);
      } else {
        renderChart(histPts.length ? histPts : (d.bandwidth_series || []));
      }
      renderRuntimeTable(d);
      renderActiveIPs(d.active_ips || []);
      renderLocalWorkers(workers);
      renderRemoteWorkers(remotes, primaryBuild);
      renderBotPool(d.bot_pool || null);
      renderKeepAlive(d.keepalive || null);
      renderControlPlaneEnhancements(d);
    } catch (_) {}
  }

  function renderRuntimeTable(d) {
    const memBody = $('runtimeMemTable');
    if (!memBody) return;
    memBody.innerHTML = '';
    const rt = d.runtime || {};
    const cache = d.cache || {};
    const db = d.database || {};
    const dbText = `${db.mode || 'Local JSON'}${db.configured ? (db.connected ? ' (Online)' : ' (Offline)') : ''}`;
    [
      ['Heap Alloc', fmtBytes(rt.heap_alloc)],
      ['System Mem', fmtBytes(rt.sys)],
      ['Goroutines', rt.goroutines || 0],
      ['CPU / GOMAXPROCS', `${rt.num_cpu || 0} / ${rt.gomaxprocs || 0}`],
      ['Cache Hits / Miss', `${cache.hits || 0} / ${cache.misses || 0}`],
      ['State Store', dbText],
      ['Node Mode', `${d.bot_mode || '-'} (${d.worker_routing_mode || '-'})`],
    ].forEach(([k, v]) => {
      const tr = document.createElement('tr');
      tr.appendChild(el('td', k));
      tr.appendChild(el('td', v, 'mono'));
      memBody.appendChild(tr);
    });
  }

  function renderActiveIPs(ips) {
    const ipBody = $('activeIPsTable');
    if (!ipBody) return;
    ipBody.innerHTML = '';
    if (!ips.length) {
      const tr = document.createElement('tr');
      const td = el('td', 'No active streams currently running.');
      td.colSpan = 2;
      td.style.color = 'var(--muted)';
      tr.appendChild(td);
      ipBody.appendChild(tr);
      return;
    }
    ips.forEach((item) => {
      const tr = document.createElement('tr');
      tr.appendChild(el('td', item.ip, 'mono'));
      tr.appendChild(el('td', item.count, 'mono'));
      ipBody.appendChild(tr);
    });
  }

  // Cluster: Local Workers
  function renderLocalWorkers(workers) {
    const wBody = $('workersTable');
    const wMob = $('workersMobile');
    const woBody = $('workerOverviewBotsTable');
    if (wBody) wBody.innerHTML = '';
    if (wMob) wMob.innerHTML = '';
    if (woBody) woBody.innerHTML = '';

    if (!workers.length) {
      if (wBody) wBody.innerHTML = '<tr><td colspan="7" style="color:var(--muted);">No local bot sessions active on this node.</td></tr>';
      if (woBody) woBody.innerHTML = '<tr><td colspan="7" style="color:var(--muted);">No local or leased bot sessions active yet on this worker.</td></tr>';
      if (wMob) wMob.appendChild(el('div', 'No local bot sessions active on this node.', 'muted'));
      return;
    }

    workers.forEach((w) => {
      const pingRes = lastPingMap[w.id];
      const pingText = pingRes ? (pingRes.ok ? `${pingRes.latency_ms} ms` : pingRes.error) : '-';

      const makeClearBtn = () => {
        const cBtn = el('button', 'Clear Cooldown', 'btn btn-sm');
        cBtn.type = 'button';
        cBtn.addEventListener('click', async () => {
          try {
            await api(`${ADMIN_BASE}/api/workers/${encodeURIComponent(w.id)}/clear-cooldown`, { method: 'POST' });
            showToast(`Cooldown cleared for ${w.id}`);
            loadOverview();
          } catch (err) {
            showToast(err.message);
          }
        });
        return cBtn;
      };

      if (wBody) {
        const tr = document.createElement('tr');
        tr.appendChild(el('td', w.id, 'mono'));
        tr.appendChild(el('td', 'Bot (0-4GB)'));
        const stTd = document.createElement('td');
        stTd.appendChild(el('span', w.healthy ? 'Connected' : 'Down', 'badge ' + (w.healthy ? 'badge-ok' : 'badge-err')));
        tr.appendChild(stTd);
        tr.appendChild(el('td', w.active_streams, 'mono'));
        tr.appendChild(el('td', w.cooldown_sec > 0 ? `${w.cooldown_sec}s` : 'None', 'mono'));
        tr.appendChild(el('td', pingText, 'mono'));
        const actTd = document.createElement('td');
        if (w.cooldown_sec > 0) actTd.appendChild(makeClearBtn());
        else actTd.textContent = '-';
        tr.appendChild(actTd);
        wBody.appendChild(tr);
      }

      if (woBody) {
        const trW = document.createElement('tr');
        trW.appendChild(el('td', w.id, 'mono'));
        trW.appendChild(el('td', 'Worker Bot'));
        const stTdW = document.createElement('td');
        stTdW.appendChild(el('span', w.healthy ? 'Connected' : 'Down', 'badge ' + (w.healthy ? 'badge-ok' : 'badge-err')));
        trW.appendChild(stTdW);
        trW.appendChild(el('td', w.active_streams, 'mono'));
        trW.appendChild(el('td', w.cooldown_sec > 0 ? `${w.cooldown_sec}s` : 'None', 'mono'));
        trW.appendChild(el('td', pingText, 'mono'));
        const actTdW = document.createElement('td');
        if (w.cooldown_sec > 0) actTdW.appendChild(makeClearBtn());
        else actTdW.textContent = '-';
        trW.appendChild(actTdW);
        woBody.appendChild(trW);
      }

      if (wMob) {
        const card = el('div', null, 'm-card');
        const top = el('div', null, 'm-card-top');
        top.appendChild(el('div', w.id, 'm-card-title mono'));
        top.appendChild(el('span', w.healthy ? 'Connected' : 'Down', 'badge ' + (w.healthy ? 'badge-ok' : 'badge-err')));
        const metrics = el('div', null, 'm-card-metrics');
        [
          ['Streams', w.active_streams],
          ['Cooldown', w.cooldown_sec > 0 ? `${w.cooldown_sec}s` : 'None'],
          ['Ping', pingText],
        ].forEach(([lbl, val]) => {
          const box = el('div', null, 'm-metric');
          box.appendChild(el('div', lbl, 'm-metric-lbl'));
          box.appendChild(el('div', val, 'm-metric-val'));
          metrics.appendChild(box);
        });
        card.append(top, metrics);
        if (w.cooldown_sec > 0) {
          const acts = el('div', null, 'm-card-actions');
          acts.appendChild(makeClearBtn());
          card.appendChild(acts);
        }
        wMob.appendChild(card);
      }
    });
  }

  // Version Comparison
  function commitsMatch(a, b) {
    const na = String(a || '').trim().replace(/\*+$/, '').toLowerCase();
    const nb = String(b || '').trim().replace(/\*+$/, '').toLowerCase();
    if (!na || !nb || na === 'unknown' || nb === 'unknown') return false;
    if (na.length >= 7 && nb.length >= 7) return na.startsWith(nb) || nb.startsWith(na);
    return na === nb;
  }

  function workerVersionStatus(n, ref) {
    const lbl = (n.version_label || '').trim() || (n.version ? (`v${n.version}` + (n.commit ? ` (${n.commit})` : '')) : '');
    if (!lbl) {
      return {
        label: '',
        badgeText: n.healthy ? 'Legacy (no version)' : '',
        badgeClass: 'badge-warn',
      };
    }
    if (!ref || (!ref.version && !ref.commit)) {
      return { label: lbl, badgeText: '', badgeClass: '' };
    }
    const verSame = !!ref.version && !!n.version && n.version.trim() === ref.version.trim();
    const refHasSha = !!(ref.commit || '').trim();
    const nodeHasSha = !!(n.commit || '').trim();
    const isBranchNode = n.tier === 'stream_app' || n.node_role === 'stream_app';
    if (refHasSha && nodeHasSha) {
      if (verSame && commitsMatch(n.commit, ref.commit)) return { label: lbl, badgeText: 'Latest', badgeClass: 'badge-ok' };
      if (verSame && isBranchNode) return { label: lbl, badgeText: 'Synced', badgeClass: 'badge-ok' };
      return { label: lbl, badgeText: 'Outdated', badgeClass: 'badge-warn' };
    }
    if (verSame && !refHasSha && !nodeHasSha) return { label: lbl, badgeText: 'Latest', badgeClass: 'badge-ok' };
    if (verSame) return { label: lbl, badgeText: 'Release Match', badgeClass: 'badge-info' };
    return { label: lbl, badgeText: 'Outdated', badgeClass: 'badge-warn' };
  }

  // Cluster: Remote Worker Nodes
  function renderRemoteWorkers(nodes, refBuild) {
    const rBody = $('remoteWorkersTable');
    const rMob = $('remoteWorkersMobile');
    const ref = refBuild || primaryBuild;
    if (rBody) rBody.innerHTML = '';
    if (rMob) rMob.innerHTML = '';

    if (!nodes.length) {
      if (rBody) {
        const tr = document.createElement('tr');
        const td = el('td', 'No remote worker nodes configured. Add STREAM_WORKER_NODES or HYBRID_WORKER_NODES under Settings.');
        td.colSpan = 11;
        td.style.color = 'var(--muted)';
        tr.appendChild(td);
        rBody.appendChild(tr);
      }
      if (rMob) rMob.appendChild(el('div', 'No remote worker nodes configured.', 'muted'));
      return;
    }

    nodes.forEach((n) => {
      const tierVal = n.tier || (n.node_role === 'stream_app' ? 'stream_app' : 'worker');
      let tierLabel = 'Tier-2 DL + Overflow';
      let tierCls = '';
      if (tierVal === 'stream_app') {
        tierLabel = 'Tier-1 App Stream';
        tierCls = 'badge-info';
      } else if (tierVal === 'hybrid') {
        tierLabel = 'Tier-2 Hybrid';
        tierCls = 'badge-info';
      } else if (tierVal === 'standby') {
        tierLabel = 'Tier-3 Standby';
        tierCls = 'badge-warn';
      }

      const isStandbyIdle = tierVal === 'standby' && !n.healthy && !n.error;
      const stText = isStandbyIdle ? 'Standby Idle' : (n.healthy ? 'Online' : (n.error || 'Offline'));
      const stCls = isStandbyIdle ? 'badge-info' : (n.healthy ? 'badge-ok' : 'badge-err');
      const vs = workerVersionStatus(n, ref);

      const botReady = n.bot_ready ?? n.bot_workers ?? 0;
      const botTotal = n.bot_total ?? n.bot_workers ?? 0;
      const botsStr = `${botReady}/${botTotal}`;
      const streamsStr = `${n.active_streams || 0}/${n.max_concurrent_streams || 0}`;
      const streamSplit = `(${n.active_app_streams || 0}a/${n.active_watch_streams || 0}w/${n.active_downloads || 0}d)`;
      const mbpsStr = n.ewma_chunk_bps ? `${((n.ewma_chunk_bps * 8) / 1000000).toFixed(1)} Mbps` : '-';
      const ttfbStr = n.ewma_ttfb_ms ? `${n.ewma_ttfb_ms}ms` : '-';
      const rssStr = `${n.rss_mb || 0}/${n.mem_limit_mb || 0}M`;
      const scoreStr = n.load_score !== undefined ? Number(n.load_score).toFixed(1) : '0.0';
      const syncStr = `${n.sync_source || '-'} • ${n.latency_ms || 0}ms`;

      const makeSsoLink = () => {
        const a = el('a', 'Open Admin', 'btn btn-sm');
        a.href = `${ADMIN_BASE}/api/remote-workers/sso?url=${encodeURIComponent(n.url)}`;
        a.target = '_blank';
        a.rel = 'noopener';
        return a;
      };

      if (rBody) {
        const tr = document.createElement('tr');
        tr.appendChild(el('td', n.url, 'mono'));

        const tierTd = document.createElement('td');
        tierTd.appendChild(el('span', tierLabel, 'badge ' + tierCls));
        if (n.elastic_state) {
          const esCls = (n.elastic_state === 'app_borrowed' || n.elastic_state === 'standby_active')
            ? 'badge-ok'
            : (n.elastic_state === 'preempted' || n.elastic_state === 'standby_prearmed' ? 'badge-warn' : '');
          const es = el('span', n.elastic_state, 'badge ' + esCls);
          es.style.marginLeft = '6px';
          tierTd.appendChild(es);
        }
        tr.appendChild(tierTd);

        const stTd = document.createElement('td');
        stTd.appendChild(el('span', stText, 'badge ' + stCls));
        tr.appendChild(stTd);

        tr.appendChild(el('td', n.node_role || n.mode || '-'));

        const verTd = document.createElement('td');
        if (vs.label) {
          verTd.appendChild(el('span', vs.label, 'mono'));
          if (vs.badgeText) {
            const sp = el('span', vs.badgeText, 'badge ' + vs.badgeClass);
            sp.style.marginLeft = '6px';
            verTd.appendChild(sp);
          }
        } else if (vs.badgeText) {
          verTd.appendChild(el('span', vs.badgeText, 'badge ' + vs.badgeClass));
        } else {
          verTd.textContent = '-';
        }
        if (n.build_time) verTd.title = `Built: ${n.build_time}`;
        tr.appendChild(verTd);

        tr.appendChild(el('td', botsStr, 'mono'));
        tr.appendChild(el('td', `${streamsStr} ${streamSplit}`, 'mono'));
        tr.appendChild(el('td', `${mbpsStr} / ${ttfbStr}`, 'mono'));
        tr.appendChild(el('td', `${rssStr} • ${scoreStr}`, 'mono'));
        tr.appendChild(el('td', syncStr, 'mono'));

        const actTd = document.createElement('td');
        actTd.style.display = 'flex';
        actTd.style.gap = '6px';
        actTd.appendChild(makeSsoLink());
        const rDel = el('button', 'Remove', 'btn btn-sm btn-danger');
        rDel.type = 'button';
        rDel.addEventListener('click', () => openRemoveNodeModal({
          node_url: n.url,
          role: tierVal,
          ssh_linked: false,
          leased_bots: Array.isArray(n.leased_bot_ids) ? n.leased_bot_ids.length : 0,
        }));
        actTd.appendChild(rDel);
        tr.appendChild(actTd);
        rBody.appendChild(tr);
      }

      if (rMob) {
        const card = el('div', null, 'm-card');
        const top = el('div', null, 'm-card-top');
        const left = document.createElement('div');
        left.appendChild(el('div', n.url, 'm-card-title mono'));
        left.appendChild(el('div', `${tierLabel}${n.elastic_state ? ' • ' + n.elastic_state : ''}`, 'muted'));
        top.append(left, el('span', stText, 'badge ' + stCls));

        const metrics = el('div', null, 'm-card-metrics');
        [
          ['Bots', botsStr],
          ['Streams', streamsStr],
          ['Speed', mbpsStr],
        ].forEach(([lbl, val]) => {
          const box = el('div', null, 'm-metric');
          box.appendChild(el('div', lbl, 'm-metric-lbl'));
          box.appendChild(el('div', val, 'm-metric-val'));
          metrics.appendChild(box);
        });

        const foot = el('div', null, 'm-card-actions');
        if (vs.badgeText) foot.appendChild(el('span', `${vs.label || ''} ${vs.badgeText}`.trim(), 'badge ' + vs.badgeClass));
        foot.appendChild(makeSsoLink());
        const rMobDel = el('button', 'Remove', 'btn btn-sm btn-danger');
        rMobDel.type = 'button';
        rMobDel.addEventListener('click', () => openRemoveNodeModal({
          node_url: n.url,
          role: tierVal,
          ssh_linked: false,
          leased_bots: Array.isArray(n.leased_bot_ids) ? n.leased_bot_ids.length : 0,
        }));
        foot.appendChild(rMobDel);
        card.append(top, metrics, foot);
        rMob.appendChild(card);
      }
    });
  }

  function renderStepTailDrawer(steps, wrapEl, boxEl, badgeEl) {
    if (!wrapEl || !boxEl) return;
    const allLines = [];
    (steps || []).forEach((s) => {
      if (s && s.tail) {
        String(s.tail).split('\n').forEach((ln) => {
          if (ln.trim()) allLines.push(ln);
        });
      }
    });
    if (!allLines.length) {
      wrapEl.classList.add('hidden');
      boxEl.innerHTML = '';
      if (badgeEl) badgeEl.textContent = '0 lines';
      return;
    }
    const atBottom = (boxEl.scrollHeight - boxEl.scrollTop - boxEl.clientHeight) < 28;
    wrapEl.classList.remove('hidden');
    if (badgeEl) badgeEl.textContent = `${allLines.length} line${allLines.length === 1 ? '' : 's'}`;
    boxEl.innerHTML = '';
    allLines.forEach((ln) => {
      const lower = ln.toLowerCase();
      let cls = '';
      if (lower.includes('[err]') || lower.includes('failed')) cls = 'log-err';
      else if (lower.includes('[warn]') || lower.includes('503') || lower.includes('stopping')) cls = 'log-warn';
      else if (lower.includes('[ok]') || lower.includes('verified') || lower.includes('healthy')) cls = 'log-ok';
      else if (lower.includes('[dns]') || lower.includes('[ssh]') || lower.includes('[apt]') || lower.includes('[caddy]') || lower.includes('[bin]') || lower.includes('[swap]')) cls = 'log-info';
      boxEl.appendChild(el('div', ln, cls));
    });
    if (atBottom || boxEl.scrollTop === 0) {
      boxEl.scrollTop = boxEl.scrollHeight;
    }
  }

  // Cluster: VPS Fleet
  function renderFleetJob(job) {
    const panel = $('fleetJobPanel');
    if (!panel || !job) return;
    panel.style.display = '';
    if ($('fleetJobTitle')) $('fleetJobTitle').textContent = `${job.job_id} (${job.job_type})`;
    const badge = $('fleetJobBadge');
    if (badge) {
      badge.textContent = job.status;
      badge.className = 'badge ' + (
        job.status === 'completed' ? 'badge-ok' : (job.status === 'failed' ? 'badge-err' : 'badge-info')
      );
    }
    const alertEl = $('fleetJobAlert');
    if (alertEl) {
      if (job.last_error) {
        alertEl.textContent = job.last_error;
        alertEl.classList.remove('hidden');
      } else {
        alertEl.classList.add('hidden');
      }
    }
    renderStepTailDrawer(job.steps || [], $('fleetJobLogWrap'), $('fleetJobLogBox'), null);
    const stepsEl = $('fleetJobSteps');
    if (!stepsEl) return;
    stepsEl.innerHTML = '';
    (job.steps || []).forEach((s) => {
      const row = document.createElement('div');
      row.style.cssText = 'display:flex;justify-content:space-between;align-items:flex-start;gap:10px;padding:6px 10px;border-radius:8px;border:1px solid var(--border);background:var(--surface-2);font-size:0.82rem;';
      const left = document.createElement('div');
      left.appendChild(el('strong', s.label || s.key));
      if (s.message) {
        const msg = el('div', s.message);
        msg.style.cssText = 'color:var(--muted);font-size:0.78rem;margin-top:2px;white-space:pre-wrap;word-break:break-word;';
        left.appendChild(msg);
      }
      const stCls = s.status === 'done'
        ? 'badge-ok'
        : (s.status === 'failed' ? 'badge-err' : (s.status === 'skipped' ? 'badge-warn' : (s.status === 'running' ? 'badge-info' : '')));
      row.append(left, el('span', s.status, 'badge ' + stCls));
      stepsEl.appendChild(row);
    });
  }

  function pollFleetJob(jobId) {
    clearInterval(fleetJobPollTimer);
    const tick = async () => {
      try {
        const res = await api(`${ADMIN_BASE}/api/onboarding/jobs/${encodeURIComponent(jobId)}`);
        if (res.job) {
          renderFleetJob(res.job);
          if (res.job.status !== 'queued' && res.job.status !== 'running') {
            clearInterval(fleetJobPollTimer);
            loadVpsFleet();
            loadOverview();
          }
        }
      } catch (_) {
        clearInterval(fleetJobPollTimer);
      }
    };
    tick();
    fleetJobPollTimer = setInterval(tick, 1800);
  }

  function openAttachOrEditVpsModal(mode, nodeObj) {
    const titleEl = $('avModalTitle');
    const descEl = $('avModalDesc');
    const saveBtn = $('avSaveBtn');
    const urlInp = $('avNodeUrl');
    const regCb = $('avRegisterCluster');
    attachEditHost = '';

    if (mode === 'edit' && nodeObj) {
      attachEditHost = hostFromNodeUrl(nodeObj.node_url);
      if (titleEl) titleEl.textContent = `Edit Fleet VPS: ${attachEditHost}`;
      if (descEl) descEl.textContent = 'Update role, service unit, or SSH credentials (leave password and key blank to keep saved credentials).';
      if (saveBtn) saveBtn.textContent = 'Save Node Changes';
      if (urlInp) {
        urlInp.value = nodeObj.node_url || '';
        urlInp.disabled = true;
      }
      if (regCb) regCb.checked = true;
    } else if (mode === 'link' && nodeObj) {
      if (titleEl) titleEl.textContent = `Link SSH for ${hostFromNodeUrl(nodeObj.node_url)}`;
      if (descEl) descEl.textContent = 'Node is active in cluster routing. Add its SSH Password or Private Key once to enable 1-click GitHub updates, restarts, and remote logs.';
      if (saveBtn) saveBtn.textContent = 'Link SSH to Fleet';
      if (urlInp) {
        urlInp.value = nodeObj.node_url || '';
        urlInp.disabled = true;
      }
      if (regCb) regCb.checked = false;
    } else {
      if (titleEl) titleEl.textContent = 'Attach Existing VPS to Fleet';
      if (descEl) descEl.textContent = 'Enroll existing VPS nodes using either an SSH Password or OpenSSH Private Key.';
      if (saveBtn) saveBtn.textContent = 'Attach VPS Node';
      if (urlInp) {
        urlInp.value = '';
        urlInp.disabled = false;
      }
      if (regCb) regCb.checked = false;
    }

    if ($('avRole')) $('avRole').value = nodeObj?.role || 'hybrid';
    if ($('avSshHost')) $('avSshHost').value = nodeObj?.ssh_host || (nodeObj ? hostFromNodeUrl(nodeObj.node_url) : '');
    if ($('avSshPort')) $('avSshPort').value = nodeObj?.ssh_port || 22;
    if ($('avSshUser')) $('avSshUser').value = nodeObj?.ssh_user || 'root';
    if ($('avServiceName')) {
      $('avServiceName').value = nodeObj?.service_name || '';
      $('avServiceName').placeholder = ($('avRole')?.value === 'stream_app') ? 'tg-dirl-node3.service' : 'tg-dirl.service';
    }
    if ($('avSshPass')) $('avSshPass').value = '';
    clearAttachModalKeyPicker();
    $('attachVpsModal')?.classList.remove('hidden');
  }

  function openRemoveNodeModal(nodeObj) {
    if (!nodeObj || !nodeObj.node_url) return;
    pendingRemoveNode = nodeObj;
    const match = lastFleetNodes.find((x) => x.node_url === nodeObj.node_url);
    const effective = match ? { ...nodeObj, ...match } : nodeObj;
    pendingRemoveNode = effective;
    const sshLinked = !!effective.ssh_linked;
    if ($('rnNodeTitle')) $('rnNodeTitle').textContent = effective.node_url;
    if ($('rnNodeMeta')) {
      const bits = [
        `Role: ${effective.role || 'worker'}`,
        `Leased bots: ${effective.leased_bots || 0}`,
        sshLinked ? 'SSH Linked' : 'Unlinked SSH',
      ];
      $('rnNodeMeta').textContent = bits.join(' • ');
    }
    if ($('rnDrainCluster')) $('rnDrainCluster').checked = true;
    const stopCb = $('rnStopService');
    const stopWrap = $('rnStopWrap');
    if (stopCb) {
      stopCb.checked = false;
      stopCb.disabled = !sshLinked;
    }
    if (stopWrap) stopWrap.style.opacity = sshLinked ? '1' : '0.5';
    $('removeNodeModal')?.classList.remove('hidden');
  }

  function renderVpsFleetList(nodes) {
    if (Array.isArray(nodes)) lastFleetNodes = nodes;
    const tbody = $('vpsFleetTable');
    const mob = $('vpsFleetMobile');
    if (!tbody && !mob) return;
    if (tbody) tbody.innerHTML = '';
    if (mob) mob.innerHTML = '';

    const list = (lastFleetNodes || []).filter((n) => {
      if (vpsFleetFilter === 'linked') return !!n.ssh_linked;
      if (vpsFleetFilter === 'unlinked') return !n.ssh_linked;
      return true;
    });

    if (!list.length) {
      const emptyMsg = lastFleetNodes.length
        ? `No VPS nodes match "${vpsFleetFilter}".`
        : 'No VPS fleet nodes found. Click "+ Attach Existing VPS" or launch Onboarding.';
      if (tbody) tbody.innerHTML = `<tr><td colspan="7" style="color:var(--muted);">${emptyMsg}</td></tr>`;
      if (mob) mob.appendChild(el('div', emptyMsg, 'muted'));
      return;
    }

    list.forEach((n) => {
      const host = hostFromNodeUrl(n.node_url);
      const effVer = n.live_version || n.installed_version || '';
      const effCommit = n.live_commit || n.installed_commit || '';
      const verStr = effVer ? `v${effVer}${effCommit ? ' (' + effCommit + ')' : ''}` : (effCommit || '-');
      const linked = !!n.ssh_linked;
      const stText = !linked ? 'Unlinked SSH' : (n.status || 'unknown');
      const stCls = !linked ? 'badge-warn' : (n.status === 'ready' ? 'badge-ok' : (n.status === 'error' ? 'badge-err' : 'badge-warn'));
      const roleSvc = `${n.role || '-'} • ${n.service_name || '-'}${n.live_bots ? ' • ' + n.live_bots + ' bots' : ''}`;

      const buildActions = () => {
        const wrap = document.createDocumentFragment();
        if (!linked) {
          const linkBtn = el('button', 'Link SSH', 'btn btn-sm btn-primary');
          linkBtn.type = 'button';
          linkBtn.addEventListener('click', () => openAttachOrEditVpsModal('link', n));
          wrap.appendChild(linkBtn);
        } else {
          const upBtn = el('button', 'Update', 'btn btn-sm btn-primary');
          upBtn.type = 'button';
          upBtn.addEventListener('click', async () => {
            if (!window.confirm(`Upgrade ${n.node_url} from GitHub release?`)) return;
            try {
              showToast(`Upgrading ${host} from GitHub...`);
              const r = await api(`${ADMIN_BASE}/api/vps-fleet/nodes/${encodeURIComponent(host)}/upgrade`, { method: 'POST' });
              showToast(`${host} -> v${r.health?.version || r.node?.installed_version || 'updated'}`);
              loadVpsFleet();
              loadOverview();
            } catch (err) {
              showToast(`Upgrade ${host}: ${err.message}`);
            }
          });

          const rsBtn = el('button', 'Restart', 'btn btn-sm');
          rsBtn.type = 'button';
          rsBtn.addEventListener('click', async () => {
            try {
              showToast(`Restarting ${n.service_name || host}...`);
              await api(`${ADMIN_BASE}/api/vps-fleet/nodes/${encodeURIComponent(host)}/restart`, { method: 'POST' });
              showToast(`Restarted ${host}`);
              loadVpsFleet();
              loadOverview();
            } catch (err) {
              showToast(`Restart ${host}: ${err.message}`);
            }
          });

          const logBtn = el('button', 'Logs', 'btn btn-sm');
          logBtn.type = 'button';
          logBtn.addEventListener('click', async () => {
            try {
              showToast(`Fetching journalctl from ${host}...`);
              const r = await api(`${ADMIN_BASE}/api/vps-fleet/nodes/${encodeURIComponent(host)}/logs?lines=120`);
              if ($('fleetLogsTitle')) $('fleetLogsTitle').textContent = `Service Logs: ${n.node_url}`;
              if ($('fleetLogsBox')) $('fleetLogsBox').textContent = r.logs || '(no logs)';
              $('fleetLogsModal')?.classList.remove('hidden');
            } catch (err) {
              showToast(`Logs ${host}: ${err.message}`);
            }
          });

          const editBtn = el('button', 'Edit', 'btn btn-sm');
          editBtn.type = 'button';
          editBtn.addEventListener('click', () => openAttachOrEditVpsModal('edit', n));
          wrap.append(upBtn, rsBtn, logBtn, editBtn);
        }

        const delBtn = el('button', 'Remove', 'btn btn-sm btn-danger');
        delBtn.type = 'button';
        delBtn.addEventListener('click', () => openRemoveNodeModal(n));
        wrap.appendChild(delBtn);
        return wrap;
      };

      if (tbody) {
        const tr = document.createElement('tr');
        tr.appendChild(el('td', n.node_url, 'mono'));
        tr.appendChild(el('td', linked ? `${n.ssh_user}@${n.ssh_host}:${n.ssh_port}` : `${n.ssh_host || host} (not linked)`, 'mono'));
        tr.appendChild(el('td', roleSvc));
        tr.appendChild(el('td', n.arch || 'amd64', 'mono'));
        tr.appendChild(el('td', verStr, 'mono'));
        const stTd = document.createElement('td');
        const b = el('span', stText, 'badge ' + stCls);
        if (n.last_error) b.title = n.last_error;
        stTd.appendChild(b);
        tr.appendChild(stTd);
        const actTd = document.createElement('td');
        actTd.style.display = 'flex';
        actTd.style.gap = '6px';
        actTd.style.flexWrap = 'wrap';
        actTd.appendChild(buildActions());
        tr.appendChild(actTd);
        tbody.appendChild(tr);
      }

      if (mob) {
        const card = el('div', null, 'm-card');
        const top = el('div', null, 'm-card-top');
        const left = document.createElement('div');
        left.appendChild(el('div', n.node_url, 'm-card-title mono'));
        left.appendChild(el('div', `${n.role || '-'} • ${linked ? `${n.ssh_user}@${n.ssh_host}` : 'Not linked'}`, 'muted'));
        top.append(left, el('span', stText, 'badge ' + stCls));
        const metrics = el('div', null, 'm-card-metrics');
        [
          ['Service', n.service_name || '-'],
          ['Version', verStr],
          ['Bots', n.live_bots || String(n.leased_bots || 0)],
        ].forEach(([lbl, val]) => {
          const box = el('div', null, 'm-metric');
          box.appendChild(el('div', lbl, 'm-metric-lbl'));
          box.appendChild(el('div', val, 'm-metric-val'));
          metrics.appendChild(box);
        });
        const acts = el('div', null, 'm-card-actions');
        acts.appendChild(buildActions());
        card.append(top, metrics, acts);
        if (n.last_error) card.appendChild(el('div', n.last_error, 'err-msg'));
        mob.appendChild(card);
      }
    });
  }

  async function loadVpsFleet() {
    if (!$('vpsFleetTable') && !$('vpsFleetMobile')) return;
    try {
      const d = await api(`${ADMIN_BASE}/api/vps-fleet`);
      if (d.github_repo && $('fleetRepoBadge')) $('fleetRepoBadge').textContent = d.github_repo;
      renderVpsFleetList(d.nodes || []);
    } catch (_) {}
  }

  // Keep-Alive Monitor
  function renderKeepAlive(ka) {
    const tbody = $('keepAliveTable');
    const mob = $('keepAliveMobile');
    const badge = $('kaStatusBadge');
    if (badge) {
      if (ka && ka.enabled) {
        badge.textContent = `Active (${ka.interval_sec || 240}s)`;
        badge.className = 'badge badge-ok';
      } else {
        badge.textContent = 'Disabled';
        badge.className = 'badge';
      }
    }
    if (tbody) tbody.innerHTML = '';
    if (mob) mob.innerHTML = '';

    const list = (ka && Array.isArray(ka.statuses) && ka.statuses.length) ? ka.statuses : [];
    if (!list.length) {
      const msg = (ka && Array.isArray(ka.targets) && ka.targets.length)
        ? `${ka.targets.length} target(s) configured — waiting for first ping or click Ping Keep-Alive Now.`
        : 'No Keep-Alive target URLs configured.';
      if (tbody) tbody.innerHTML = `<tr><td colspan="6" style="color:var(--muted);">${msg}</td></tr>`;
      if (mob) mob.appendChild(el('div', msg, 'muted'));
      return;
    }

    list.forEach((st) => {
      const okCls = st.ok ? 'badge-ok' : 'badge-err';
      const okTxt = st.ok ? 'Healthy' : (st.error || 'Error');
      const codeStr = st.status_code ? String(st.status_code) : '-';
      const latStr = st.latency_ms ? `${st.latency_ms} ms` : '-';
      const cntStr = `${st.success_count || 0} / ${st.fail_count || 0}`;
      const timeStr = safeTime(st.last_ping);

      if (tbody) {
        const tr = document.createElement('tr');
        tr.appendChild(el('td', st.url, 'mono'));
        const td = document.createElement('td');
        td.appendChild(el('span', okTxt, 'badge ' + okCls));
        tr.appendChild(td);
        tr.appendChild(el('td', codeStr, 'mono'));
        tr.appendChild(el('td', latStr, 'mono'));
        tr.appendChild(el('td', cntStr, 'mono'));
        tr.appendChild(el('td', timeStr, 'mono'));
        tbody.appendChild(tr);
      }

      if (mob) {
        const card = el('div', null, 'm-card');
        const top = el('div', null, 'm-card-top');
        top.appendChild(el('div', st.url, 'm-card-title mono'));
        top.appendChild(el('span', okTxt, 'badge ' + okCls));
        const metrics = el('div', null, 'm-card-metrics');
        [
          ['HTTP', codeStr],
          ['Latency', latStr],
          ['OK/Fail', cntStr],
        ].forEach(([lbl, val]) => {
          const box = el('div', null, 'm-metric');
          box.appendChild(el('div', lbl, 'm-metric-lbl'));
          box.appendChild(el('div', val, 'm-metric-val'));
          metrics.appendChild(box);
        });
        card.append(top, metrics);
        mob.appendChild(card);
      }
    });
  }

  // Bot Pool Manager
  function botStateKey(t) {
    if (!t.enabled && t.promo_status === 'pending_promo') return 'pending_promo';
    if (!t.enabled) return 'disabled';
    if (t.leased_node) return 'leased';
    return 'free';
  }

  function renderBotPool(bp) {
    if (bp) lastBotPoolSummary = bp;
    const data = bp || lastBotPoolSummary;
    const tbody = $('botPoolTable');
    const mob = $('botPoolMobile');
    const cardsGrid = $('botPoolCardsGrid');
    const vpsBadge = $('botPoolVpsLoadBadge');
    const cntBadge = $('botPoolCountsBadge');
    const donutBox = $('bpDonutBox');
    const donutLeg = $('bpDonutLegend');
    const distBox = $('bpNodeDistBox');

    if (!data) {
      if (vpsBadge) vpsBadge.textContent = 'Bot Pool: Inactive';
      if (cntBadge) cntBadge.textContent = 'PostgreSQL required';
      if (cardsGrid) {
        cardsGrid.innerHTML = '';
        cardsGrid.appendChild(el('div', 'Central Bot Pool Controller not active on this node (enable BOT_POOL_ENABLED=true with PostgreSQL).', 'muted'));
      }
      if (tbody) tbody.innerHTML = '<tr><td colspan="7" style="color:var(--muted);">Central Bot Pool Controller not active on this node (enable BOT_POOL_ENABLED=true with PostgreSQL).</td></tr>';
      if (mob) {
        mob.innerHTML = '';
        mob.appendChild(el('div', 'Central Bot Pool Controller not active on this node.', 'muted'));
      }
      if (donutBox) donutBox.innerHTML = '';
      if (donutLeg) donutLeg.innerHTML = '';
      if (distBox) distBox.innerHTML = '';
      return;
    }

    if (vpsBadge) {
      let txt = `VPS Load: ${data.vps_load_pct || 0}%`;
      if (data.standby_spill) txt += ' • SPILLOVER';
      else if (data.standby_prearmed) txt += ' • PRE-ARM';
      vpsBadge.textContent = txt;
      vpsBadge.className = 'badge ' + (data.standby_spill ? 'badge-err' : (data.standby_prearmed ? 'badge-warn' : 'badge-info'));
    }
    if (cntBadge) {
      cntBadge.textContent = `Free: ${data.free_tokens || 0} • Leased: ${data.leased_tokens || 0} • Total: ${data.total_tokens || 0}`;
      cntBadge.className = 'badge ' + ((data.free_tokens || 0) > 0 ? 'badge-ok' : '');
    }

    const allTokens = data.tokens || [];
    const total = Math.max(1, allTokens.length);
    const leasedCnt = allTokens.filter((t) => botStateKey(t) === 'leased').length;
    const freeCnt = allTokens.filter((t) => botStateKey(t) === 'free').length;
    const pendCnt = allTokens.filter((t) => botStateKey(t) === 'pending_promo').length;
    const disCnt = allTokens.filter((t) => botStateKey(t) === 'disabled').length;
    if ($('bpBarLeased')) $('bpBarLeased').style.width = `${Math.round((leasedCnt / total) * 100)}%`;
    if ($('bpBarFree')) $('bpBarFree').style.width = `${Math.round((freeCnt / total) * 100)}%`;
    if ($('bpBarPending')) $('bpBarPending').style.width = `${Math.round((pendCnt / total) * 100)}%`;

    // Allocation Donut
    if (donutBox && donutLeg) {
      const r = 41, c = 2 * Math.PI * r;
      const svg = cpSvgEl('svg', { viewBox: '0 0 104 104', width: '108', height: '108' });
      svg.style.transform = 'rotate(-90deg)';
      svg.appendChild(cpSvgEl('circle', { cx: 52, cy: 52, r, fill: 'none', stroke: 'var(--hover)', 'stroke-width': '7.5' }));
      let off = 0;
      [[leasedCnt, 'var(--ok)'], [freeCnt, 'var(--primary)'], [pendCnt, 'var(--warn)'], [disCnt, 'var(--err)']].forEach(([v, col]) => {
        if (v <= 0) return;
        const len = (v / total) * c;
        svg.appendChild(cpSvgEl('circle', {
          cx: 52, cy: 52, r, fill: 'none', stroke: col, 'stroke-width': '7.5',
          'stroke-dasharray': `${Math.max(1, len - 2.2).toFixed(1)} ${c.toFixed(1)}`,
          'stroke-dashoffset': (-off).toFixed(1), 'stroke-linecap': 'round',
        }));
        off += len;
      });
      donutBox.innerHTML = '';
      const center = el('div', null, '');
      center.style.cssText = 'position:absolute;inset:0;display:flex;flex-direction:column;align-items:center;justify-content:center;';
      const num = el('span', String(allTokens.length), 'num');
      num.style.cssText = 'font-size:22px;font-weight:600;line-height:1;';
      const sub = el('span', 'bots', 'muted');
      sub.style.cssText = 'font-size:10px;margin-top:2px;';
      center.append(num, sub);
      donutBox.append(svg, center);

      donutLeg.innerHTML = '';
      [
        ['Leased Active', leasedCnt, 'assigned to nodes', 'var(--ok)'],
        ['Free Warm', freeCnt, 'ready to burst', 'var(--primary)'],
        ['Pending Promo', pendCnt, 'awaiting channel', 'var(--warn)'],
        ['Disabled', disCnt, 'paused / off', 'var(--err)'],
      ].forEach(([lbl, v, hint, col]) => {
        const cell = el('div', null, '');
        const top = el('div', null, 'strip-lbl');
        const dot = el('span', null, 'dot'); dot.style.background = col;
        top.append(dot, document.createTextNode(lbl));
        const valRow = el('div', null, '');
        valRow.style.cssText = 'display:flex;align-items:baseline;gap:7px;margin-top:2px;';
        const big = el('span', String(v), 'num'); big.style.cssText = 'font-size:19px;font-weight:600;';
        const sm = el('span', hint, 'muted'); sm.style.fontSize = '10.5px';
        valRow.append(big, sm);
        cell.append(top, valRow);
        donutLeg.appendChild(cell);
      });
    }

    // Per-Node Lease Distribution Bars
    if (distBox) {
      distBox.innerHTML = '';
      const nodeCounts = {};
      allTokens.forEach((t) => {
        const key = t.leased_node ? hostFromNodeUrl(t.leased_node) : 'Unassigned / Warm';
        nodeCounts[key] = (nodeCounts[key] || 0) + 1;
      });
      const entries = Object.entries(nodeCounts).sort((a, b) => b[1] - a[1]).slice(0, 5);
      if ($('bpDistMeta')) $('bpDistMeta').textContent = `${Object.keys(nodeCounts).length} bucket(s) · ${data.vps_load_pct || 0}% load`;
      if (!entries.length) {
        distBox.appendChild(el('div', 'No leases allocated yet.', 'muted'));
      } else {
        entries.forEach(([name, cnt]) => {
          const row = el('div', null, '');
          row.style.cssText = 'display:flex;align-items:center;gap:10px;font-size:11.5px;';
          const lbl = el('span', name, 'mono');
          lbl.style.cssText = 'width:128px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:var(--text-2);flex-shrink:0;';
          const trk = el('div', null, 'track'); trk.style.flex = '1';
          const fill = el('div', null, 'track-fill');
          fill.style.width = `${Math.max(4, Math.round((cnt / total) * 100))}%`;
          fill.style.background = name === 'Unassigned / Warm' ? 'var(--muted)' : 'var(--ok)';
          trk.appendChild(fill);
          const num = el('span', String(cnt), 'mono');
          num.style.cssText = 'width:24px;text-align:right;font-weight:600;';
          row.append(lbl, trk, num);
          distBox.appendChild(row);
        });
      }
    }

    const bpQ = ($('bpSearchInput')?.value || '').trim().toLowerCase();
    const tokens = allTokens.filter((t) => {
      if (botPoolFilter !== 'all' && botStateKey(t) !== botPoolFilter) return false;
      if (!bpQ) return true;
      return `${t.bot_id || ''} ${t.username || ''} ${t.leased_node || ''} ${t.pinned_node || ''} ${t.last_node || ''} ${t.notes || ''}`.toLowerCase().includes(bpQ);
    });

    if (cardsGrid) cardsGrid.classList.toggle('hidden', botPoolView !== 'cards');
    $('botPoolTableWrap')?.classList.toggle('hidden', botPoolView !== 'table');
    if (cardsGrid) cardsGrid.innerHTML = '';
    if (tbody) tbody.innerHTML = '';
    if (mob) mob.innerHTML = '';

    if (!tokens.length) {
      const msg = allTokens.length
        ? `No tokens match current filter.`
        : 'No centrally pooled bot tokens imported yet. Click "+ Import Tokens" above or run Zero-Touch Onboarding.';
      if (cardsGrid) cardsGrid.appendChild(el('div', msg, 'muted'));
      if (tbody) tbody.innerHTML = `<tr><td colspan="7" style="color:var(--muted);">${msg}</td></tr>`;
      if (mob) mob.appendChild(el('div', msg, 'muted'));
      return;
    }

    tokens.forEach((t) => {
      const sk = botStateKey(t);
      let stText = 'Disabled';
      let stCls = 'badge-err';
      if (sk === 'pending_promo') {
        stText = 'Pending Promo';
        stCls = 'badge-warn';
      } else if (sk === 'leased') {
        stText = 'Leased';
        stCls = 'badge-ok';
      } else if (sk === 'free') {
        stText = 'Free Warm';
        stCls = 'badge-info';
      }
      const expStr = safeTime(t.lease_expires_at);

      const makeActions = () => {
        const frag = document.createDocumentFragment();
        const togBtn = el('button', t.enabled ? 'Disable' : 'Enable', 'btn btn-sm');
        togBtn.type = 'button';
        togBtn.addEventListener('click', async () => {
          try {
            const res = await api(`${ADMIN_BASE}/api/bot-pool/tokens/${encodeURIComponent(t.bot_id)}/toggle`, {
              method: 'POST',
              body: JSON.stringify({ enabled: !t.enabled }),
            });
            renderBotPool(res.summary || null);
            showToast(`${t.bot_id} ${!t.enabled ? 'enabled' : 'disabled'}`);
          } catch (err) {
            showToast(err.message);
          }
        });
        frag.appendChild(togBtn);

        if (t.leased_node) {
          const drainBtn = el('button', 'Drain', 'btn btn-sm');
          drainBtn.type = 'button';
          drainBtn.addEventListener('click', async () => {
            try {
              const res = await api(`${ADMIN_BASE}/api/bot-pool/tokens/${encodeURIComponent(t.bot_id)}/drain`, { method: 'POST' });
              renderBotPool(res.summary || null);
              showToast(`Drained ${t.bot_id} back to Free Warm`);
            } catch (err) {
              showToast(err.message);
            }
          });
          frag.appendChild(drainBtn);
        }

        const pinBtn = el('button', 'Pin', 'btn btn-sm');
        pinBtn.type = 'button';
        pinBtn.addEventListener('click', async () => {
          const nextPin = window.prompt(`Pinned node URL for ${t.bot_id} (blank to unpin):`, t.pinned_node || '');
          if (nextPin === null) return;
          try {
            const res = await api(`${ADMIN_BASE}/api/bot-pool/tokens/${encodeURIComponent(t.bot_id)}/toggle`, {
              method: 'POST',
              body: JSON.stringify({ pinned_node: nextPin.trim() }),
            });
            renderBotPool(res.summary || null);
            showToast(`Updated pin for ${t.bot_id}`);
          } catch (err) {
            showToast(err.message);
          }
        });
        frag.appendChild(pinBtn);

        const delBtn = el('button', 'Delete', 'btn btn-sm btn-danger');
        delBtn.type = 'button';
        delBtn.addEventListener('click', async () => {
          if (!window.confirm(`Delete ${t.bot_id} from Central Bot Pool?`)) return;
          try {
            const res = await api(`${ADMIN_BASE}/api/bot-pool/tokens/${encodeURIComponent(t.bot_id)}`, { method: 'DELETE' });
            renderBotPool(res.summary || null);
            showToast(`Deleted ${t.bot_id}`);
          } catch (err) {
            showToast(err.message);
          }
        });
        frag.appendChild(delBtn);
        return frag;
      };

      if (cardsGrid) {
        const dotCol = sk === 'leased' ? 'var(--ok)' : (sk === 'free' ? 'var(--primary)' : (sk === 'pending_promo' ? 'var(--warn)' : 'var(--err)'));
        const card = el('div', null, 'cp-inset');
        card.style.cssText = 'display:flex;flex-direction:column;gap:10px;border:1px solid var(--border);';

        const top = el('div', null, '');
        top.style.cssText = 'display:flex;justify-content:space-between;align-items:flex-start;gap:8px;';
        const idWrap = el('div', null, '');
        idWrap.style.minWidth = '0';
        const line1 = el('div', null, '');
        line1.style.cssText = 'display:flex;align-items:center;gap:6px;';
        const dot = el('span', null, 'dot' + (sk === 'leased' ? ' dot-pulse' : ''));
        dot.style.background = dotCol;
        const bid = el('span', t.bot_id, 'mono');
        bid.style.cssText = 'font-weight:600;font-size:12.5px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;';
        line1.append(dot, bid);
        const sub = el('div', `${t.username ? '@' + t.username : (t.notes || 'unlabeled')}${t.pinned_node ? ' · pinned' : ''}`, 'mono muted');
        sub.style.cssText = 'font-size:10.5px;margin-top:2px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;';
        idWrap.append(line1, sub);
        top.append(idWrap, el('span', stText, 'badge ' + stCls));

        const mid = el('div', null, 'mono');
        mid.style.cssText = 'display:flex;justify-content:space-between;align-items:center;gap:6px;font-size:11px;color:var(--text-2);';
        const nodeTxt = t.leased_node ? hostFromNodeUrl(t.leased_node) : (t.last_node ? 'cache: ' + hostFromNodeUrl(t.last_node) : 'unassigned');
        mid.append(el('span', nodeTxt), el('span', expStr !== '-' ? 'TTL ' + expStr : (sk === 'free' ? 'warm' : sk), 'muted'));

        const acts = el('div', null, '');
        acts.style.cssText = 'display:flex;gap:6px;flex-wrap:wrap;padding-top:8px;border-top:1px solid var(--border-soft);';
        acts.appendChild(makeActions());
        card.append(top, mid, acts);
        cardsGrid.appendChild(card);
      }

      if (tbody) {
        const tr = document.createElement('tr');
        tr.appendChild(el('td', `${t.bot_id}${t.username ? ' (@' + t.username + ')' : ''}`, 'mono'));
        tr.appendChild(el('td', t.pinned_node || '-', 'mono'));
        tr.appendChild(el('td', t.leased_node || '-', 'mono'));
        tr.appendChild(el('td', t.last_node || '-', 'mono'));
        tr.appendChild(el('td', expStr, 'mono'));
        const stTd = document.createElement('td');
        stTd.appendChild(el('span', stText, 'badge ' + stCls));
        tr.appendChild(stTd);
        const actTd = document.createElement('td');
        actTd.style.display = 'flex';
        actTd.style.gap = '6px';
        actTd.style.flexWrap = 'wrap';
        actTd.appendChild(makeActions());
        tr.appendChild(actTd);
        tbody.appendChild(tr);
      }

      if (mob) {
        const card = el('div', null, 'm-card');
        const top = el('div', null, 'm-card-top');
        const left = document.createElement('div');
        left.appendChild(el('div', `${t.bot_id}${t.username ? ' (@' + t.username + ')' : ''}`, 'm-card-title mono'));
        left.appendChild(el('div', t.notes || t.pinned_node || 'Unpinned pool token', 'muted'));
        top.append(left, el('span', stText, 'badge ' + stCls));

        const metrics = el('div', null, 'm-card-metrics');
        [
          ['Leased To', t.leased_node ? hostFromNodeUrl(t.leased_node) : '-'],
          ['Last Node', t.last_node ? hostFromNodeUrl(t.last_node) : '-'],
          ['Expires', expStr],
        ].forEach(([lbl, val]) => {
          const box = el('div', null, 'm-metric');
          box.appendChild(el('div', lbl, 'm-metric-lbl'));
          box.appendChild(el('div', val, 'm-metric-val'));
          metrics.appendChild(box);
        });

        const acts = el('div', null, 'm-card-actions');
        acts.appendChild(makeActions());
        card.append(top, metrics, acts);
        mob.appendChild(card);
      }
    });
  }

  // Onboarding Wizard & Promoter
  let obSshAuthMode = 'password';

  function clearAttachModalKeyPicker() {
    if ($('avSshKey')) $('avSshKey').value = '';
    if ($('avSshKeyFile')) $('avSshKeyFile').value = '';
    if ($('avSshKeyFileBadge')) {
      $('avSshKeyFileBadge').textContent = '';
      $('avSshKeyFileBadge').classList.add('hidden');
    }
    $('avSshKeyClearBtn')?.classList.add('hidden');
  }

  function setObSshAuthMode(mode) {
    obSshAuthMode = mode === 'key' ? 'key' : 'password';
    $('obSshAuthBar')?.querySelectorAll('[data-ssh-auth]').forEach((btn) => {
      btn.classList.toggle('active', btn.dataset.sshAuth === obSshAuthMode);
    });
    $('obSshPassWrap')?.classList.toggle('hidden', obSshAuthMode !== 'password');
    $('obSshKeyWrap')?.classList.toggle('hidden', obSshAuthMode !== 'key');
  }

  function readOnboardingSSHAuthPayload() {
    if (obSshAuthMode === 'key') {
      return {
        ssh_password: $('obSshKeyPass')?.value || '',
        ssh_private_key: ($('obSshKey')?.value || '').trim(),
      };
    }
    return {
      ssh_password: $('obSshPass')?.value || '',
      ssh_private_key: '',
    };
  }

  function clearOnboardingSSHCredentials() {
    if ($('obSshPass')) $('obSshPass').value = '';
    if ($('obSshKey')) $('obSshKey').value = '';
    if ($('obSshKeyPass')) $('obSshKeyPass').value = '';
    if ($('obSshKeyFile')) $('obSshKeyFile').value = '';
    if ($('obSshKeyFileBadge')) {
      $('obSshKeyFileBadge').textContent = '';
      $('obSshKeyFileBadge').classList.add('hidden');
    }
    $('obSshKeyClearBtn')?.classList.add('hidden');
  }

  function bindSSHKeyFilePicker(cfg) {
    const fileInp = $(cfg.fileInputId);
    const upBtn = $(cfg.uploadBtnId);
    const textarea = $(cfg.textareaId);
    const badge = $(cfg.badgeId);
    const clearBtn = $(cfg.clearBtnId);

    const resetBadge = () => {
      if (badge) {
        badge.textContent = '';
        badge.classList.add('hidden');
      }
      clearBtn?.classList.add('hidden');
    };

    const loadKeyFile = async (file) => {
      if (!file) return;
      if (file.size > 65536) {
        showToast('Key file too large (max 64 KiB)');
        return;
      }
      const rawText = await file.text();
      const norm = rawText.replace(/\r\n/g, '\n').trim();
      if (!norm) {
        showToast('Selected key file is empty');
        return;
      }
      if (norm.startsWith('PuTTY-User-Key-File')) {
        showToast('PuTTY .ppk detected — export OpenSSH PEM format in PuTTYgen first');
        return;
      }
      if (textarea) textarea.value = norm + '\n';
      if (badge) {
        badge.textContent = `${file.name} (${Math.max(1, Math.round(file.size / 1024))} KiB)`;
        badge.classList.remove('hidden');
      }
      clearBtn?.classList.remove('hidden');
      showToast(`Loaded SSH key: ${file.name}`);
    };

    upBtn?.addEventListener('click', () => fileInp?.click());
    fileInp?.addEventListener('change', async () => {
      const f = fileInp.files && fileInp.files[0];
      if (f) await loadKeyFile(f);
      fileInp.value = '';
    });
    clearBtn?.addEventListener('click', () => {
      if (textarea) textarea.value = '';
      if (fileInp) fileInp.value = '';
      resetBadge();
    });
    if (textarea) {
      textarea.addEventListener('dragover', (e) => { e.preventDefault(); });
      textarea.addEventListener('drop', async (e) => {
        const f = e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0];
        if (!f) return;
        e.preventDefault();
        await loadKeyFile(f);
      });
      textarea.addEventListener('input', () => {
        if (!textarea.value.trim()) resetBadge();
        else clearBtn?.classList.remove('hidden');
      });
    }
  }

  function getSelectedObMode() {
    const checked = document.querySelector('input[name="obMode"]:checked');
    return checked ? checked.value : 'bots_only';
  }

  function syncObModeVisibility() {
    const isVps = getSelectedObMode() === 'bots_and_vps';
    $('obVpsFields')?.classList.toggle('hidden', !isVps);
    $('obPinWrap')?.classList.toggle('hidden', !isVps);
    $('obTestBtn')?.classList.toggle('hidden', !isVps);
    if (!isVps) $('obPreflightBox')?.classList.add('hidden');
  }

  function updateObTokenCounter() {
    const raw = $('obRawTokens')?.value || '';
    const tokens = parseList(raw);
    const badge = $('obTokenCountBadge');
    if (badge) badge.textContent = `${tokens.length} token${tokens.length === 1 ? '' : 's'}`;
  }

  function renderObChatCheckboxes(list, keepCheckedMap) {
    const box = $('obChatList');
    if (!box) return;
    box.innerHTML = '';
    if (!list.length) {
      box.innerHTML = '<span style="color:var(--muted);">No default chats saved yet. Click "Load My Admin Chats" or add a chat ID below.</span>';
      return;
    }
    list.forEach((c) => {
      const cid = String(c.chat_id || '').trim();
      if (!cid) return;
      const wrap = document.createElement('label');
      wrap.style.cssText = 'display:flex;align-items:center;gap:8px;padding:3px 0;cursor:pointer;';
      const cb = document.createElement('input');
      cb.type = 'checkbox';
      cb.className = 'ob-chat-cb';
      cb.value = cid;
      cb.checked = keepCheckedMap ? !!keepCheckedMap[cid] : !!(c.default || c.is_default);
      wrap.append(cb, el('span', `${c.title || cid} (${cid}${c.role ? ' • ' + c.role : ''})`));
      box.appendChild(wrap);
    });
  }

  function mergeChatSuggestions(incoming, keepUserSelection) {
    const prevChecked = {};
    if (keepUserSelection) {
      document.querySelectorAll('.ob-chat-cb:checked').forEach((cb) => {
        prevChecked[cb.value] = true;
      });
    }
    const byId = {};
    obKnownChats.forEach((c) => {
      byId[String(c.chat_id)] = c;
    });
    (incoming || []).forEach((c) => {
      const cid = String(c.chat_id || '').trim();
      if (!cid) return;
      byId[cid] = { ...(byId[cid] || {}), ...c, chat_id: cid };
    });
    obKnownChats = Object.values(byId);
    renderObChatCheckboxes(obKnownChats, keepUserSelection ? prevChecked : null);
  }

  async function loadPromoterStatus() {
    try {
      const d = await api(`${ADMIN_BASE}/api/onboarding/promoter`);
      const st = d.status || {};
      const badge = $('promoterStatusBadge');
      const ageBadge = $('promoterAgeBadge');
      const discBtn = $('disconnectPromoterBtn');
      const linkBtn = $('openPromoterModalBtn');
      const pendBtn = $('retryPendingPromoGlobalBtn');

      if (badge) {
        if (st.linked) {
          badge.textContent = `Linked: ${st.owner_username ? '@' + st.owner_username : st.owner_tg_user_id} ${st.phone_masked || ''}`.trim();
          badge.className = 'badge badge-ok';
          if (linkBtn) linkBtn.textContent = 'Relink Telegram';
          discBtn?.classList.remove('hidden');
          if (ageBadge) {
            const hrs = Number(st.session_age_hours || 0).toFixed(1);
            ageBadge.textContent = st.aged_24h_ready ? '24h+ Aged Ready' : `New Session (${hrs}h < 24h)`;
            ageBadge.className = 'badge ' + (st.aged_24h_ready ? 'badge-ok' : 'badge-warn');
            ageBadge.classList.remove('hidden');
          }
        } else {
          badge.textContent = 'Telegram Not Linked';
          badge.className = 'badge badge-warn';
          if (linkBtn) linkBtn.textContent = 'Link Owner Telegram';
          discBtn?.classList.add('hidden');
          ageBadge?.classList.add('hidden');
        }
      }

      const pendCount = Number(d.pending_promo_bots || 0);
      if (pendBtn) {
        pendBtn.classList.toggle('hidden', pendCount <= 0);
        pendBtn.textContent = `Retry Pending Promo (${pendCount})`;
      }
      if ($('navBadgePromo')) {
        $('navBadgePromo').textContent = pendCount > 0 ? `${pendCount} pend` : (st.linked ? 'Linked' : 'Auto');
      }
      if (Array.isArray(d.default_chats) && obKnownChats.length === 0) {
        mergeChatSuggestions(d.default_chats, false);
      }
    } catch (_) {}
  }

  function setPromoterModalStage(stage) {
    $('pmStepCode')?.classList.toggle('hidden', stage !== 'awaiting_code' && stage !== 'awaiting_password');
    $('pmStepPass')?.classList.toggle('hidden', stage !== 'awaiting_password');
  }

  function renderLiveOnboardingJob(job) {
    const panel = $('obLiveJobPanel');
    if (!panel || !job) return;
    activeObJobId = job.job_id;
    panel.classList.remove('hidden');
    if ($('obJobTitle')) $('obJobTitle').textContent = `${job.job_id} (${job.job_type})`;
    const badge = $('obJobBadge');
    if (badge) {
      badge.textContent = job.status;
      badge.className = 'badge ' + (
        job.status === 'completed' ? 'badge-ok' :
        job.status === 'failed' ? 'badge-err' :
        (job.status === 'awaiting_firewall' || job.status === 'partial_pending_promo') ? 'badge-warn' : 'badge-info'
      );
    }
    $('obRetryTlsBtn')?.classList.toggle('hidden', job.status !== 'awaiting_firewall');
    $('obRetryPromoBtn')?.classList.toggle('hidden', job.status !== 'partial_pending_promo');
    const alertEl = $('obJobAlert');
    if (alertEl) {
      if (job.last_error) {
        alertEl.textContent = job.last_error;
        alertEl.classList.remove('hidden');
      } else {
        alertEl.classList.add('hidden');
      }
    }
    renderStepTailDrawer(job.steps || [], $('obLiveLogWrap'), $('obLiveLogBox'), $('obLogCountBadge'));
    const list = $('obStepsList');
    if (!list) return;
    list.innerHTML = '';
    (job.steps || []).forEach((s) => {
      const row = document.createElement('div');
      row.style.cssText = 'display:flex;justify-content:space-between;align-items:flex-start;gap:10px;padding:6px 10px;border-radius:8px;border:1px solid var(--border);background:var(--surface);font-size:0.82rem;';
      const left = document.createElement('div');
      left.appendChild(el('strong', s.label || s.key));
      if (s.message) {
        const msgDiv = el('div', s.message);
        msgDiv.style.cssText = 'color:var(--muted);font-size:0.78rem;margin-top:2px;white-space:pre-wrap;word-break:break-word;';
        left.appendChild(msgDiv);
      }
      const stCls = s.status === 'done' ? 'badge-ok' : (s.status === 'failed' ? 'badge-err' : (s.status === 'warning' ? 'badge-warn' : (s.status === 'running' ? 'badge-info' : '')));
      row.append(left, el('span', s.status, 'badge ' + stCls));
      list.appendChild(row);
    });
  }

  function pollJobUntilDone(jobId) {
    clearInterval(obJobPollTimer);
    const tick = async () => {
      try {
        const res = await api(`${ADMIN_BASE}/api/onboarding/jobs/${encodeURIComponent(jobId)}`);
        if (res.job) {
          renderLiveOnboardingJob(res.job);
          if (res.job.status !== 'queued' && res.job.status !== 'running') {
            clearInterval(obJobPollTimer);
            loadOnboardingJobs();
            loadVpsFleet();
            loadOverview();
            loadPromoterStatus();
          }
        }
      } catch (_) {
        clearInterval(obJobPollTimer);
      }
    };
    tick();
    obJobPollTimer = setInterval(tick, 1500);
  }

  async function loadOnboardingJobs() {
    const tbody = $('obRecentJobsTable');
    const mob = $('obRecentJobsMobile');
    if (!tbody && !mob) return;
    try {
      const d = await api(`${ADMIN_BASE}/api/onboarding/jobs`);
      const jobs = d.jobs || [];
      if (tbody) tbody.innerHTML = '';
      if (mob) mob.innerHTML = '';

      if (!jobs.length) {
        if (tbody) tbody.innerHTML = '<tr><td colspan="6" style="color:var(--muted);">No onboarding or upgrade jobs run yet.</td></tr>';
        if (mob) mob.appendChild(el('div', 'No onboarding or upgrade jobs run yet.', 'muted'));
        return;
      }

      jobs.slice(0, 10).forEach((j) => {
        let summary = '-';
        try {
          const p = j.payload || {};
          summary = [p.node_url, p.token_count ? `${p.token_count} bot(s)` : ''].filter(Boolean).join(' • ')
            || (p.node_count ? `${p.node_count} VPS(s)` : '-');
        } catch (_) {}
        const cls = j.status === 'completed' ? 'badge-ok'
          : (j.status === 'failed' ? 'badge-err' : (j.status === 'running' || j.status === 'queued' ? 'badge-info' : 'badge-warn'));
        const tStr = safeTime(j.updated_at);

        const makeInspect = () => {
          const btn = el('button', 'Inspect', 'btn btn-sm');
          btn.type = 'button';
          btn.addEventListener('click', () => renderLiveOnboardingJob(j));
          return btn;
        };

        if (tbody) {
          const tr = document.createElement('tr');
          tr.appendChild(el('td', j.job_id, 'mono'));
          tr.appendChild(el('td', j.job_type || '-'));
          tr.appendChild(el('td', summary, 'mono'));
          const stTd = document.createElement('td');
          stTd.appendChild(el('span', j.status, 'badge ' + cls));
          tr.appendChild(stTd);
          tr.appendChild(el('td', tStr, 'mono'));
          const actTd = document.createElement('td');
          actTd.appendChild(makeInspect());
          tr.appendChild(actTd);
          tbody.appendChild(tr);
        }

        if (mob) {
          const card = el('div', null, 'm-card');
          const top = el('div', null, 'm-card-top');
          const left = document.createElement('div');
          left.appendChild(el('div', `${j.job_id} (${j.job_type || '-'})`, 'm-card-title mono'));
          left.appendChild(el('div', `${summary} • ${tStr}`, 'muted'));
          top.append(left, el('span', j.status, 'badge ' + cls));
          const acts = el('div', null, 'm-card-actions');
          acts.appendChild(makeInspect());
          card.append(top, acts);
          mob.appendChild(card);
        }
      });
    } catch (_) {}
  }

  // Catalog Sources & App Viewer Accounts
  async function loadCatalogSources() {
    const tbody = $('catalogSourcesTable');
    const mob = $('catalogSourcesMobile');
    if (!tbody && !mob) return;
    try {
      const d = await api(`${ADMIN_BASE}/api/catalog/sources`);
      const pending = Number(d.tmdb_pending || 0);
      if ($('tmdbPendingBadge')) {
        $('tmdbPendingBadge').textContent = `TMDB Queue: ${pending}`;
        $('tmdbPendingBadge').className = 'badge ' + (pending > 0 ? 'badge-warn' : 'badge-ok');
      }
      if ($('navBadgeCatalog')) {
        $('navBadgeCatalog').textContent = pending > 0 ? `${pending}q` : String((d.sources || []).length || 'DB');
      }

      const sources = d.sources || [];
      if (tbody) tbody.innerHTML = '';
      if (mob) mob.innerHTML = '';

      if (!sources.length) {
        if (tbody) tbody.innerHTML = '<tr><td colspan="6" style="color:var(--muted);">No archive channels linked yet. Add a channel ID or @username above.</td></tr>';
        if (mob) mob.appendChild(el('div', 'No archive channels linked yet.', 'muted'));
        return;
      }

      sources.forEach((src) => {
        const maxId = Number(src.max_msg_id || 0);
        const cursor = Number(src.scan_cursor || 0);
        let pct = 0;
        if (src.status === 'completed' || (maxId > 0 && cursor <= 0 && Number(src.indexed_files || 0) > 0)) {
          pct = 100;
        } else if (maxId > 0) {
          pct = Math.max(0, Math.min(100, Math.round(((maxId - cursor) / maxId) * 100)));
        }
        const stCls = src.status === 'completed' ? 'badge-ok'
          : (src.status === 'scanning' ? 'badge-info' : (src.status === 'error' ? 'badge-err' : 'badge-warn'));
        const progText = maxId > 0 ? `${pct}% (${cursor} left of ${maxId})` : `${pct}%`;

        const buildActions = () => {
          const frag = document.createDocumentFragment();
          const syncBtn = el('button', 'Scan', 'btn btn-sm btn-primary');
          syncBtn.type = 'button';
          syncBtn.addEventListener('click', async () => {
            try {
              await api(`${ADMIN_BASE}/api/catalog/sources/${encodeURIComponent(src.source_id)}/sync`, { method: 'POST' });
              showToast(`Started scan for ${src.title || src.channel_ref}`);
              loadCatalogSources();
            } catch (err) {
              showToast(err.message);
            }
          });
          const pauseBtn = el('button', 'Pause', 'btn btn-sm');
          pauseBtn.type = 'button';
          pauseBtn.addEventListener('click', async () => {
            try {
              await api(`${ADMIN_BASE}/api/catalog/sources/${encodeURIComponent(src.source_id)}/pause`, { method: 'POST' });
              showToast(`Paused ${src.title || src.channel_ref}`);
              loadCatalogSources();
            } catch (err) {
              showToast(err.message);
            }
          });
          const delBtn = el('button', 'Remove', 'btn btn-sm btn-danger');
          delBtn.type = 'button';
          delBtn.addEventListener('click', async () => {
            if (!window.confirm(`Remove archive channel ${src.title || src.channel_ref}?`)) return;
            try {
              await api(`${ADMIN_BASE}/api/catalog/sources/${encodeURIComponent(src.source_id)}`, { method: 'DELETE' });
              showToast('Channel removed');
              loadCatalogSources();
            } catch (err) {
              showToast(err.message);
            }
          });
          frag.append(syncBtn, pauseBtn, delBtn);
          return frag;
        };

        if (tbody) {
          const tr = document.createElement('tr');
          tr.appendChild(el('td', src.title || src.channel_ref || '-'));
          tr.appendChild(el('td', src.channel_id ? `-100${src.channel_id}` : src.channel_ref, 'mono'));
          const stTd = document.createElement('td');
          const b = el('span', src.status || 'idle', 'badge ' + stCls);
          if (src.last_error) b.title = src.last_error;
          stTd.appendChild(b);
          tr.appendChild(stTd);

          const progTd = document.createElement('td');
          const trk = el('div', null, 'track');
          trk.style.minWidth = '110px';
          const fill = el('div', null, 'track-fill');
          fill.style.width = `${pct}%`;
          fill.style.background = pct >= 100 ? 'var(--ok)' : 'var(--primary)';
          trk.appendChild(fill);
          progTd.append(trk, el('div', progText, 'hint'));
          tr.appendChild(progTd);

          tr.appendChild(el('td', String(src.indexed_files || 0), 'mono'));
          const actTd = document.createElement('td');
          actTd.style.display = 'flex';
          actTd.style.gap = '6px';
          actTd.appendChild(buildActions());
          tr.appendChild(actTd);
          tbody.appendChild(tr);
        }

        if (mob) {
          const card = el('div', null, 'm-card');
          const top = el('div', null, 'm-card-top');
          const left = document.createElement('div');
          left.appendChild(el('div', src.title || src.channel_ref || '-', 'm-card-title'));
          left.appendChild(el('div', src.channel_id ? `-100${src.channel_id}` : src.channel_ref, 'muted mono'));
          top.append(left, el('span', src.status || 'idle', 'badge ' + stCls));

          const metrics = el('div', null, 'm-card-metrics');
          [
            ['Progress', `${pct}%`],
            ['Cursor', String(cursor)],
            ['Indexed', String(src.indexed_files || 0)],
          ].forEach(([lbl, val]) => {
            const box = el('div', null, 'm-metric');
            box.appendChild(el('div', lbl, 'm-metric-lbl'));
            box.appendChild(el('div', val, 'm-metric-val'));
            metrics.appendChild(box);
          });

          const acts = el('div', null, 'm-card-actions');
          acts.appendChild(buildActions());
          card.append(top, metrics, acts);
          if (src.last_error) card.appendChild(el('div', src.last_error, 'err-msg'));
          mob.appendChild(card);
        }
      });
    } catch (_) {}
  }

  async function loadLiveTvStatus() {
    const badge = $('liveTvStatusBadge');
    const hint = $('liveTvMetaHint');
    if (!badge && !hint) return;
    try {
      const d = await api(`${ADMIN_BASE}/api/live/status`);
      const st = d.sync || {};
      const ch = Number(st.channel_count || 0);
      const streams = Number(st.stream_count || 0);
      const syncing = !!d.syncing;
      if (badge) {
        if (!d.enabled) {
          badge.textContent = 'Disabled';
          badge.className = 'badge badge-warn';
        } else if (syncing) {
          badge.textContent = 'Syncing...';
          badge.className = 'badge badge-info';
        } else if (st.last_status === 'error') {
          badge.textContent = `Error (${ch} ch)`;
          badge.className = 'badge badge-err';
        } else if (ch > 0) {
          badge.textContent = `${ch} Channels • ${streams} Streams`;
          badge.className = 'badge badge-ok';
        } else {
          badge.textContent = 'Never Synced';
          badge.className = 'badge';
        }
      }
      if (hint) {
        const lastSync = st.last_sync_at ? safeTime(st.last_sync_at) : 'never';
        hint.textContent = st.last_error
          ? `Last error: ${st.last_error} (cached: ${ch} channels, ${streams} streams)`
          : `Last sync: ${lastSync} • ${ch} channels (${streams} streams). Video streams directly from broadcaster CDNs to client phones.`;
      }
      if ($('syncLiveTvBtn')) {
        $('syncLiveTvBtn').disabled = syncing;
        $('syncLiveTvBtn').textContent = syncing ? 'Syncing Live TV...' : 'Sync Live TV Now';
      }
    } catch (_) {}
  }

  async function loadAppUsers() {
    const tbody = $('appUsersTable');
    const mob = $('appUsersMobile');
    if (!tbody && !mob) return;
    try {
      const d = await api(`${ADMIN_BASE}/api/app-users`);
      const users = d.users || [];
      if (tbody) tbody.innerHTML = '';
      if (mob) mob.innerHTML = '';

      if (!users.length) {
        if (tbody) tbody.innerHTML = '<tr><td colspan="5" style="color:var(--muted);">No registered viewer app accounts yet.</td></tr>';
        if (mob) mob.appendChild(el('div', 'No registered viewer app accounts yet.', 'muted'));
        return;
      }

      users.forEach((u) => {
        const stCls = u.disabled ? 'badge-err' : 'badge-ok';
        const stText = u.disabled ? 'Disabled' : 'Active';
        const loginStr = safeTime(u.last_login_at);

        const makeToggle = () => {
          const btn = el('button', u.disabled ? 'Enable' : 'Disable', 'btn btn-sm ' + (u.disabled ? '' : 'btn-danger'));
          btn.type = 'button';
          btn.addEventListener('click', async () => {
            try {
              await api(`${ADMIN_BASE}/api/app-users/${encodeURIComponent(u.username)}/toggle`, {
                method: 'POST',
                body: JSON.stringify({ disabled: !u.disabled }),
              });
              showToast(`${u.username} ${u.disabled ? 'enabled' : 'disabled'}`);
              loadAppUsers();
            } catch (err) {
              showToast(err.message);
            }
          });
          return btn;
        };

        if (tbody) {
          const tr = document.createElement('tr');
          tr.appendChild(el('td', u.username, 'mono'));
          tr.appendChild(el('td', u.display_name || '-'));
          const stTd = document.createElement('td');
          stTd.appendChild(el('span', stText, 'badge ' + stCls));
          tr.appendChild(stTd);
          tr.appendChild(el('td', loginStr, 'mono'));
          const actTd = document.createElement('td');
          actTd.appendChild(makeToggle());
          tr.appendChild(actTd);
          tbody.appendChild(tr);
        }

        if (mob) {
          const card = el('div', null, 'm-card');
          const top = el('div', null, 'm-card-top');
          const left = document.createElement('div');
          left.appendChild(el('div', u.username, 'm-card-title mono'));
          left.appendChild(el('div', `${u.display_name || 'Viewer'} • Last login ${loginStr}`, 'muted'));
          top.append(left, el('span', stText, 'badge ' + stCls));
          const acts = el('div', null, 'm-card-actions');
          acts.appendChild(makeToggle());
          card.append(top, acts);
          mob.appendChild(card);
        }
      });
    } catch (_) {}
  }

  // Files Ledger
  function renderFilesList() {
    const tbody = $('filesTable');
    const mob = $('filesMobile');
    if (!tbody && !mob) return;
    const q = ($('fileSearchInput')?.value || '').trim().toLowerCase();
    const list = q
      ? cachedFiles.filter((f) => String(f.file_name || '').toLowerCase().includes(q))
      : cachedFiles;

    if (tbody) tbody.innerHTML = '';
    if (mob) mob.innerHTML = '';

    if (!list.length) {
      const msg = cachedFiles.length ? 'No files match that filter.' : 'No direct-linked files recorded yet.';
      if (tbody) tbody.innerHTML = `<tr><td colspan="7" style="color:var(--muted);">${msg}</td></tr>`;
      if (mob) mob.appendChild(el('div', msg, 'muted'));
      return;
    }

    list.forEach((f) => {
      const fname = f.file_name || `file_${f.msg_id}`;
      const sizeStr = fmtBytes(f.size);
      const createdStr = safeTime(f.created_at);
      const watchUrl = `/watch/${encodeURIComponent(f.token)}/${encodeURIComponent(fname)}`;
      const dlUrl = `/dl/${encodeURIComponent(f.token)}/${encodeURIComponent(fname)}`;

      const buildLinks = () => {
        const frag = document.createDocumentFragment();
        const wA = el('a', 'Watch', 'btn btn-sm');
        wA.href = watchUrl;
        wA.target = '_blank';
        wA.rel = 'noopener';
        const dA = el('a', 'DL', 'btn btn-sm');
        dA.href = dlUrl;
        dA.target = '_blank';
        dA.rel = 'noopener';
        const delBtn = el('button', 'Del', 'btn btn-sm btn-danger');
        delBtn.type = 'button';
        delBtn.addEventListener('click', async () => {
          if (!window.confirm(`Remove ${fname} from Recent Files index?`)) return;
          try {
            await api(`${ADMIN_BASE}/api/files/${encodeURIComponent(f.msg_id)}`, { method: 'DELETE' });
            showToast('File entry deleted');
            loadFiles();
          } catch (err) {
            showToast(err.message);
          }
        });
        frag.append(wA, dA, delBtn);
        return frag;
      };

      if (tbody) {
        const tr = document.createElement('tr');
        tr.appendChild(el('td', fname));
        tr.appendChild(el('td', sizeStr, 'mono'));
        tr.appendChild(el('td', f.mime_type || '-', 'mono'));
        tr.appendChild(el('td', f.engine || 'Bot (0-4GB)'));
        tr.appendChild(el('td', String(f.downloads || 0), 'mono'));
        tr.appendChild(el('td', createdStr, 'mono'));
        const actTd = document.createElement('td');
        actTd.style.display = 'flex';
        actTd.style.gap = '6px';
        actTd.appendChild(buildLinks());
        tr.appendChild(actTd);
        tbody.appendChild(tr);
      }

      if (mob) {
        const card = el('div', null, 'm-card');
        const top = el('div', null, 'm-card-top');
        const left = document.createElement('div');
        left.appendChild(el('div', fname, 'm-card-title'));
        left.appendChild(el('div', `${f.mime_type || '-'} • ${f.engine || 'Bot'}`, 'muted'));
        top.append(left, el('span', sizeStr, 'badge badge-info mono'));
        const metrics = el('div', null, 'm-card-metrics');
        [
          ['Downloads', String(f.downloads || 0)],
          ['Served', fmtBytes(f.bytes_served || 0)],
          ['Created', createdStr],
        ].forEach(([lbl, val]) => {
          const box = el('div', null, 'm-metric');
          box.appendChild(el('div', lbl, 'm-metric-lbl'));
          box.appendChild(el('div', val, 'm-metric-val'));
          metrics.appendChild(box);
        });
        const acts = el('div', null, 'm-card-actions');
        acts.appendChild(buildLinks());
        card.append(top, metrics, acts);
        mob.appendChild(card);
      }
    });
  }

  async function loadFiles() {
    try {
      const d = await api(`${ADMIN_BASE}/api/files`);
      cachedFiles = d.files || [];
      renderFilesList();
    } catch (_) {}
  }

  // Logs Console
  async function loadLogs(force) {
    if (logsPaused && !force) return;
    const box = $('logBox');
    if (!box) return;
    try {
      const lvl = $('logLevelFilter')?.value || 'all';
      const d = await api(`${ADMIN_BASE}/api/logs?level=${encodeURIComponent(lvl)}`);
      const q = ($('logSearchInput')?.value || '').trim().toLowerCase();
      const entries = (d.entries || []).filter((e) => {
        if (!q) return true;
        const hay = `${e.msg || ''} ${e.logger || ''} ${e.fields ? JSON.stringify(e.fields) : ''}`.toLowerCase();
        return hay.includes(q);
      });
      box.innerHTML = '';
      if (!entries.length) {
        box.appendChild(el('div', 'No log entries match the current filter.', 'muted'));
        return;
      }
      entries.forEach((e) => {
        const row = el('div', null, 'log-row');
        const levelLower = String(e.level || 'info').toLowerCase();
        const lvlCls = levelLower === 'error' ? 'lvl-error'
          : (levelLower === 'warn' ? 'lvl-warn' : (levelLower === 'debug' ? 'lvl-debug' : 'lvl-info'));
        row.appendChild(el('span', `[${safeTime(e.ts)}] `, 'muted'));
        row.appendChild(el('span', `${String(e.level || 'INFO').toUpperCase()} `, lvlCls));
        if (e.logger) row.appendChild(el('span', `(${e.logger}) `, 'muted'));
        row.appendChild(el('span', e.msg || ''));
        if (e.fields && Object.keys(e.fields).length) {
          row.appendChild(el('span', ' ' + JSON.stringify(e.fields), 'muted'));
        }
        box.appendChild(row);
      });
      const all = d.entries || [];
      const countLvl = (lv) => all.filter((x) => String(x.level || '').toLowerCase() === lv).length;
      if ($('logCntAll')) $('logCntAll').textContent = String(all.length);
      if ($('logCntInfo')) $('logCntInfo').textContent = String(countLvl('info'));
      if ($('logCntWarn')) $('logCntWarn').textContent = String(countLvl('warn'));
      if ($('logCntErr')) $('logCntErr').textContent = String(countLvl('error'));
      if ($('logCntDebug')) $('logCntDebug').textContent = String(countLvl('debug'));
      if ($('logMetaHeader')) $('logMetaHeader').textContent = `stdout · showing ${entries.length} / ${all.length} entries`;
      cpLastVisibleLogs = entries.map((e) => `[${safeTime(e.ts)}] ${String(e.level || 'INFO').toUpperCase()} ${e.logger ? '(' + e.logger + ') ' : ''}${e.msg || ''}${e.fields ? ' ' + JSON.stringify(e.fields) : ''}`).join('\n');
    } catch (_) {}
  }

  // Settings, Catalog Prefs & App Releases
  function populateSettingsUI(d) {
    const rt = d.runtime || {};
    settingsSnapshot = rt;
    settingsDirty = false;
    $('stickySaveBar')?.classList.add('hidden');

    if ($('envExportText')) $('envExportText').value = d.env_export || '';

    // Streaming
    if ($('sPrefetch')) $('sPrefetch').value = rt.stream_prefetch_chunks ?? 2;
    if ($('sStripeBots')) $('sStripeBots').value = rt.stream_stripe_bots ?? 0;
    if ($('sMaxStreams')) $('sMaxStreams').value = rt.max_concurrent_streams ?? 48;
    if ($('sMaxIP')) $('sMaxIP').value = rt.max_streams_per_ip ?? 24;
    if ($('sCacheMB')) $('sCacheMB').value = rt.chunk_cache_mb ?? 32;
    if ($('sLogLevel')) $('sLogLevel').value = rt.log_level || 'info';

    // Routing & Keep-Alive (Deduplicated single set of IDs)
    if ($('sStreamWorkerNodes')) $('sStreamWorkerNodes').value = fmtLines(rt.stream_worker_nodes);
    if ($('sStreamOverflowPct')) $('sStreamOverflowPct').value = rt.stream_overflow_pct ?? 85;
    if ($('sHybridWorkerNodes')) $('sHybridWorkerNodes').value = fmtLines(rt.hybrid_worker_nodes);
    if ($('sStandbyWorkerNodes')) $('sStandbyWorkerNodes').value = fmtLines(rt.standby_worker_nodes);
    if ($('sEnableIdleBorrow')) $('sEnableIdleBorrow').checked = !!rt.enable_idle_stream_borrow;
    if ($('sDLQuietHold')) $('sDLQuietHold').value = rt.dl_quiet_hold_sec ?? 20;
    if ($('sBotReleaseHold')) $('sBotReleaseHold').value = rt.bot_release_hold_sec ?? 45;
    if ($('sStandbyPrearmPct')) $('sStandbyPrearmPct').value = rt.standby_prearm_pct ?? 80;
    if ($('sStandbySpillPct')) $('sStandbySpillPct').value = rt.standby_spill_pct ?? 95;
    if ($('sWorkerNodes')) $('sWorkerNodes').value = fmtLines(rt.worker_nodes);
    if ($('sWorkerRouting')) $('sWorkerRouting').value = rt.worker_routing_mode || 'mirror';
    if ($('sWorkerSelf')) $('sWorkerSelf').checked = !!rt.worker_include_self;
    if ($('sKeepAliveEnabled')) $('sKeepAliveEnabled').checked = !!rt.keepalive_enabled;
    if ($('sKeepAliveWorkers')) $('sKeepAliveWorkers').checked = !!rt.keepalive_include_workers;
    if ($('sKeepAliveInterval')) $('sKeepAliveInterval').value = rt.keepalive_interval_sec ?? 240;
    if ($('sKeepAliveURLs')) $('sKeepAliveURLs').value = fmtLines(rt.keepalive_urls);

    // Bot & Access
    if ($('sBaseURL')) $('sBaseURL').value = rt.base_url || '';
    if ($('sLinkTTL')) $('sLinkTTL').value = rt.link_ttl || '0';
    if ($('sRateLimit')) $('sRateLimit').value = rt.user_rate_limit_per_min ?? 0;
    if ($('sBrand')) $('sBrand').value = rt.brand_name || 'tg-dirl';
    if ($('sOwners')) $('sOwners').value = fmtList(rt.owner_ids);
    if ($('sAllowed')) $('sAllowed').value = fmtList(rt.allowed_users);
    if ($('sBanned')) $('sBanned').value = fmtList(rt.banned_users);
    if ($('sWatch')) $('sWatch').checked = !!rt.enable_watch_player;
    if ($('sBatch')) $('sBatch').checked = !!rt.enable_batch_links;
    if ($('sDropAuthor')) $('sDropAuthor').checked = !!rt.log_drop_author;
    if ($('sMaint')) $('sMaint').checked = !!rt.maintenance_mode;

    // Security & Admin Auth
    if ($('sAdminPath')) $('sAdminPath').value = rt.admin_path || ADMIN_BASE;
    if ($('sAdminStealth')) $('sAdminStealth').checked = !!rt.admin_stealth;
    if ($('sAdminUser')) $('sAdminUser').value = (d.boot && d.boot.admin_user) || 'admin';
    if ($('sAdminPass')) $('sAdminPass').value = '';
    if ($('sGitHubRepo')) $('sGitHubRepo').value = rt.github_repo || (d.boot && d.boot.github_repo) || 'hashir-one/AuroraPlay';

    // Catalog Prefs & Live TV Prefs
    if ($('sTmdbKey')) $('sTmdbKey').value = rt.tmdb_api_key || '';
    if ($('sAppAccessKey')) $('sAppAccessKey').value = rt.app_access_key || '';
    if ($('sDupPolicy')) $('sDupPolicy').value = rt.duplicate_edition_policy || 'keep_best';
    if ($('sAppSignup')) $('sAppSignup').checked = !!rt.enable_app_signup;
    if ($('sAutoDeleteDups')) $('sAutoDeleteDups').checked = !!rt.auto_delete_duplicates;
    if ($('sLiveTvEnabled')) $('sLiveTvEnabled').checked = rt.enable_live_tv !== false;
    if ($('sLiveSourceMode')) $('sLiveSourceMode').value = rt.iptv_source_mode || 'iptv_org';
    if ($('sLiveCustomM3U')) $('sLiveCustomM3U').value = rt.iptv_custom_m3u_url || '';
    if ($('sLiveEPGURL')) $('sLiveEPGURL').value = rt.iptv_epg_url || '';
    if ($('sLiveSyncHours')) $('sLiveSyncHours').value = rt.iptv_sync_interval_hours ?? 12;
    if ($('sLiveIncludeUnlisted')) $('sLiveIncludeUnlisted').checked = !!rt.iptv_include_unlisted;

    // Android & Desktop Release Fields
    updateReleaseUI({
      version: rt.app_version || '',
      msg_id: rt.app_apk_msg_id || 0,
      url: rt.app_apk_url || '',
      file_name: rt.app_apk_file_name || '',
      size: rt.app_apk_size || 0,
      sha256: rt.app_apk_sha256 || '',
      release_notes: rt.app_release_notes || '',
    });
    updateDesktopReleaseUI({
      version: rt.desktop_version || '',
      msg_id: rt.desktop_msg_id || 0,
      url: rt.desktop_url || '',
      file_name: rt.desktop_file_name || '',
      size: rt.desktop_size || 0,
      sha256: rt.desktop_sha256 || '',
      release_notes: rt.desktop_release_notes || '',
    });

    // Boot Summary
    const bootBody = $('bootSummaryTable');
    if (bootBody && d.boot) {
      const b = d.boot;
      bootBody.innerHTML = '';
      [
        ['Bot Mode', `${b.bot_mode || '-'} (StreamAppOnly: ${b.stream_app_only ? 'true' : 'false'})`],
        ['Node Key', b.node_key || '-'],
        ['Main Base URL', b.main_base_url || '-'],
        ['Bot Pool Enabled', `${b.bot_pool_enabled ? 'true' : 'false'} (MinAnchorBots: ${b.min_anchor_bots || 0})`],
        ['Multi Tokens / File Pool', `${b.multi_token_count || 0} / ${b.tg_file_pool_size || 0}`],
        ['API ID / Hash', `${b.api_id || 0} (${b.api_hash_masked || '-'})`],
        ['Primary Bot Token', b.bot_token_masked || '-'],
        ['Log Channel', b.log_channel || '-'],
        ['Database Mode', b.database_mode || '-'],
        ['Session Dir / Data Dir', `${b.session_dir || '-'} | ${b.data_dir || '-'}`],
        ['Secret Mode', `${b.secret_mode || '-'} (${b.secret_fingerprint || '-'})`],
        ['GitHub Updates', `${b.github_repo || 'hashir-one/AuroraPlay'}${b.github_token_set ? ' (private token configured)' : ' (public)'}`],
        ['Admin Auth', `${b.admin_user || '-'} (${b.admin_password_source || '-'}) • Path: ${b.admin_path || '-'}`],
      ].forEach(([k, v]) => {
        const tr = document.createElement('tr');
        tr.appendChild(el('td', k));
        tr.appendChild(el('td', v, 'mono'));
        bootBody.appendChild(tr);
      });
    }
  }

  function applyArtifactReleaseUI(rel, cfg) {
    if ($(cfg.verId)) $(cfg.verId).value = rel.version || '';
    if ($(cfg.msgId)) $(cfg.msgId).value = rel.msg_id ?? 0;
    if ($(cfg.urlId)) $(cfg.urlId).value = rel.url || '';
    if ($(cfg.notesId)) $(cfg.notesId).value = rel.release_notes || '';

    const ver = rel.version || '';
    const hasFile = Number(rel.size || 0) > 0 || Number(rel.msg_id || 0) > 0 || !!(rel.url || '').trim();
    if (cfg.navId && $(cfg.navId)) $(cfg.navId).textContent = ver ? `v${ver}` : cfg.navFallback;
    const badge = $(cfg.badgeId);
    if (badge) {
      if (hasFile) {
        const parts = [ver ? `v${ver}` : 'Uploaded'];
        if (rel.size) parts.push(fmtBytes(rel.size));
        badge.textContent = parts.join(' • ');
        badge.className = 'badge badge-ok';
      } else {
        badge.textContent = 'Not Uploaded';
        badge.className = 'badge';
      }
    }
    if ($(cfg.hintId)) {
      const info = [];
      if (rel.file_name) info.push(`File: ${rel.file_name}`);
      if (rel.size) info.push(`Size: ${fmtBytes(rel.size)}`);
      if (rel.msg_id) info.push(`Msg ID: ${rel.msg_id}`);
      if (rel.sha256) info.push(`SHA256: ${String(rel.sha256).slice(0, 12)}...`);
      $(cfg.hintId).textContent = info.length ? info.join(' • ') : cfg.emptyHint;
    }
  }

  function updateReleaseUI(rel) {
    applyArtifactReleaseUI(rel, {
      verId: 'sAppVersion',
      msgId: 'sAppApkMsgId',
      urlId: 'sAppApkUrl',
      notesId: 'sAppReleaseNotes',
      navId: 'navBadgeApk',
      navFallback: 'APK',
      badgeId: 'appApkStatusBadge',
      hintId: 'appApkMetaHint',
      emptyHint: 'Users download via /download/auroraplay.apk, /api/app/info OTA, or /app inside Telegram.',
    });
  }

  function updateDesktopReleaseUI(rel) {
    applyArtifactReleaseUI(rel, {
      verId: 'sDesktopVersion',
      msgId: 'sDesktopMsgId',
      urlId: 'sDesktopUrl',
      notesId: 'sDesktopReleaseNotes',
      badgeId: 'desktopSetupStatusBadge',
      hintId: 'desktopSetupMetaHint',
      emptyHint: 'Users download via /download/auroraplay-setup.exe and update inside AuroraPlay Desktop via /api/app/info.',
    });
  }

  async function loadSettings() {
    try {
      const d = await api(`${ADMIN_BASE}/api/settings`);
      populateSettingsUI(d);
    } catch (_) {}
  }

  function buildRuntimePatchFromForm() {
    const patch = {
      stream_prefetch_chunks: parseInt($('sPrefetch')?.value || '2', 10),
      stream_stripe_bots: parseInt($('sStripeBots')?.value || '0', 10),
      max_concurrent_streams: parseInt($('sMaxStreams')?.value || '48', 10),
      max_streams_per_ip: parseInt($('sMaxIP')?.value || '24', 10),
      chunk_cache_mb: parseInt($('sCacheMB')?.value || '32', 10),
      log_level: $('sLogLevel')?.value || 'info',
      stream_worker_nodes: parseList($('sStreamWorkerNodes')?.value),
      stream_overflow_pct: parseInt($('sStreamOverflowPct')?.value || '85', 10),
      hybrid_worker_nodes: parseList($('sHybridWorkerNodes')?.value),
      standby_worker_nodes: parseList($('sStandbyWorkerNodes')?.value),
      enable_idle_stream_borrow: !!$('sEnableIdleBorrow')?.checked,
      dl_quiet_hold_sec: parseInt($('sDLQuietHold')?.value || '20', 10),
      bot_release_hold_sec: parseInt($('sBotReleaseHold')?.value || '45', 10),
      standby_prearm_pct: parseInt($('sStandbyPrearmPct')?.value || '80', 10),
      standby_spill_pct: parseInt($('sStandbySpillPct')?.value || '95', 10),
      worker_nodes: parseList($('sWorkerNodes')?.value),
      worker_routing_mode: $('sWorkerRouting')?.value || 'mirror',
      worker_include_self: !!$('sWorkerSelf')?.checked,
      keepalive_enabled: !!$('sKeepAliveEnabled')?.checked,
      keepalive_include_workers: !!$('sKeepAliveWorkers')?.checked,
      keepalive_interval_sec: parseInt($('sKeepAliveInterval')?.value || '240', 10),
      keepalive_urls: parseList($('sKeepAliveURLs')?.value),
      base_url: ($('sBaseURL')?.value || '').trim(),
      link_ttl: ($('sLinkTTL')?.value || '0').trim(),
      user_rate_limit_per_min: parseInt($('sRateLimit')?.value || '0', 10),
      brand_name: ($('sBrand')?.value || '').trim(),
      owner_ids: parseIDList($('sOwners')?.value),
      allowed_users: parseIDList($('sAllowed')?.value),
      banned_users: parseIDList($('sBanned')?.value),
      enable_watch_player: !!$('sWatch')?.checked,
      enable_batch_links: !!$('sBatch')?.checked,
      log_drop_author: !!$('sDropAuthor')?.checked,
      maintenance_mode: !!$('sMaint')?.checked,
      admin_path: ($('sAdminPath')?.value || '').trim(),
      admin_stealth: !!$('sAdminStealth')?.checked,
      github_repo: ($('sGitHubRepo')?.value || '').trim(),
    };
    const u = ($('sAdminUser')?.value || '').trim();
    if (u) patch.admin_user = u;
    const p = $('sAdminPass')?.value || '';
    if (p) patch.new_admin_password = p;
    return patch;
  }

  async function saveSettings() {
    try {
      const patch = buildRuntimePatchFromForm();
      const res = await api(`${ADMIN_BASE}/api/settings`, {
        method: 'PUT',
        body: JSON.stringify(patch),
      });
      settingsDirty = false;
      $('stickySaveBar')?.classList.add('hidden');
      if ($('sAdminPass')) $('sAdminPass').value = '';
      if (res.env_export && $('envExportText')) $('envExportText').value = res.env_export;
      showToast('Settings applied live!');
      const nextPath = (res.runtime && res.runtime.admin_path) ? String(res.runtime.admin_path).replace(/\/+$/, '') : '';
      if (nextPath && nextPath !== ADMIN_BASE) {
        window.location.href = `${nextPath}/settings`;
        return;
      }
      loadOverview();
      loadSettings();
    } catch (err) {
      showToast(`Save error: ${err.message}`);
    }
  }

  // Event Wireup
  // Updates & Jenkins-Style CD Dashboard
  function stepStatusBadgeClass(status) {
    if (status === 'done' || status === 'success' || status === 'completed') return 'badge-ok';
    if (status === 'failed' || status === 'failure' || status === 'error') return 'badge-err';
    if (status === 'skipped' || status === 'cancelled' || status === 'standby') return 'badge-warn';
    if (status === 'running' || status === 'queued' || status === 'in_progress') return 'badge-info';
    return '';
  }

  function renderCDPipelineDetail(job) {
    const card = $('cdPipelineDetailCard');
    if (!card || !job) return;
    card.classList.remove('hidden');
    if ($('cdDetailJobId')) $('cdDetailJobId').textContent = `${job.job_id} (${job.job_type})`;
    const badge = $('cdDetailJobBadge');
    if (badge) {
      badge.textContent = job.status;
      badge.className = 'badge ' + stepStatusBadgeClass(job.status);
    }
    const errEl = $('cdDetailError');
    if (errEl) {
      if (job.last_error) {
        errEl.textContent = job.last_error;
        errEl.classList.remove('hidden');
      } else {
        errEl.classList.add('hidden');
      }
    }
    const stepsEl = $('cdDetailSteps');
    if (stepsEl) {
      stepsEl.innerHTML = '';
      (job.steps || []).forEach((s) => {
        const row = document.createElement('div');
        row.style.cssText = 'display:flex;justify-content:space-between;align-items:flex-start;gap:10px;padding:7px 10px;border-radius:8px;border:1px solid var(--border);background:var(--surface-2);font-size:0.82rem;';
        const left = document.createElement('div');
        left.appendChild(el('strong', s.label || s.key));
        if (s.message) {
          const msg = el('div', s.message);
          msg.style.cssText = 'color:var(--muted);font-size:0.78rem;margin-top:2px;white-space:pre-wrap;word-break:break-word;';
          left.appendChild(msg);
        }
        row.append(left, el('span', s.status, 'badge ' + stepStatusBadgeClass(s.status)));
        stepsEl.appendChild(row);
      });
    }
    renderStepTailDrawer(job.steps || [], $('cdDetailLogWrap'), $('cdDetailLogBox'), null);
  }

  function pollCDJob(jobId) {
    clearInterval(cdDetailPollTimer);
    const tick = async () => {
      try {
        const res = await api(`${ADMIN_BASE}/api/onboarding/jobs/${encodeURIComponent(jobId)}`);
        if (res.job && selectedCDJobId === jobId) {
          renderCDPipelineDetail(res.job);
          if (res.job.status !== 'queued' && res.job.status !== 'running') {
            clearInterval(cdDetailPollTimer);
            loadCDStatus(false);
            loadOverview();
          }
        }
      } catch (_) {
        clearInterval(cdDetailPollTimer);
      }
    };
    tick();
    cdDetailPollTimer = setInterval(tick, 1800);
  }

  async function loadCDStatus(forceRefresh) {
    try {
      const q = forceRefresh ? '?refresh=1' : '';
      const d = await api(`${ADMIN_BASE}/api/cd/status${q}`);
      lastCDStatus = d;
      const coord = d.coordinator || {};
      const timer = d.timer || {};
      const up = d.upstream || {};

      if ($('cdNodeRoleBadge')) {
        $('cdNodeRoleBadge').textContent = coord.node_mode === 'worker' ? 'WORKER' : 'MAIN';
        $('cdNodeRoleBadge').className = 'badge ' + (coord.ready ? 'badge-ok' : 'badge-warn');
      }
      if ($('cdKpiVer')) $('cdKpiVer').textContent = `v${coord.version || '-'}`;
      if ($('cdKpiMeta')) $('cdKpiMeta').textContent = `Commit ${coord.commit || '-'} • ${coord.arch || ''} • ${fmtDuration(coord.uptime_sec)}`;

      if ($('cdKpiUpstream')) $('cdKpiUpstream').textContent = up.commit ? `${up.release_tag || 'latest'} (${up.commit})` : (up.release_tag || 'latest');
      if ($('cdUpstreamBadge')) {
        const badgeTxt = up.update_available ? 'Update Ready' : (up.error ? 'Check Warn' : 'Synced');
        const badgeCls = up.update_available ? 'badge-warn' : (up.error ? 'badge-err' : 'badge-ok');
        $('cdUpstreamBadge').textContent = badgeTxt;
        $('cdUpstreamBadge').className = 'badge ' + badgeCls;
      }
      if ($('cdKpiUpMeta')) {
        const shaShort = up.expected_sha256 ? `${up.expected_sha256.slice(0, 12)}...` : 'no checksum';
        $('cdKpiUpMeta').textContent = up.release_title ? `${up.release_title} • SHA ${shaShort}` : shaShort;
      }
      if ($('navBadgeUpdates')) {
        $('navBadgeUpdates').textContent = up.update_available ? 'New!' : (coord.version || 'OK');
      }

      if ($('cdRepoLabel')) $('cdRepoLabel').textContent = `${coord.github_repo || '-'}${coord.github_token_set ? ' (Private PAT)' : ''}`;
      if ($('cdWorkerMasterMeta')) {
        $('cdWorkerMasterMeta').textContent = coord.master_url ? `Main Coordinator: ${coord.master_url}` : '';
      }

      const warnBox = $('cdUpstreamWarn');
      if (warnBox) {
        if (up.error) {
          warnBox.textContent = up.error;
          warnBox.classList.remove('hidden');
        } else {
          warnBox.classList.add('hidden');
        }
      }

      if (coord.node_mode !== 'worker') {
        if ($('cdRollbackBtn')) $('cdRollbackBtn').classList.toggle('hidden', !coord.rollback_available);
        if ($('cdToggleAutoMain')) $('cdToggleAutoMain').checked = !!coord.auto_update_enabled;
        if ($('cdToggleAutoFleet')) $('cdToggleAutoFleet').checked = !!coord.auto_update_fleet;

        if ($('cdKpiPolicy')) {
          $('cdKpiPolicy').textContent = coord.auto_update_enabled
            ? (coord.auto_update_fleet ? 'Main + 50/50 Fleet' : 'Main Only')
            : 'Manual Only';
        }
        if ($('cdKpiPolicySub')) {
          $('cdKpiPolicySub').textContent = timer.runner_active
            ? 'aurora-runner CD active (poll suppressed)'
            : `Poll timer: ${timer.active_state || '-'} (${timer.unit_file_state || '-'})`;
        }
        if ($('cdTimerBadge')) {
          const tOk = timer.runner_active || timer.active_state === 'active';
          $('cdTimerBadge').textContent = timer.runner_active ? 'Runner' : (timer.active_state || 'off');
          $('cdTimerBadge').className = 'badge ' + (tOk ? 'badge-ok' : 'badge-warn');
        }

        const matrix = Array.isArray(d.fleet_matrix) ? d.fleet_matrix : [];
        const syncedCount = matrix.filter((r) => r.in_sync_with_main).length;
        if ($('cdKpiFleet')) $('cdKpiFleet').textContent = `${syncedCount} / ${matrix.length} Synced`;
        if ($('cdKpiFleetSub')) $('cdKpiFleetSub').textContent = coord.commit ? `Target commit ${coord.commit}` : 'Live version check';

        const fBody = $('cdFleetMatrixTable');
        const fMob = $('cdFleetMatrixMobile');
        if (fBody) fBody.innerHTML = '';
        if (fMob) fMob.innerHTML = '';
        matrix.forEach((row) => {
          const stBadge = stepStatusBadgeClass(row.status);
          const syncCls = row.in_sync_with_main ? 'badge-ok' : 'badge-warn';
          const syncTxt = row.in_sync_with_main ? 'In Sync' : 'Outdated / Old';
          const verTxt = `v${row.installed_version || '-'}${row.installed_commit ? ` (${row.installed_commit})` : ''}`;
          const sshTxt = row.role === 'coordinator' ? 'local' : (row.ssh_linked ? (row.ssh_method || 'linked') : 'none');

          const makeUpBtn = () => {
            if (row.role === 'coordinator') return el('button', 'Poll', 'btn btn-sm');
            const b = el('button', 'Upgrade', 'btn btn-sm btn-primary');
            b.type = 'button';
            b.disabled = !row.ssh_linked;
            b.addEventListener('click', async () => {
              const host = hostFromNodeUrl(row.node_url);
              if (!window.confirm(`Upgrade ${host} from GitHub latest release?`)) return;
              try {
                b.disabled = true;
                showToast(`Upgrading ${host}...`);
                const res = await api(`${ADMIN_BASE}/api/vps-fleet/nodes/${encodeURIComponent(host)}/upgrade`, {
                  method: 'POST',
                  body: JSON.stringify({ expected_commit: coord.commit || '', soak_sec: 5, verify_tls: true, skip_if_same_commit: true }),
                });
                showToast(res.skipped ? `${host} already on ${coord.commit}` : `${host} upgraded cleanly!`);
                loadCDStatus(false);
              } catch (err) {
                showToast(err.message);
                b.disabled = false;
              }
            });
            return b;
          };

          if (fBody) {
            const tr = document.createElement('tr');
            const tdUrl = document.createElement('td');
            tdUrl.append(el('div', row.node_url || row.id, 'mono'), el('div', row.role, 'muted'));
            const tdSt = document.createElement('td');
            tdSt.appendChild(el('span', row.status || '-', 'badge ' + stBadge));
            const tdSync = document.createElement('td');
            tdSync.appendChild(el('span', syncTxt, 'badge ' + syncCls));
            const tdAct = document.createElement('td');
            const btn = makeUpBtn();
            if (row.role === 'coordinator') {
              btn.type = 'button';
              btn.addEventListener('click', () => $('cdPollNowBtn')?.click());
            }
            tdAct.appendChild(btn);
            tr.append(
              tdUrl,
              tdSt,
              el('td', verTxt, 'mono'),
              tdSync,
              el('td', `${row.service_name || '-'} (${sshTxt})`, 'mono'),
              el('td', `${row.bots_ready}/${row.bots_total} • ${row.active_streams} str`, 'mono'),
              tdAct
            );
            fBody.appendChild(tr);
          }

          if (fMob) {
            const card = el('div', null, 'm-card');
            const top = el('div', null, 'm-card-top');
            top.append(el('div', row.node_url || row.id, 'm-card-title mono'), el('span', syncTxt, 'badge ' + syncCls));
            const metrics = el('div', null, 'm-card-metrics');
            [['Role', row.role], ['Build', verTxt], ['State', row.status || '-'], ['SSH', sshTxt]].forEach(([k, v]) => {
              const box = el('div', null, 'm-metric');
              box.append(el('div', k, 'm-metric-lbl'), el('div', v, 'm-metric-val'));
              metrics.appendChild(box);
            });
            card.append(top, metrics);
            fMob.appendChild(card);
          }
        });

        const aBody = $('cdActionsTable');
        if (aBody) {
          aBody.innerHTML = '';
          const runs = Array.isArray(up.workflow_runs) ? up.workflow_runs : [];
          if (!runs.length) {
            aBody.innerHTML = '<tr><td colspan="4" style="color:var(--muted);">No workflow runs loaded.</td></tr>';
          } else {
            runs.forEach((r) => {
              const tr = document.createElement('tr');
              const wfTd = document.createElement('td');
              const titleLink = document.createElement('a');
              titleLink.href = r.html_url || '#';
              titleLink.target = '_blank';
              titleLink.rel = 'noopener';
              titleLink.textContent = r.name || 'Workflow';
              titleLink.style.color = 'var(--gold)';
              wfTd.append(titleLink, el('div', r.display_title || '', 'muted'));
              const resTd = document.createElement('td');
              const resTxt = r.conclusion || r.status || '-';
              resTd.appendChild(el('span', resTxt, 'badge ' + stepStatusBadgeClass(resTxt)));
              const updTxt = r.updated_at ? r.updated_at.replace('T', ' ').replace('Z', '') : '-';
              tr.append(wfTd, el('td', r.head_sha || '-', 'mono'), resTd, el('td', updTxt, 'mono'));
              aBody.appendChild(tr);
            });
          }
        }

        const jBody = $('cdJobsTable');
        const jobs = Array.isArray(d.jobs) ? d.jobs : [];
        if (jBody) {
          jBody.innerHTML = '';
          if (!jobs.length) {
            jBody.innerHTML = '<tr><td colspan="4" style="color:var(--muted);">No deployment jobs recorded yet.</td></tr>';
          } else {
            jobs.forEach((j) => {
              const tr = document.createElement('tr');
              const stTd = document.createElement('td');
              stTd.appendChild(el('span', j.status, 'badge ' + stepStatusBadgeClass(j.status)));
              const btnTd = document.createElement('td');
              const insBtn = el('button', 'Inspect', 'btn btn-sm');
              insBtn.type = 'button';
              insBtn.addEventListener('click', () => {
                selectedCDJobId = j.job_id;
                renderCDPipelineDetail(j);
                if (j.status === 'queued' || j.status === 'running') pollCDJob(j.job_id);
              });
              btnTd.appendChild(insBtn);
              const metaTxt = `${j.job_type} (${(j.steps || []).length} step(s))`;
              tr.append(el('td', j.job_id, 'mono'), el('td', metaTxt, 'mono'), stTd, btnTd);
              jBody.appendChild(tr);
            });
          }
        }
        if (selectedCDJobId) {
          const found = jobs.find((x) => x.job_id === selectedCDJobId);
          if (found) renderCDPipelineDetail(found);
        }

        if ($('cdTimerScheduleMeta')) {
          $('cdTimerScheduleMeta').textContent = `Last: ${timer.last_trigger || '-'} • Next: ${timer.next_elapse || '-'}`;
        }
        if ($('cdShaCompareMeta')) {
          $('cdShaCompareMeta').textContent = `Local SHA-256: ${coord.local_sha256 ? coord.local_sha256.slice(0, 16) : '-'} | GitHub Latest SHA-256: ${up.expected_sha256 ? up.expected_sha256.slice(0, 16) : '-'}`;
        }
        if ($('cdJournalBox')) {
          $('cdJournalBox').textContent = timer.journal_tail || 'No aurora-autoupdate journal entries yet on this host.';
        }
      }
    } catch (_) {}
  }

  function bindEvents() {
    initTheme();
    initChartHover();

    // Login & Logout
    $('loginForm')?.addEventListener('submit', async (e) => {
      e.preventDefault();
      if ($('loginErr')) $('loginErr').textContent = '';
      try {
        await api(`${ADMIN_BASE}/api/login`, {
          method: 'POST',
          body: JSON.stringify({
            username: ($('loginUser')?.value || '').trim(),
            password: $('loginPass')?.value || '',
          }),
        });
        if ($('loginPass')) $('loginPass').value = '';
        setAuthVisible(true);
        const slug = resolveSlugFromLocation();
        navigateTo(slug, { skipHistory: true });
        startPolling();
      } catch (err) {
        if ($('loginErr')) $('loginErr').textContent = err.message;
      }
    });

    $('logoutBtn')?.addEventListener('click', async () => {
      try {
        await api(`${ADMIN_BASE}/api/logout`, { method: 'POST' });
      } catch (_) {}
      stopPolling();
      setAuthVisible(false);
    });

    // Global Nav / Sheet / Jump Modal
    document.addEventListener('click', (e) => {
      const navLink = e.target.closest('.nav-link[data-page]');
      if (navLink) {
        e.preventDefault();
        navigateTo(navLink.dataset.page);
        return;
      }
      const mobTab = e.target.closest('.mob-tab[data-page]');
      if (mobTab) {
        navigateTo(mobTab.dataset.page);
        return;
      }
      const sheetBtn = e.target.closest('[data-sheet-page]');
      if (sheetBtn) {
        navigateTo(sheetBtn.dataset.sheetPage);
        return;
      }
      const jumpModalBtn = e.target.closest('[data-jump-modal]');
      if (jumpModalBtn) {
        navigateTo(jumpModalBtn.dataset.jumpModal);
        return;
      }
      const shortcutBtn = e.target.closest('[data-jump]');
      if (shortcutBtn) {
        navigateTo(shortcutBtn.dataset.jump);
      }
    });

    window.addEventListener('popstate', () => {
      const slug = resolveSlugFromLocation();
      navigateTo(slug, { skipHistory: true });
    });

    $('openMoreSheetBtn')?.addEventListener('click', () => $('moreSheet')?.classList.remove('hidden'));
    $('closeMoreSheetBtn')?.addEventListener('click', () => $('moreSheet')?.classList.add('hidden'));
    $('moreSheet')?.addEventListener('click', (e) => {
      if (e.target === $('moreSheet')) $('moreSheet').classList.add('hidden');
    });

    $('openJumpBtn')?.addEventListener('click', () => $('jumpModal')?.classList.remove('hidden'));
    $('closeJumpModalBtn')?.addEventListener('click', () => $('jumpModal')?.classList.add('hidden'));
    $('jumpModal')?.addEventListener('click', (e) => {
      if (e.target === $('jumpModal')) $('jumpModal').classList.add('hidden');
    });

    $('quickMaintBtn')?.addEventListener('click', async () => {
      const curMaint = !!(overviewSnap && overviewSnap.maintenance_mode);
      if (!window.confirm(`${curMaint ? 'Disable' : 'Enable'} Maintenance Mode (Owners only)?`)) return;
      try {
        await api(`${ADMIN_BASE}/api/settings`, {
          method: 'PUT',
          body: JSON.stringify({ maintenance_mode: !curMaint }),
        });
        showToast(`Maintenance mode ${!curMaint ? 'enabled' : 'disabled'}`);
        loadOverview();
        if (currentPage === 'settings') loadSettings();
      } catch (err) {
        showToast(err.message);
      }
    });

    // Cluster & Fleet
    $('probeRemoteBtn')?.addEventListener('click', async () => {
      try {
        showToast('Probing remote worker /healthz...');
        const res = await api(`${ADMIN_BASE}/api/remote-workers/probe`, { method: 'POST' });
        if (res.version || res.commit || res.version_label) {
          primaryBuild = {
            version: res.version || primaryBuild.version,
            commit: res.commit || primaryBuild.commit,
            version_label: res.version_label || primaryBuild.version_label,
          };
        }
        renderRemoteWorkers(res.remote_workers || [], primaryBuild);
        showToast('Remote worker probe complete');
      } catch (err) {
        showToast(err.message);
      }
    });

    $('pingWorkersBtn')?.addEventListener('click', async () => {
      try {
        showToast('Pinging Telegram DCs...');
        const res = await api(`${ADMIN_BASE}/api/workers/ping`, { method: 'POST' });
        lastPingMap = {};
        (res.results || []).forEach((r) => {
          lastPingMap[r.id] = r;
        });
        loadOverview();
      } catch (err) {
        showToast(err.message);
      }
    });

    $('pingKeepAliveBtn')?.addEventListener('click', async () => {
      try {
        showToast('Running keep-alive sweep...');
        const res = await api(`${ADMIN_BASE}/api/keepalive/ping`, { method: 'POST' });
        renderKeepAlive(res.keepalive || null);
        showToast('Keep-alive sweep finished');
      } catch (err) {
        showToast(err.message);
      }
    });

    $('refreshFleetBtn')?.addEventListener('click', () => loadVpsFleet());
    $('closeFleetJobBtn')?.addEventListener('click', () => {
      clearInterval(fleetJobPollTimer);
      if ($('fleetJobPanel')) $('fleetJobPanel').style.display = 'none';
    });

    $('upgradeAllFleetBtn')?.addEventListener('click', async () => {
      if (!window.confirm('Roll GitHub latest release in 50/50 health-gated waves across all saved VPS nodes?')) return;
      try {
        showToast('Starting 50/50 wave GitHub upgrade across fleet...');
        const res = await api(`${ADMIN_BASE}/api/vps-fleet/upgrade-all`, {
          method: 'POST',
          body: JSON.stringify({ stage: 'split', soak_sec: 5, verify_tls: true, skip_if_same_commit: true }),
        });
        if (res.job) {
          renderFleetJob(res.job);
          pollFleetJob(res.job.job_id);
        }
      } catch (err) {
        showToast(err.message);
      }
    });

    $('workerPingBotsBtn')?.addEventListener('click', async () => {
      try {
        showToast('Pinging local worker bots...');
        const res = await api(`${ADMIN_BASE}/api/workers/ping`, { method: 'POST' });
        lastPingMap = {};
        (res.results || []).forEach((r) => {
          lastPingMap[r.id] = r;
        });
        loadOverview();
      } catch (err) {
        showToast(err.message);
      }
    });

    $('cdRefreshBtn')?.addEventListener('click', () => loadCDStatus(true));
    $('cdCloseDetailBtn')?.addEventListener('click', () => {
      selectedCDJobId = '';
      clearInterval(cdDetailPollTimer);
      $('cdPipelineDetailCard')?.classList.add('hidden');
    });
    $('cdPollNowBtn')?.addEventListener('click', async () => {
      if (!window.confirm('Trigger autonomous Main release check / update poll now?')) return;
      try {
        const res = await api(`${ADMIN_BASE}/api/cd/poll-now`, { method: 'POST' });
        showToast(res.message || 'Poll triggered cleanly');
        setTimeout(() => loadCDStatus(true), 2000);
      } catch (err) {
        showToast(err.message);
      }
    });
    $('cdRollbackBtn')?.addEventListener('click', async () => {
      if (!window.confirm('Rollback Main Coordinator binary to N-1 .last-good and restart tg-dirl.service?')) return;
      try {
        const res = await api(`${ADMIN_BASE}/api/cd/rollback`, { method: 'POST' });
        showToast(res.message || 'Rollback triggered cleanly');
      } catch (err) {
        showToast(err.message);
      }
    });
    $('cdFleetSplitBtn')?.addEventListener('click', async () => {
      if (!window.confirm('Deploy GitHub latest release across all saved fleet workers in 50/50 health-gated waves?')) return;
      try {
        showToast('Starting 50/50 wave fleet deployment...');
        const res = await api(`${ADMIN_BASE}/api/vps-fleet/upgrade-all`, {
          method: 'POST',
          body: JSON.stringify({ stage: 'split', soak_sec: 8, verify_tls: true, skip_if_same_commit: true }),
        });
        if (res.job) {
          selectedCDJobId = res.job.job_id;
          renderCDPipelineDetail(res.job);
          pollCDJob(res.job.job_id);
          loadCDStatus(false);
        }
      } catch (err) {
        showToast(err.message);
      }
    });

    const saveCDPolicyToggles = async () => {
      const mainOn = !!$('cdToggleAutoMain')?.checked;
      const fleetOn = !!$('cdToggleAutoFleet')?.checked;
      try {
        await api(`${ADMIN_BASE}/api/settings`, {
          method: 'PUT',
          body: JSON.stringify({ auto_update_enabled: mainOn, auto_update_fleet: fleetOn }),
        });
        showToast(`Auto-update policy saved (${mainOn ? (fleetOn ? 'Main + 50/50 Fleet' : 'Main Only') : 'Manual Only'})`);
        loadCDStatus(false);
      } catch (err) {
        showToast(`Auto-update policy: ${err.message}`);
        loadCDStatus(false);
      }
    };
    $('cdToggleAutoMain')?.addEventListener('change', saveCDPolicyToggles);
    $('cdToggleAutoFleet')?.addEventListener('change', saveCDPolicyToggles);

    $('vpsFleetFilterBar')?.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-vf-filter]');
      if (!btn) return;
      vpsFleetFilter = btn.dataset.vfFilter || 'all';
      $('vpsFleetFilterBar').querySelectorAll('.pill-btn').forEach((p) => p.classList.toggle('active', p === btn));
      renderVpsFleetList(null);
    });

    $('openAttachVpsModalBtn')?.addEventListener('click', () => openAttachOrEditVpsModal('attach', null));
    $('closeAttachVpsModalBtn')?.addEventListener('click', () => $('attachVpsModal')?.classList.add('hidden'));
    $('attachVpsModal')?.addEventListener('click', (e) => {
      if (e.target === $('attachVpsModal')) $('attachVpsModal').classList.add('hidden');
    });
    $('avRole')?.addEventListener('change', () => {
      const inp = $('avServiceName');
      if (!inp) return;
      inp.placeholder = $('avRole').value === 'stream_app' ? 'tg-dirl-node3.service' : 'tg-dirl.service';
    });

    $('avSaveBtn')?.addEventListener('click', async () => {
      try {
        showToast(attachEditHost ? `Updating ${attachEditHost}...` : 'Saving VPS node to fleet...');
        const payload = {
          node_url: ($('avNodeUrl')?.value || '').trim(),
          role: $('avRole')?.value || 'hybrid',
          ssh_host: ($('avSshHost')?.value || '').trim(),
          ssh_port: parseInt($('avSshPort')?.value || '22', 10) || 22,
          ssh_user: ($('avSshUser')?.value || '').trim() || 'root',
          ssh_password: $('avSshPass')?.value || '',
          ssh_private_key: ($('avSshKey')?.value || '').trim(),
          service_name: ($('avServiceName')?.value || '').trim(),
          register_in_cluster: !!$('avRegisterCluster')?.checked,
        };
        if (attachEditHost) {
          await api(`${ADMIN_BASE}/api/vps-fleet/nodes/${encodeURIComponent(attachEditHost)}`, {
            method: 'PATCH',
            body: JSON.stringify(payload),
          });
        } else {
          await api(`${ADMIN_BASE}/api/vps-fleet/nodes`, {
            method: 'POST',
            body: JSON.stringify(payload),
          });
        }
        if ($('avSshPass')) $('avSshPass').value = '';
        clearAttachModalKeyPicker();
        $('attachVpsModal')?.classList.add('hidden');
        showToast(attachEditHost ? `Updated ${attachEditHost}!` : 'VPS node saved to fleet!');
        attachEditHost = '';
        loadVpsFleet();
        loadOverview();
      } catch (err) {
        showToast(`Save error: ${err.message}`);
      }
    });

    const closeRemoveModal = () => $('removeNodeModal')?.classList.add('hidden');
    $('closeRemoveNodeModalBtn')?.addEventListener('click', closeRemoveModal);
    $('rnCancelBtn')?.addEventListener('click', closeRemoveModal);
    $('removeNodeModal')?.addEventListener('click', (e) => {
      if (e.target === $('removeNodeModal')) closeRemoveModal();
    });
    $('rnConfirmBtn')?.addEventListener('click', async () => {
      if (!pendingRemoveNode || !pendingRemoveNode.node_url) return;
      const host = hostFromNodeUrl(pendingRemoveNode.node_url);
      const rmCluster = !!$('rnDrainCluster')?.checked;
      const stopSvc = !!$('rnStopService')?.checked && !$('rnStopService')?.disabled;
      try {
        showToast(`Removing ${host}...`);
        const qs = `remove_from_cluster=${rmCluster ? 'true' : 'false'}&drain_bots=${rmCluster ? 'true' : 'false'}&stop_service=${stopSvc ? 'true' : 'false'}`;
        const res = await api(`${ADMIN_BASE}/api/vps-fleet/nodes/${encodeURIComponent(host)}?${qs}`, { method: 'DELETE' });
        closeRemoveModal();
        const extra = res.drained_leases ? ` (drained ${res.drained_leases} bot leases)` : '';
        showToast(`Removed ${host}${extra}`);
        loadVpsFleet();
        loadOverview();
      } catch (err) {
        showToast(`Remove ${host}: ${err.message}`);
      }
    });

    $('closeFleetLogsBtn')?.addEventListener('click', () => $('fleetLogsModal')?.classList.add('hidden'));
    $('fleetLogsModal')?.addEventListener('click', (e) => {
      if (e.target === $('fleetLogsModal')) $('fleetLogsModal').classList.add('hidden');
    });

    // Bot Pool
    $('bpImportToggleBtn')?.addEventListener('click', () => {
      const panel = $('bpImportPanel');
      if (!panel) return;
      const open = panel.classList.toggle('hidden');
      if ($('bpImportToggleBtn')) $('bpImportToggleBtn').textContent = open ? '+ Import Tokens' : 'Close Import';
    });
    $('bpImportCancelBtn')?.addEventListener('click', () => {
      $('bpImportPanel')?.classList.add('hidden');
      if ($('bpImportToggleBtn')) $('bpImportToggleBtn').textContent = '+ Import Tokens';
    });
    $('bpRawTokens')?.addEventListener('input', (e) => {
      const cnt = String(e.target.value || '').split(/[\n,]+/).map((s) => s.trim()).filter(Boolean).length;
      const badgeEl = $('bpDetectedCount');
      if (badgeEl) {
        badgeEl.textContent = `${cnt} detected`;
        badgeEl.classList.toggle('hidden', cnt === 0);
      }
    });
    $('bpSearchInput')?.addEventListener('input', () => renderBotPool(null));
    $('bpViewSeg')?.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-bp-view]');
      if (!btn) return;
      botPoolView = btn.dataset.bpView || 'cards';
      $('bpViewSeg').querySelectorAll('button').forEach((b) => b.classList.toggle('active', b === btn));
      renderBotPool(null);
    });
    $('botPoolFilterBar')?.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-bp-filter]');
      if (!btn) return;
      botPoolFilter = btn.dataset.bpFilter || 'all';
      $('botPoolFilterBar').querySelectorAll('.pill-btn').forEach((p) => p.classList.toggle('active', p === btn));
      renderBotPool(null);
    });

    $('addBotPoolBtn')?.addEventListener('click', async () => {
      const raw = ($('bpRawTokens')?.value || '').trim();
      if (!raw) {
        showToast('Paste at least one bot token first');
        return;
      }
      try {
        const res = await api(`${ADMIN_BASE}/api/bot-pool/tokens`, {
          method: 'POST',
          body: JSON.stringify({
            raw,
            pinned_node: ($('bpPinnedNode')?.value || '').trim(),
            notes: ($('bpNotes')?.value || '').trim(),
          }),
        });
        if ($('bpRawTokens')) $('bpRawTokens').value = '';
        renderBotPool(res.summary || null);
        showToast(`Imported ${(res.added || []).length} token(s) encrypted cleanly!`);
      } catch (err) {
        showToast(`Import error: ${err.message}`);
      }
    });

    $('reconcileBotPoolBtn')?.addEventListener('click', async () => {
      try {
        const res = await api(`${ADMIN_BASE}/api/bot-pool/reconcile`, { method: 'POST' });
        renderBotPool(res.summary || null);
        loadOverview();
        showToast('Central Bot Pool reconciled');
      } catch (err) {
        showToast(err.message);
      }
    });

    // Onboarding Wizard & Promoter Modal
    document.querySelectorAll('input[name="obMode"]').forEach((r) => r.addEventListener('change', syncObModeVisibility));
    syncObModeVisibility();
    $('obSshAuthBar')?.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-ssh-auth]');
      if (btn) setObSshAuthMode(btn.dataset.sshAuth);
    });
    setObSshAuthMode('password');
    bindSSHKeyFilePicker({
      fileInputId: 'obSshKeyFile',
      uploadBtnId: 'obSshKeyUploadBtn',
      textareaId: 'obSshKey',
      badgeId: 'obSshKeyFileBadge',
      clearBtnId: 'obSshKeyClearBtn',
    });
    bindSSHKeyFilePicker({
      fileInputId: 'avSshKeyFile',
      uploadBtnId: 'avSshKeyUploadBtn',
      textareaId: 'avSshKey',
      badgeId: 'avSshKeyFileBadge',
      clearBtnId: 'avSshKeyClearBtn',
    });
    $('obRawTokens')?.addEventListener('input', updateObTokenCounter);
    updateObTokenCounter();

    $('openPromoterModalBtn')?.addEventListener('click', () => {
      if ($('pmErr')) $('pmErr').textContent = '';
      setPromoterModalStage('phone');
      $('promoterModal')?.classList.remove('hidden');
    });
    $('closePromoterModalBtn')?.addEventListener('click', () => $('promoterModal')?.classList.add('hidden'));
    $('promoterModal')?.addEventListener('click', (e) => {
      if (e.target === $('promoterModal')) $('promoterModal').classList.add('hidden');
    });

    $('pmSendCodeBtn')?.addEventListener('click', async () => {
      const errEl = $('pmErr');
      if (errEl) errEl.textContent = '';
      const phone = ($('pmPhoneInput')?.value || '').trim();
      if (!phone) {
        if (errEl) errEl.textContent = 'Enter phone number first';
        return;
      }
      try {
        showToast('Sending Telegram login OTP...');
        const res = await api(`${ADMIN_BASE}/api/onboarding/promoter/start`, {
          method: 'POST',
          body: JSON.stringify({ phone }),
        });
        setPromoterModalStage(res.stage);
        if (res.stage === 'linked') {
          $('promoterModal')?.classList.add('hidden');
          showToast('Owner Telegram linked!');
          loadPromoterStatus();
        } else {
          showToast('OTP sent to your Telegram app!');
        }
      } catch (err) {
        if (errEl) errEl.textContent = err.message;
      }
    });

    $('pmVerifyCodeBtn')?.addEventListener('click', async () => {
      const errEl = $('pmErr');
      if (errEl) errEl.textContent = '';
      const code = ($('pmCodeInput')?.value || '').trim();
      if (!code) {
        if (errEl) errEl.textContent = 'Enter OTP code';
        return;
      }
      try {
        const res = await api(`${ADMIN_BASE}/api/onboarding/promoter/verify-code`, {
          method: 'POST',
          body: JSON.stringify({ code }),
        });
        if (res.stage === 'awaiting_password') {
          setPromoterModalStage('awaiting_password');
          showToast('2FA Password required');
          return;
        }
        $('promoterModal')?.classList.add('hidden');
        showToast('Owner Telegram linked securely!');
        loadPromoterStatus();
      } catch (err) {
        if (errEl) errEl.textContent = err.message;
      }
    });

    $('pmVerifyPassBtn')?.addEventListener('click', async () => {
      const errEl = $('pmErr');
      if (errEl) errEl.textContent = '';
      try {
        await api(`${ADMIN_BASE}/api/onboarding/promoter/verify-password`, {
          method: 'POST',
          body: JSON.stringify({ password: $('pmPassInput')?.value || '' }),
        });
        $('promoterModal')?.classList.add('hidden');
        if ($('pmPassInput')) $('pmPassInput').value = '';
        showToast('Owner Telegram 2FA unlocked & linked!');
        loadPromoterStatus();
      } catch (err) {
        if (errEl) errEl.textContent = err.message;
      }
    });

    $('pmImportJsonBtn')?.addEventListener('click', async () => {
      const errEl = $('pmErr');
      if (errEl) errEl.textContent = '';
      const inp = $('pmSessionFile');
      if (!inp || !inp.files || !inp.files.length) {
        if (errEl) errEl.textContent = 'Choose your addbots.session.json file first';
        return;
      }
      const f = inp.files[0];
      try {
        const txt = await f.text();
        showToast('Verifying uploaded Telegram session...');
        await api(`${ADMIN_BASE}/api/onboarding/promoter/import-session`, {
          method: 'POST',
          body: JSON.stringify({ session_json: txt, created_at_ms: f.lastModified || 0 }),
        });
        $('promoterModal')?.classList.add('hidden');
        showToast('Imported & verified Telegram promoter session!');
        loadPromoterStatus();
      } catch (err) {
        if (errEl) errEl.textContent = err.message;
      }
    });

    $('disconnectPromoterBtn')?.addEventListener('click', async () => {
      if (!window.confirm('Disconnect saved Telegram promoter session from PostgreSQL?')) return;
      try {
        await api(`${ADMIN_BASE}/api/onboarding/promoter`, { method: 'DELETE' });
        showToast('Disconnected Telegram promoter');
        loadPromoterStatus();
      } catch (err) {
        showToast(err.message);
      }
    });

    $('loadPromoterChatsBtn')?.addEventListener('click', async () => {
      try {
        showToast('Fetching your Telegram channels & groups...');
        const res = await api(`${ADMIN_BASE}/api/onboarding/promoter/chats`);
        mergeChatSuggestions(res.default_chats || [], true);
        mergeChatSuggestions(res.chats || [], true);
        showToast(`Loaded ${(res.chats || []).length} admin chat(s)`);
      } catch (err) {
        showToast(`Load chats: ${err.message}`);
      }
    });

    $('obAddChatBtn')?.addEventListener('click', () => {
      const inp = $('obExtraChatInput');
      const val = (inp?.value || '').trim();
      if (!val) return;
      mergeChatSuggestions([{ chat_id: val, title: 'Custom Chat', default: true }], true);
      if (inp) inp.value = '';
      document.querySelectorAll('.ob-chat-cb').forEach((cb) => {
        if (cb.value === val) cb.checked = true;
      });
    });

    $('obToggleLogBtn')?.addEventListener('click', () => {
      const box = $('obLiveLogBox');
      const btn = $('obToggleLogBtn');
      if (!box || !btn) return;
      const hidden = box.classList.toggle('hidden');
      btn.textContent = hidden ? 'Show' : 'Hide';
    });

    $('obTestBtn')?.addEventListener('click', async () => {
      const box = $('obPreflightBox');
      const auth = readOnboardingSSHAuthPayload();
      const body = {
        node_url: ($('obNodeUrl')?.value || '').trim(),
        ssh_host: ($('obSshHost')?.value || '').trim(),
        ssh_port: parseInt($('obSshPort')?.value || '22', 10) || 22,
        ssh_user: ($('obSshUser')?.value || '').trim() || 'ubuntu',
        ssh_password: auth.ssh_password,
        ssh_private_key: auth.ssh_private_key,
      };
      if (box) {
        box.classList.remove('hidden');
        box.innerHTML = '';
        box.appendChild(el('span', 'Testing DNS Grey-Cloud, SSH auth, disk space, and ports 80/443...', 'muted'));
      }
      try {
        const res = await api(`${ADMIN_BASE}/api/onboarding/preflight`, {
          method: 'POST',
          body: JSON.stringify(body),
        });
        const r = res.report || {};
        if (box) {
          box.innerHTML = '';
          const head = el('div', `Preflight OK — ${r.domain} -> ${(r.resolved_ips || []).join(', ')}`, 'badge badge-ok');
          const detail = el('div', `SSH: ${r.connected_user} • ${r.arch} • RAM ${r.ram_mib || 0} MiB • Disk Free ${r.disk_avail_mib || 0} MiB • ${r.os_distro || 'Linux'} • Caddy ${r.caddy_installed ? 'Installed' : 'Will Install'}`, 'mono');
          box.append(head, detail);
          (r.warnings || []).forEach((w) => {
            box.appendChild(el('div', 'Warning: ' + w, 'badge badge-warn'));
          });
        }
        showToast('Preflight check passed cleanly!');
      } catch (err) {
        if (box) {
          box.innerHTML = '';
          box.appendChild(el('div', 'Preflight Blocked: ' + err.message, 'err-msg'));
        }
        showToast(`Preflight: ${err.message}`);
      }
    });

    $('obStartBtn')?.addEventListener('click', async () => {
      const mode = getSelectedObMode();
      const chats = Array.from(document.querySelectorAll('.ob-chat-cb:checked')).map((c) => c.value);
      const body = {
        mode,
        raw_tokens: ($('obRawTokens')?.value || '').trim(),
        target_chat_ids: chats,
        skip_promo: !!$('obSkipPromo')?.checked,
        pin_to_new_node: !!$('obPinToNewNode')?.checked,
        notes: ($('obNotes')?.value || '').trim(),
      };
      if (mode === 'bots_and_vps') {
        const auth = readOnboardingSSHAuthPayload();
        body.node_url = ($('obNodeUrl')?.value || '').trim();
        body.role = $('obRole')?.value || 'hybrid';
        body.ssh_host = ($('obSshHost')?.value || '').trim();
        body.ssh_port = parseInt($('obSshPort')?.value || '22', 10) || 22;
        body.ssh_user = ($('obSshUser')?.value || '').trim() || 'ubuntu';
        body.ssh_password = auth.ssh_password;
        body.ssh_private_key = auth.ssh_private_key;
      }
      try {
        showToast('Launching onboarding pipeline...');
        const res = await api(`${ADMIN_BASE}/api/onboarding/start`, {
          method: 'POST',
          body: JSON.stringify(body),
        });
        if ($('obRawTokens')) $('obRawTokens').value = '';
        clearOnboardingSSHCredentials();
        updateObTokenCounter();
        if (res.job) {
          renderLiveOnboardingJob(res.job);
          pollJobUntilDone(res.job.job_id);
        }
      } catch (err) {
        showToast(`Onboarding error: ${err.message}`);
      }
    });

    $('obRetryTlsBtn')?.addEventListener('click', async () => {
      if (!activeObJobId) return;
      try {
        showToast('Verifying public HTTPS /healthz...');
        const res = await api(`${ADMIN_BASE}/api/onboarding/jobs/${encodeURIComponent(activeObJobId)}/retry`, {
          method: 'POST',
          body: JSON.stringify({ action: 'retry_tls' }),
        });
        if (res.job) renderLiveOnboardingJob(res.job);
        loadVpsFleet();
        loadOverview();
        loadOnboardingJobs();
        showToast('Public HTTPS verified & node activated live!');
      } catch (err) {
        showToast(`Retry TLS: ${err.message}`);
      }
    });

    $('obRetryPromoBtn')?.addEventListener('click', async () => {
      if (!activeObJobId) return;
      const chats = Array.from(document.querySelectorAll('.ob-chat-cb:checked')).map((c) => c.value);
      try {
        showToast('Retrying Telegram admin promotion...');
        const res = await api(`${ADMIN_BASE}/api/onboarding/jobs/${encodeURIComponent(activeObJobId)}/retry`, {
          method: 'POST',
          body: JSON.stringify({ action: 'retry_promote', target_chat_ids: chats }),
        });
        if (res.job) renderLiveOnboardingJob(res.job);
        loadOverview();
        loadPromoterStatus();
        showToast('Telegram promotion check complete');
      } catch (err) {
        showToast(`Retry promo: ${err.message}`);
      }
    });

    $('retryPendingPromoGlobalBtn')?.addEventListener('click', async () => {
      const chats = Array.from(document.querySelectorAll('.ob-chat-cb:checked')).map((c) => c.value);
      try {
        showToast('Promoting pending bots across selected chats...');
        const res = await api(`${ADMIN_BASE}/api/onboarding/retry-promote`, {
          method: 'POST',
          body: JSON.stringify({ target_chat_ids: chats }),
        });
        const p = res.promotion || {};
        showToast(`Promoted ${(p.promoted_bot_ids || []).length}, Pending ${(p.pending_promo_bot_ids || []).length}`);
        loadPromoterStatus();
        loadOverview();
      } catch (err) {
        showToast(`Retry promo: ${err.message}`);
      }
    });

    $('refreshJobsBtn')?.addEventListener('click', () => loadOnboardingJobs());

    // Catalog & App Users
    $('refreshSourcesBtn')?.addEventListener('click', () => loadCatalogSources());
    $('addSourceBtn')?.addEventListener('click', async () => {
      const ch = ($('newSourceChannel')?.value || '').trim();
      if (!ch) {
        showToast('Enter a channel ID or @username first');
        return;
      }
      try {
        showToast('Resolving channel & starting scan...');
        await api(`${ADMIN_BASE}/api/catalog/sources`, {
          method: 'POST',
          body: JSON.stringify({ channel: ch }),
        });
        if ($('newSourceChannel')) $('newSourceChannel').value = '';
        showToast('Archive channel added & scan started!');
        loadCatalogSources();
      } catch (err) {
        showToast(`Catalog source: ${err.message}`);
      }
    });

    $('toggleTmdbBtn')?.addEventListener('click', () => {
      const inp = $('sTmdbKey');
      if (!inp) return;
      const show = inp.type === 'password';
      inp.type = show ? 'text' : 'password';
      $('toggleTmdbBtn').textContent = show ? 'Hide' : 'Show';
    });

    const saveCatalogPatch = async () => {
      const patch = {
        tmdb_api_key: ($('sTmdbKey')?.value || '').trim(),
        app_access_key: ($('sAppAccessKey')?.value || '').trim(),
        duplicate_edition_policy: $('sDupPolicy')?.value || 'keep_best',
        enable_app_signup: !!$('sAppSignup')?.checked,
        auto_delete_duplicates: !!$('sAutoDeleteDups')?.checked,
      };
      await api(`${ADMIN_BASE}/api/settings`, { method: 'PUT', body: JSON.stringify(patch) });
    };

    $('saveCatalogPrefsBtn')?.addEventListener('click', async () => {
      try {
        await saveCatalogPatch();
        showToast('Catalog & viewer settings saved!');
        loadCatalogSources();
      } catch (err) {
        showToast(err.message);
      }
    });

    $('syncCatalogBtn')?.addEventListener('click', async () => {
      try {
        await saveCatalogPatch();
        showToast('Re-syncing catalog history & triggering TMDB enrichment...');
        const res = await api(`${ADMIN_BASE}/api/catalog/sync?full=1`, { method: 'POST' });
        const sum = res.summary || {};
        showToast(`Catalog sync complete (indexed: ${sum.indexed || 0}, total: ${sum.total_catalog || 0})`);
        loadCatalogSources();
      } catch (err) {
        showToast(`Catalog sync: ${err.message}`);
      }
    });

    $('refreshAppUsersBtn')?.addEventListener('click', () => loadAppUsers());

    const saveLiveTvPatch = async () => {
      const patch = {
        enable_live_tv: !!$('sLiveTvEnabled')?.checked,
        iptv_source_mode: $('sLiveSourceMode')?.value || 'iptv_org',
        iptv_custom_m3u_url: ($('sLiveCustomM3U')?.value || '').trim(),
        iptv_epg_url: ($('sLiveEPGURL')?.value || '').trim(),
        iptv_sync_interval_hours: parseInt($('sLiveSyncHours')?.value || '12', 10) || 12,
        iptv_include_unlisted: !!$('sLiveIncludeUnlisted')?.checked,
      };
      await api(`${ADMIN_BASE}/api/settings`, { method: 'PUT', body: JSON.stringify(patch) });
    };

    $('saveLiveTvBtn')?.addEventListener('click', async () => {
      try {
        await saveLiveTvPatch();
        showToast('Live TV preferences saved!');
        loadLiveTvStatus();
      } catch (err) {
        showToast(err.message);
      }
    });

    $('syncLiveTvBtn')?.addEventListener('click', async () => {
      try {
        await saveLiveTvPatch();
        await api(`${ADMIN_BASE}/api/live/sync`, { method: 'POST' });
        showToast('Started Live TV sync from iptv-org / playlist...');
        loadLiveTvStatus();
      } catch (err) {
        showToast(`Live TV sync: ${err.message}`);
      }
    });

    // Android Releases
    $('saveReleaseMetaBtn')?.addEventListener('click', async () => {
      try {
        const res = await api(`${ADMIN_BASE}/api/settings`, {
          method: 'PUT',
          body: JSON.stringify({
            app_version: ($('sAppVersion')?.value || '').trim(),
            app_apk_msg_id: parseInt($('sAppApkMsgId')?.value || '0', 10) || 0,
            app_apk_url: ($('sAppApkUrl')?.value || '').trim(),
            app_release_notes: ($('sAppReleaseNotes')?.value || '').trim(),
          }),
        });
        const rt = res.runtime || {};
        updateReleaseUI({
          version: rt.app_version || '',
          msg_id: rt.app_apk_msg_id || 0,
          url: rt.app_apk_url || '',
          file_name: rt.app_apk_file_name || '',
          size: rt.app_apk_size || 0,
          sha256: rt.app_apk_sha256 || '',
          release_notes: rt.app_release_notes || '',
        });
        showToast('Release metadata saved!');
      } catch (err) {
        showToast(err.message);
      }
    });

    $('uploadApkBtn')?.addEventListener('click', async () => {
      const inp = $('sAppApkFile');
      if (!inp || !inp.files || !inp.files.length) {
        showToast('Choose an .apk file first');
        return;
      }
      const fd = new FormData();
      fd.append('version', ($('sAppVersion')?.value || '').trim());
      fd.append('release_notes', ($('sAppReleaseNotes')?.value || '').trim());
      if ($('sAppNotifyUsers')?.checked) {
        fd.append('notify_users', 'true');
      }
      fd.append('apk', inp.files[0]);
      try {
        showToast('Uploading APK to server & Telegram...');
        const res = await api(`${ADMIN_BASE}/api/app-release`, { method: 'POST', body: fd });
        inp.value = '';
        if (res.release) updateReleaseUI(res.release);
        showToast(`APK published (v${res.release?.version || 'latest'})!`);
      } catch (err) {
        showToast(`APK upload: ${err.message}`);
      }
    });

    // Windows Desktop Releases
    $('saveDesktopMetaBtn')?.addEventListener('click', async () => {
      try {
        const res = await api(`${ADMIN_BASE}/api/settings`, {
          method: 'PUT',
          body: JSON.stringify({
            desktop_version: ($('sDesktopVersion')?.value || '').trim(),
            desktop_msg_id: parseInt($('sDesktopMsgId')?.value || '0', 10) || 0,
            desktop_url: ($('sDesktopUrl')?.value || '').trim(),
            desktop_release_notes: ($('sDesktopReleaseNotes')?.value || '').trim(),
          }),
        });
        const rt = res.runtime || {};
        updateDesktopReleaseUI({
          version: rt.desktop_version || '',
          msg_id: rt.desktop_msg_id || 0,
          url: rt.desktop_url || '',
          file_name: rt.desktop_file_name || '',
          size: rt.desktop_size || 0,
          sha256: rt.desktop_sha256 || '',
          release_notes: rt.desktop_release_notes || '',
        });
        showToast('Desktop release metadata saved!');
      } catch (err) {
        showToast(err.message);
      }
    });

    $('uploadDesktopBtn')?.addEventListener('click', async () => {
      const inp = $('sDesktopSetupFile');
      if (!inp || !inp.files || !inp.files.length) {
        showToast('Choose an .exe installer first');
        return;
      }
      const fd = new FormData();
      fd.append('version', ($('sDesktopVersion')?.value || '').trim());
      fd.append('release_notes', ($('sDesktopReleaseNotes')?.value || '').trim());
      fd.append('setup', inp.files[0]);
      try {
        showToast('Uploading Windows installer to server & Telegram...');
        const res = await api(`${ADMIN_BASE}/api/desktop-release`, { method: 'POST', body: fd });
        inp.value = '';
        if (res.release) updateDesktopReleaseUI(res.release);
        showToast(`Desktop setup published (v${res.release?.version || 'latest'})!`);
      } catch (err) {
        showToast(`Desktop upload: ${err.message}`);
      }
    });

    // Files & Logs
    $('fileSearchInput')?.addEventListener('input', () => renderFilesList());
    $('refreshFilesBtn')?.addEventListener('click', () => loadFiles());

    $('logSearchInput')?.addEventListener('input', () => loadLogs(true));
    $('logLevelFilter')?.addEventListener('change', () => loadLogs(true));
    $('refreshLogsBtn')?.addEventListener('click', () => loadLogs(true));
    $('pauseLogsBtn')?.addEventListener('click', () => {
      logsPaused = !logsPaused;
      if ($('pauseLogsBtn')) $('pauseLogsBtn').textContent = logsPaused ? 'Resume Tail' : 'Pause Tail';
      showToast(logsPaused ? 'Log tail paused' : 'Log tail resumed');
      if (!logsPaused) loadLogs(true);
    });

    // Settings Sub-Tabs, Form & .env Modal
    $('settingsSubNav')?.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-st]');
      if (!btn) return;
      const key = btn.dataset.st;
      $('settingsSubNav').querySelectorAll('.pill-btn').forEach((p) => p.classList.toggle('active', p === btn));
      document.querySelectorAll('.settings-panel[data-st-panel]').forEach((pan) => {
        pan.classList.toggle('hidden', pan.dataset.stPanel !== key);
      });
    });

    $('settingsForm')?.addEventListener('input', () => {
      settingsDirty = true;
      $('stickySaveBar')?.classList.remove('hidden');
    });
    $('settingsForm')?.addEventListener('change', () => {
      settingsDirty = true;
      $('stickySaveBar')?.classList.remove('hidden');
    });
    $('settingsForm')?.addEventListener('submit', (e) => {
      e.preventDefault();
      saveSettings();
    });
    $('stickySaveBtn')?.addEventListener('click', () => saveSettings());
    $('discardSettingsBtn')?.addEventListener('click', () => {
      if (settingsSnapshot) populateSettingsUI({ runtime: settingsSnapshot });
      else loadSettings();
      showToast('Reverted unsaved settings edits');
    });

    $('resetEnvBtn')?.addEventListener('click', async () => {
      if (!window.confirm('Reset runtime overrides back to startup env defaults?')) return;
      try {
        const res = await api(`${ADMIN_BASE}/api/settings/reset`, { method: 'POST' });
        if (res.env_export && $('envExportText')) $('envExportText').value = res.env_export;
        showToast('Reset to startup env defaults');
        loadSettings();
        loadOverview();
      } catch (err) {
        showToast(err.message);
      }
    });

    $('exportEnvBtn')?.addEventListener('click', async () => {
      await loadSettings();
      $('envModal')?.classList.remove('hidden');
    });
    $('closeModalBtn')?.addEventListener('click', () => $('envModal')?.classList.add('hidden'));
    $('envModal')?.addEventListener('click', (e) => {
      if (e.target === $('envModal')) $('envModal').classList.add('hidden');
    });
    $('copyEnvBtn')?.addEventListener('click', () => {
      navigator.clipboard.writeText($('envExportText')?.value || '').then(() => showToast('.env block copied'));
    });
  }

  // ── Control Plane v4 Enhancements (100% XSS-safe DOM + SVG builders) ──
  function cpPctCol(p) { return p >= 85 ? 'var(--err)' : p >= 65 ? 'var(--warn)' : 'var(--ok)'; }
  function cpFmtMem(mb) { return mb >= 1024 ? `${(mb / 1024).toFixed(1)}G` : `${Math.round(mb || 0)}M`; }
  function cpClassCol(c) { return c === 'app' ? 'var(--primary)' : c === 'watch' ? 'var(--ok)' : c === 'download' ? 'var(--sky)' : 'var(--violet)'; }
  function cpClassBadge(c) {
    if (c === 'app') return ['App Stream', 'badge-brand'];
    if (c === 'download') return ['Download', 'badge-info'];
    if (c === 'music') return ['Music', 'badge-violet'];
    return ['Watch', 'badge-ok'];
  }
  function cpDiskPctOf(n) {
    if (n && Number(n.disk_used_pct) > 0) return Math.round(Number(n.disk_used_pct));
    return 0;
  }
  function cpRamPctOf(sys) {
    if (!sys || !sys.host_ram_total_mb) return 0;
    return Math.round((Number(sys.host_ram_used_mb || 0) / Number(sys.host_ram_total_mb)) * 100);
  }
  function cpSwapPctOf(sys) {
    if (!sys || !sys.swap_total_mb) return 0;
    return Math.round((Number(sys.swap_used_mb || 0) / Number(sys.swap_total_mb)) * 100);
  }
  function cpSvgEl(tag, attrs = {}, text = '') {
    const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
    Object.entries(attrs).forEach(([k, v]) => node.setAttribute(k, String(v)));
    if (text) node.textContent = text;
    return node;
  }
  function cpBuildMiniGauge(pct, label, col) {
    const wrap = el('div', null, '');
    wrap.style.cssText = 'display:flex;flex-direction:column;align-items:center;gap:4px;';
    const box = el('div', null, '');
    box.style.cssText = 'position:relative;width:54px;height:54px;';
    const r = 21, c = 2 * Math.PI * r, off = c * (1 - Math.max(0, Math.min(100, pct)) / 100);
    const svg = cpSvgEl('svg', { viewBox: '0 0 54 54', width: '54', height: '54' });
    svg.style.transform = 'rotate(-90deg)';
    svg.appendChild(cpSvgEl('circle', { cx: 27, cy: 27, r, fill: 'none', stroke: 'var(--hover)', 'stroke-width': '4' }));
    svg.appendChild(cpSvgEl('circle', { cx: 27, cy: 27, r, fill: 'none', stroke: col, 'stroke-width': '4', 'stroke-dasharray': c.toFixed(1), 'stroke-dashoffset': off.toFixed(1), 'stroke-linecap': 'round' }));
    const num = el('div', `${Math.round(pct)}%`, 'mono');
    num.style.cssText = 'position:absolute;inset:0;display:flex;align-items:center;justify-content:center;font-size:11px;font-weight:600;';
    box.append(svg, num);
    const lbl = el('div', label, 'muted');
    lbl.style.fontSize = '10.5px';
    wrap.append(box, lbl);
    return wrap;
  }

  function renderControlPlaneEnhancements(d) {
    const lu = d.live_users || { total_users: 0, streaming_app: 0, streaming_watch: 0, downloading: 0, music: 0, total_threads: 0, sessions: [] };
    cpLastLiveUsers = lu;
    const stats = d.stats || {};
    const liveBps = Number(d.live_bps || 0);
    const mibs = (liveBps / 1048576).toFixed(2);
    const mbit = ((liveBps * 8) / 1000000).toFixed(1);

    if ($('kpiUsers')) $('kpiUsers').textContent = String(lu.total_users || 0);
    if ($('kpiUsersSub')) $('kpiUsersSub').textContent = `${lu.total_threads || stats.active_streams || 0} threads`;
    if ($('kpiStreaming')) $('kpiStreaming').textContent = String((lu.streaming_app || 0) + (lu.streaming_watch || 0));
    if ($('kpiStreamingSub')) $('kpiStreamingSub').textContent = `${lu.streaming_app || 0} app · ${lu.streaming_watch || 0} watch`;
    if ($('kpiDownloading')) $('kpiDownloading').textContent = String(lu.downloading || 0);
    if ($('kpiDownloadingSub')) $('kpiDownloadingSub').textContent = `${stats.active_downloads || 0} threads`;
    if ($('kpiMusic')) $('kpiMusic').textContent = String(lu.music || 0);
    const partyRooms = Number(d.party_active_rooms || 0);
    if ($('kpiParty')) $('kpiParty').textContent = String(partyRooms);
    if ($('kpiPartySub')) $('kpiPartySub').textContent = partyRooms === 1 ? 'room live' : 'rooms live';
    if ($('kpiBw')) $('kpiBw').textContent = mibs;
    if ($('kpiBwMbps')) $('kpiBwMbps').textContent = `MiB/s · ${mbit} Mbps`;

    // Alerts badge
    const alerts = Array.isArray(d.alerts) ? d.alerts : [];
    const ab = $('alertCountBadge');
    if (ab) {
      ab.textContent = String(alerts.length);
      ab.style.color = alerts.some((a) => a.sev === 'err') ? 'var(--err)' : (alerts.length ? 'var(--warn)' : 'var(--muted)');
    }

    // Role & SMTP pill
    if ($('hdrRoleBadge')) $('hdrRoleBadge').textContent = isWorkerMode() ? 'NODE' : 'CLUSTER';
    const smtp = d.smtp || {};
    if ($('ovSmtpDot')) $('ovSmtpDot').style.background = smtp.enabled ? 'var(--ok)' : 'var(--warn)';
    if ($('ovSmtpPill')) $('ovSmtpPill').textContent = smtp.enabled ? `SMTP ON (${smtp.preset || 'smtp'})` : 'Setup Mail';

    // Hardware summary
    const sys = d.sys || {};
    const disk = d.disk || {};
    const remotes = d.remote_workers || [];
    const onlineRem = remotes.filter((n) => n.healthy).length;
    if ($('ovHealthBadge')) {
      $('ovHealthBadge').textContent = isWorkerMode() ? (d.ready ? 'Healthy' : 'Starting') : `${onlineRem + (d.ready ? 1 : 0)}/${remotes.length + 1} OK`;
      $('ovHealthBadge').className = 'badge mono ' + (alerts.some((a) => a.sev === 'err') ? 'badge-warn' : 'badge-ok');
    }
    if ($('ovCpuVal')) $('ovCpuVal').textContent = sys.cpu_cores ? `${Math.round(sys.cpu_pct || 0)}% (${sys.cpu_cores}c)` : '-';
    if ($('ovRamVal')) $('ovRamVal').textContent = sys.host_ram_total_mb ? `${cpRamPctOf(sys)}%` : `${(d.runtime && d.runtime.rss_mb) || 0}M`;
    if ($('ovDiskVal')) $('ovDiskVal').textContent = disk.ok ? `${Math.round(disk.used_pct || 0)}%` : '-';

    // Audience Donut
    renderAudienceDonut(lu);
    // Cluster Topology SVG
    if (!isWorkerMode()) renderTopologySvg(d);
    // Overview Tabbed Workspace
    renderOverviewTabs(lu, remotes);
    // Worker Node Hardware Gauges
    if (isWorkerMode()) renderWorkerGauges(d);
    // Cluster Page Hardware Strip & Vitals Cards
    renderClusterVitalsSection(d);
  }

  function renderAudienceDonut(lu) {
    const box = $('audienceDonutBox');
    const leg = $('audienceLegend');
    if (!box || !leg) return;
    const app = Number(lu.streaming_app || 0);
    const watch = Number(lu.streaming_watch || 0);
    const dl = Number(lu.downloading || 0);
    const mus = Number(lu.music || 0);
    const sum = app + watch + dl + mus;
    const denom = Math.max(1, sum);
    const r = 41, c = 2 * Math.PI * r;
    const svg = cpSvgEl('svg', { viewBox: '0 0 104 104', width: '108', height: '108' });
    svg.style.transform = 'rotate(-90deg)';
    svg.appendChild(cpSvgEl('circle', { cx: 52, cy: 52, r, fill: 'none', stroke: 'var(--hover)', 'stroke-width': '7.5' }));
    let off = 0;
    [[app, 'var(--primary)'], [watch, 'var(--ok)'], [dl, 'var(--sky)'], [mus, 'var(--violet)']].forEach(([v, col]) => {
      if (v <= 0) return;
      const len = (v / denom) * c;
      svg.appendChild(cpSvgEl('circle', {
        cx: 52, cy: 52, r, fill: 'none', stroke: col, 'stroke-width': '7.5',
        'stroke-dasharray': `${Math.max(1, len - 2).toFixed(1)} ${c.toFixed(1)}`,
        'stroke-dashoffset': (-off).toFixed(1), 'stroke-linecap': 'round',
      }));
      off += len;
    });
    box.innerHTML = '';
    box.style.position = 'relative';
    const center = el('div', null, '');
    center.style.cssText = 'position:absolute;inset:0;display:flex;flex-direction:column;align-items:center;justify-content:center;';
    const num = el('span', String(lu.total_users || 0), 'num');
    num.style.cssText = 'font-size:20px;font-weight:600;line-height:1;';
    const sub = el('span', 'users', 'muted');
    sub.style.cssText = 'font-size:10px;margin-top:2px;';
    center.append(num, sub);
    box.append(svg, center);

    leg.innerHTML = '';
    [['App Streams', app, 'var(--primary)'], ['Watch Party', watch, 'var(--ok)'], ['Downloads', dl, 'var(--sky)'], ['Music', mus, 'var(--violet)']].forEach(([k, v, col]) => {
      const row = el('div', null, '');
      row.style.cssText = 'display:flex;align-items:center;justify-content:space-between;';
      const left = el('span', null, '');
      left.style.cssText = 'display:flex;align-items:center;gap:7px;color:var(--text-2);';
      const dot = el('span', null, 'dot');
      dot.style.background = col;
      left.append(dot, document.createTextNode(k));
      row.append(left, el('span', String(v), 'mono'));
      leg.appendChild(row);
    });
  }

  function renderTopologySvg(d) {
    const svg = $('topologySvg');
    if (!svg) return;
    svg.innerHTML = '';
    const remotes = (d.remote_workers || []).slice(0, 6);
    const hub = { x: 118, y: 121 };
    const positions = [
      { x: 356, y: 46 }, { x: 580, y: 88 }, { x: 356, y: 196 }, { x: 580, y: 196 },
      { x: 356, y: 121 }, { x: 580, y: 34 },
    ];
    // Edges first
    remotes.forEach((rn, idx) => {
      const p = positions[idx % positions.length];
      const active = rn.healthy && (Number(rn.active_streams || 0) > 0 || Number(rn.ewma_chunk_bps || 0) > 0);
      const col = rn.healthy ? 'var(--ok)' : (rn.standby ? 'var(--warn)' : 'var(--err)');
      const edge = cpSvgEl('path', {
        d: `M${hub.x + 92},${hub.y} C${(hub.x + p.x) / 2},${hub.y} ${(hub.x + p.x) / 2},${p.y} ${p.x - 90},${p.y}`,
        fill: 'none', stroke: col, 'stroke-opacity': active ? '0.55' : '0.24',
        'stroke-width': active ? '1.6' : '1.1', 'stroke-dasharray': '4 4',
      });
      if (active) edge.classList.add('flow-edge');
      svg.appendChild(edge);
    });

    // Main Hub node
    const sys = d.sys || {};
    const disk = d.disk || {};
    const mg = cpSvgEl('g', { class: 'node-hit' });
    mg.appendChild(cpSvgEl('rect', { class: 'node-box', x: hub.x - 96, y: hub.y - 36, width: 192, height: 72, rx: 12, fill: 'var(--surface-2)', stroke: 'var(--primary)', 'stroke-opacity': '0.7', 'stroke-width': '1.2' }));
    mg.appendChild(cpSvgEl('circle', { cx: hub.x - 78, cy: hub.y - 16, r: 3.5, fill: d.ready ? 'var(--ok)' : 'var(--warn)' }));
    const mName = cpSvgEl('text', { x: hub.x - 66, y: hub.y - 12, 'font-size': '11.5', 'font-weight': '600', fill: 'var(--text)' }, hostFromNodeUrl(window.location.origin) || 'Coordinator');
    const mLine1 = cpSvgEl('text', { x: hub.x - 78, y: hub.y + 5, 'font-size': '9.5', fill: 'var(--muted)', 'font-family': 'ui-monospace,monospace' }, `${(d.live_users && d.live_users.total_users) || 0}u · CPU ${Math.round(sys.cpu_pct || 0)}% · RAM ${cpRamPctOf(sys)}%`);
    const mLine2 = cpSvgEl('text', { x: hub.x - 78, y: hub.y + 21, 'font-size': '9.5', fill: 'var(--primary)', 'font-family': 'ui-monospace,monospace' }, `${((Number(d.live_bps || 0)) / 1048576).toFixed(1)} MiB/s · Disk ${disk.ok ? Math.round(disk.used_pct || 0) + '%' : '-'}`);
    mg.append(mName, mLine1, mLine2);
    mg.addEventListener('click', () => openNodeInspector(null));
    svg.appendChild(mg);

    // Worker nodes
    remotes.forEach((rn, idx) => {
      const p = positions[idx % positions.length];
      const col = rn.healthy ? 'var(--ok)' : (rn.standby ? 'var(--warn)' : 'var(--err)');
      const wSys = rn.sys || {};
      const dPct = cpDiskPctOf(rn);
      const usersCnt = (rn.live_users && rn.live_users.total_users) || Number(rn.active_streams || 0);
      const g = cpSvgEl('g', { class: 'node-hit' });
      g.appendChild(cpSvgEl('rect', { class: 'node-box', x: p.x - 90, y: p.y - 32, width: 180, height: 64, rx: 11, fill: 'var(--surface-2)', stroke: 'var(--border)', 'stroke-width': '1' }));
      g.appendChild(cpSvgEl('circle', { cx: p.x - 74, cy: p.y - 14, r: 3.3, fill: col }));
      g.appendChild(cpSvgEl('text', { x: p.x - 64, y: p.y - 10, 'font-size': '11', 'font-weight': '600', fill: 'var(--text)' }, (rn.node_id || hostFromNodeUrl(rn.url)).slice(0, 20)));
      g.appendChild(cpSvgEl('text', { x: p.x - 74, y: p.y + 6, 'font-size': '9.2', fill: 'var(--muted)', 'font-family': 'ui-monospace,monospace' }, `${usersCnt}u · CPU ${Math.round(wSys.cpu_pct || 0)}% · RAM ${cpRamPctOf(wSys)}%`));
      g.appendChild(cpSvgEl('rect', { x: p.x - 74, y: p.y + 17, width: 148, height: 3.5, rx: 2, fill: 'var(--hover)' }));
      g.appendChild(cpSvgEl('rect', { x: p.x - 74, y: p.y + 17, width: Math.max(4, Math.min(148, dPct * 1.48)).toFixed(1), height: 3.5, rx: 2, fill: dPct > 0 ? cpPctCol(dPct) : 'var(--border)' }));
      g.addEventListener('click', () => openNodeInspector(rn));
      svg.appendChild(g);
    });
  }

  function renderOverviewTabs(lu, remotes) {
    const ub = $('ovLiveUsersBody');
    if (ub) {
      ub.innerHTML = '';
      const rows = (lu.sessions || []).slice(0, 8);
      if (!rows.length) {
        const tr = document.createElement('tr');
        const td = el('td', 'No active viewers streaming or downloading right now.', 'muted');
        td.colSpan = 6;
        tr.appendChild(td);
        ub.appendChild(tr);
      } else {
        rows.forEach((s) => {
          const tr = document.createElement('tr');
          const [bTxt, bCls] = cpClassBadge(s.class);
          tr.appendChild(el('td', s.is_guest && cpLuMaskIP ? `guest·${s.masked_ip || '-'}` : s.user));
          const actTd = document.createElement('td');
          actTd.appendChild(el('span', bTxt, `badge ${bCls}`));
          tr.appendChild(actTd);
          tr.appendChild(el('td', (s.media_label || '-').slice(0, 34), 'muted'));
          tr.appendChild(el('td', s.node_id || '-', 'mono muted'));
          tr.appendChild(el('td', String(s.threads || 1), 'mono'));
          tr.appendChild(el('td', fmtDuration(s.duration_sec || 0), 'mono muted'));
          ub.appendChild(tr);
        });
      }
    }
    const nb = $('ovNodesBody');
    if (nb) {
      nb.innerHTML = '';
      if (!remotes.length) {
        const tr = document.createElement('tr');
        const td = el('td', 'No remote worker nodes configured.', 'muted');
        td.colSpan = 7;
        tr.appendChild(td);
        nb.appendChild(tr);
      } else {
        remotes.forEach((rn) => {
          const tr = document.createElement('tr');
          tr.className = 'clickable';
          const sys = rn.sys || {};
          tr.appendChild(el('td', rn.node_id || hostFromNodeUrl(rn.url)));
          tr.appendChild(el('td', sys.cpu_cores ? `${Math.round(sys.cpu_pct || 0)}%` : '-', 'mono'));
          tr.appendChild(el('td', sys.host_ram_total_mb ? `${cpRamPctOf(sys)}%` : `${rn.rss_mb || 0}M`, 'mono'));
          tr.appendChild(el('td', rn.disk_used_pct ? `${Math.round(rn.disk_used_pct)}%` : '-', 'mono'));
          tr.appendChild(el('td', `${((rn.ewma_chunk_bps || 0) / 1048576).toFixed(1)} M/s`, 'mono'));
          tr.appendChild(el('td', `${rn.bot_ready || rn.bot_workers || 0}/${rn.bot_total || rn.bot_workers || 0}`, 'mono'));
          tr.appendChild(el('td', rn.clock_skew_ms ? `${rn.clock_skew_ms}ms` : '0ms', 'mono muted'));
          tr.addEventListener('click', () => openNodeInspector(rn));
          nb.appendChild(tr);
        });
      }
    }
  }

  function renderWorkerGauges(d) {
    const row = $('workerGaugesRow');
    if (!row) return;
    row.innerHTML = '';
    const sys = d.sys || {};
    const disk = d.disk || {};
    const stats = d.stats || {};
    const loadPct = Math.round(((stats.active_streams || 0) / Math.max(1, d.max_concurrent_streams || 1)) * 100);
    if ($('workerOsMeta')) $('workerOsMeta').textContent = `${sys.os_pretty || 'Linux'} · ${sys.arch || '-'} · ${sys.cpu_cores || 0} vCPU`;
    row.append(
      cpBuildMiniGauge(sys.cpu_pct || 0, 'CPU', cpPctCol(sys.cpu_pct || 0)),
      cpBuildMiniGauge(cpRamPctOf(sys), 'RAM', cpPctCol(cpRamPctOf(sys))),
      cpBuildMiniGauge(disk.ok ? disk.used_pct : 0, 'Disk', cpPctCol(disk.ok ? disk.used_pct : 0)),
      cpBuildMiniGauge(loadPct, 'Streams', 'var(--primary)'),
    );
  }

  function renderClusterVitalsSection(d) {
    const remotes = d.remote_workers || [];
    const sysMain = d.sys || {};
    const allSys = [sysMain, ...remotes.map((r) => r.sys || {})];
    const totalCores = allSys.reduce((s, x) => s + Number(x.cpu_cores || 0), 0);
    const cpuList = allSys.filter((x) => x.cpu_cores > 0);
    const avgCpu = cpuList.length ? Math.round(cpuList.reduce((s, x) => s + Number(x.cpu_pct || 0), 0) / cpuList.length) : 0;
    const ramUsed = allSys.reduce((s, x) => s + Number(x.host_ram_used_mb || 0), 0);
    const ramTot = allSys.reduce((s, x) => s + Number(x.host_ram_total_mb || 0), 0);
    const swapUsed = allSys.reduce((s, x) => s + Number(x.swap_used_mb || 0), 0);
    const dMain = d.disk || {};
    const diskTot = Number(dMain.total_bytes || 0) + remotes.reduce((s, r) => s + Number(r.disk_total_bytes || 0), 0);
    const diskFree = Number(dMain.free_bytes || 0) + remotes.reduce((s, r) => s + Number(r.disk_free_bytes || 0), 0);
    const onlineCnt = (d.ready ? 1 : 0) + remotes.filter((r) => r.healthy).length;
    const tlsVals = [Number(d.tls_days_left || 0), ...remotes.map((r) => Number(r.tls_days_left || 0))].filter((v) => v > 0);

    if ($('clKpiOnline')) $('clKpiOnline').textContent = `${onlineCnt}/${remotes.length + 1}`;
    if ($('clKpiCores')) $('clKpiCores').textContent = `${totalCores || '-'} vCPU`;
    if ($('clKpiCpu')) $('clKpiCpu').textContent = `${avgCpu}%`;
    if ($('clKpiLoad')) $('clKpiLoad').textContent = sysMain.load_1m ? `load ${sysMain.load_1m.toFixed(2)}` : 'load -';
    if ($('clKpiRam')) $('clKpiRam').textContent = ramTot ? `${Math.round((ramUsed / ramTot) * 100)}%` : '-';
    if ($('clKpiRamSub')) $('clKpiRamSub').textContent = ramTot ? `${cpFmtMem(ramUsed)} / ${cpFmtMem(ramTot)}` : '-';
    if ($('clKpiSwap')) $('clKpiSwap').textContent = cpFmtMem(swapUsed);
    if ($('clKpiDisk')) $('clKpiDisk').textContent = diskTot ? `${Math.round(((diskTot - diskFree) / diskTot) * 100)}%` : '-';
    if ($('clKpiDiskSub')) $('clKpiDiskSub').textContent = diskTot ? `${((diskTot - diskFree) / 1073741824).toFixed(0)} / ${(diskTot / 1073741824).toFixed(0)}G` : '-';
    if ($('clKpiTls')) $('clKpiTls').textContent = tlsVals.length ? `${Math.min(...tlsVals)}d` : '-';
    if ($('clKpiTlsSub')) $('clKpiTlsSub').textContent = tlsVals.length ? 'days left' : 'no HTTPS check';

    const grid = $('nodeVitalsCardsGrid');
    if (!grid) return;
    grid.innerHTML = '';
    const cards = [{ isMain: true, name: 'Coordinator (Main)', tier: 'full', healthy: d.ready, sys: sysMain, disk_used_pct: dMain.used_pct || 0, ewma_chunk_bps: d.live_bps || 0, rss_mb: (d.runtime && d.runtime.rss_mb) || 0, tls_days_left: d.tls_days_left || 0, clock_skew_ms: 0 }, ...remotes];
    cards.forEach((n) => {
      const card = el('div', null, 'cp-inset');
      card.style.cssText = 'display:flex;flex-direction:column;gap:12px;cursor:pointer;';
      const head = el('div', null, '');
      head.style.cssText = 'display:flex;justify-content:space-between;align-items:center;gap:8px;';
      const left = el('div', null, '');
      const title = el('div', n.isMain ? n.name : (n.node_id || hostFromNodeUrl(n.url)), '');
      title.style.fontWeight = '600';
      const sys = n.sys || {};
      left.append(title, el('div', `${sys.os_pretty || n.mode || '-'} · ${sys.cpu_cores || '-'}c`, 'mono muted'));
      left.lastChild.style.fontSize = '10.5px';
      head.append(left, el('span', n.healthy ? 'Healthy' : (n.standby ? 'Standby' : 'Check'), 'badge ' + (n.healthy ? 'badge-ok' : 'badge-warn')));

      const gauges = el('div', null, '');
      gauges.style.cssText = 'display:grid;grid-template-columns:repeat(4,1fr);gap:6px;padding:8px 0;border-top:1px solid var(--border-soft);border-bottom:1px solid var(--border-soft);';
      gauges.append(
        cpBuildMiniGauge(sys.cpu_pct || 0, 'CPU', cpPctCol(sys.cpu_pct || 0)),
        cpBuildMiniGauge(cpRamPctOf(sys), 'RAM', cpPctCol(cpRamPctOf(sys))),
        cpBuildMiniGauge(cpDiskPctOf(n), 'Disk', cpPctCol(cpDiskPctOf(n))),
        cpBuildMiniGauge(cpSwapPctOf(sys), 'Swap', sys.swap_total_mb ? cpPctCol(cpSwapPctOf(sys)) : 'var(--muted)'),
      );
      const foot = el('div', null, 'mono muted');
      foot.style.cssText = 'display:flex;justify-content:space-between;font-size:11px;';
      foot.append(
        el('span', `RSS ${n.rss_mb || 0}M · Skew ${n.clock_skew_ms || 0}ms`),
        el('span', n.tls_days_left ? `TLS ${n.tls_days_left}d` : 'Inspect ›'),
      );
      card.append(head, gauges, foot);
      card.addEventListener('click', () => openNodeInspector(n.isMain ? null : n));
      grid.appendChild(card);
    });
  }

  function closeDrawer() {
    $('drawerBackdrop')?.classList.add('hidden');
  }

  function openNodeInspector(rn) {
    cpInspectorNode = rn;
    const bg = $('drawerBackdrop');
    const dr = $('inspectorDrawer');
    if (!bg || !dr) return;
    bg.classList.remove('hidden');
    dr.innerHTML = '';

    const isMain = !rn;
    const name = isMain ? 'Coordinator (Main)' : (rn.node_id || hostFromNodeUrl(rn.url));
    const sys = isMain ? ((overviewSnap && overviewSnap.sys) || {}) : (rn.sys || {});
    const diskUsed = isMain ? ((overviewSnap && overviewSnap.disk && overviewSnap.disk.used_pct) || 0) : (rn.disk_used_pct || 0);
    const rss = isMain ? ((overviewSnap && overviewSnap.runtime && overviewSnap.runtime.rss_mb) || 0) : (rn.rss_mb || 0);

    const head = el('div', null, '');
    head.style.cssText = 'padding:16px;border-bottom:1px solid var(--border);display:flex;justify-content:space-between;align-items:center;';
    const titleWrap = el('div', null, '');
    titleWrap.append(el('div', name, ''), el('div', isMain ? 'full · Coordinator' : `${rn.tier || 'worker'} · ${rn.version_label || rn.version || '-'}`, 'mono muted'));
    titleWrap.firstChild.style.fontWeight = '600';
    titleWrap.lastChild.style.fontSize = '11px';
    const closeBtn = el('button', 'Close', 'btn btn-sm');
    closeBtn.addEventListener('click', closeDrawer);
    head.append(titleWrap, closeBtn);

    const tabs = el('div', null, 'cp-tabs');
    [['overview', 'Overview'], ['system', 'System Vitals'], ['service', 'Service']].forEach(([k, lbl]) => {
      const b = el('button', lbl, 'cp-tab' + (cpInspectorTab === k ? ' active' : ''));
      b.addEventListener('click', () => { cpInspectorTab = k; openNodeInspector(rn); });
      tabs.appendChild(b);
    });

    const body = el('div', null, '');
    body.style.cssText = 'padding:16px;flex:1;overflow-y:auto;display:flex;flex-direction:column;gap:10px;';
    const addKV = (k, v) => {
      const r = el('div', null, '');
      r.style.cssText = 'display:flex;justify-content:space-between;gap:8px;padding:7px 0;border-bottom:1px solid var(--border-soft);font-size:12px;';
      r.append(el('span', k, 'muted'), el('span', String(v), 'mono'));
      body.appendChild(r);
    };

    if (cpInspectorTab === 'overview') {
      addKV('Status', isMain ? 'Healthy (Coordinator)' : (rn.healthy ? 'Healthy' : (rn.standby ? 'Standby' : 'Offline')));
      addKV('Active Streams', isMain ? ((overviewSnap && overviewSnap.stats && overviewSnap.stats.active_streams) || 0) : (rn.active_streams || 0));
      addKV('Rate', isMain ? `${(((overviewSnap && overviewSnap.live_bps) || 0) / 1048576).toFixed(2)} MiB/s` : `${((rn.ewma_chunk_bps || 0) / 1048576).toFixed(2)} MiB/s`);
      addKV('EWMA TTFB', isMain ? `${((overviewSnap && overviewSnap.transfer_telemetry && overviewSnap.transfer_telemetry.ewma_ttfb_ms) || 0)} ms` : `${rn.ewma_ttfb_ms || 0} ms`);
      addKV('Bots Ready', isMain ? ((overviewSnap && overviewSnap.workers && overviewSnap.workers.filter((w) => w.healthy).length) || 0) : `${rn.bot_ready || rn.bot_workers || 0}/${rn.bot_total || rn.bot_workers || 0}`);
      addKV('Cache Hit', isMain ? `${((overviewSnap && overviewSnap.cache && overviewSnap.cache.hit_rate_pct) || 0).toFixed(1)}%` : `${(rn.cache_hit_pct || 0).toFixed(1)}%`);
    } else if (cpInspectorTab === 'system') {
      addKV('OS / Kernel', `${sys.os_pretty || '-'} (${sys.kernel || '-'})`);
      addKV('CPU / Cores', `${Math.round(sys.cpu_pct || 0)}% (${sys.cpu_cores || '-'} cores)`);
      addKV('Load 1/5/15m', sys.cpu_cores ? `${(sys.load_1m || 0).toFixed(2)} / ${(sys.load_5m || 0).toFixed(2)} / ${(sys.load_15m || 0).toFixed(2)}` : '-');
      addKV('Host RAM', sys.host_ram_total_mb ? `${cpFmtMem(sys.host_ram_used_mb)} / ${cpFmtMem(sys.host_ram_total_mb)} (${cpRamPctOf(sys)}%)` : '-');
      addKV('Swap', sys.swap_total_mb ? `${cpFmtMem(sys.swap_used_mb)} / ${cpFmtMem(sys.swap_total_mb)}` : 'Disabled');
      addKV('Disk Used', diskUsed ? `${Number(diskUsed).toFixed(1)}%` : '-');
      addKV('NIC RX / TX', `↓${((sys.net_rx_bps || 0) / 1048576).toFixed(1)} ↑${((sys.net_tx_bps || 0) / 1048576).toFixed(1)} MiB/s`);
      addKV('RSS / Heap / Goroutines', `${rss}M / ${(sys.heap_alloc_mb || 0).toFixed(1)}M / ${sys.goroutines || '-'}`);
      addKV('Open FDs', sys.fd_limit ? `${sys.fd_open || 0} / ${sys.fd_limit}` : '-');
      addKV('Clock Skew', isMain ? '0 ms' : `${rn.clock_skew_ms || 0} ms`);
    } else {
      addKV('Version / Commit', isMain ? (primaryBuild.version_label || '-') : `${rn.version || '-'} (${rn.commit || '-'})`);
      addKV('Sync Source', isMain ? 'local' : (rn.sync_source || '-'));
      addKV('Latency', isMain ? '0 ms' : `${rn.latency_ms || 0} ms`);
      addKV('TLS Expiry', (isMain ? (overviewSnap && overviewSnap.tls_days_left) : rn.tls_days_left) ? `${isMain ? overviewSnap.tls_days_left : rn.tls_days_left} days` : '-');
    }

    const foot = el('div', null, '');
    foot.style.cssText = 'padding:14px 16px;border-top:1px solid var(--border);display:flex;gap:8px;';
    if (!isMain && rn.url) {
      const ssoBtn = el('a', 'Open Worker Ops ↗', 'btn btn-primary btn-sm');
      ssoBtn.href = `${ADMIN_BASE}/api/remote-workers/sso?url=${encodeURIComponent(rn.url)}`;
      ssoBtn.target = '_blank';
      ssoBtn.rel = 'noopener';
      ssoBtn.style.flex = '1';
      foot.appendChild(ssoBtn);
    }
    const clsBtn = el('button', 'Done', 'btn btn-sm');
    clsBtn.addEventListener('click', closeDrawer);
    foot.appendChild(clsBtn);
    dr.append(head, tabs, body, foot);
  }

  function openAlertsDrawer() {
    const bg = $('drawerBackdrop');
    const dr = $('inspectorDrawer');
    if (!bg || !dr) return;
    bg.classList.remove('hidden');
    dr.innerHTML = '';
    const alerts = (overviewSnap && Array.isArray(overviewSnap.alerts)) ? overviewSnap.alerts : [];
    const head = el('div', null, '');
    head.style.cssText = 'padding:16px;border-bottom:1px solid var(--border);display:flex;justify-content:space-between;align-items:center;';
    const closeBtn = el('button', 'Close', 'btn btn-sm');
    closeBtn.addEventListener('click', closeDrawer);
    head.append(el('div', `Active Alerts (${alerts.length})`, ''), closeBtn);
    head.firstChild.style.fontWeight = '600';

    const body = el('div', null, '');
    body.style.cssText = 'padding:16px;flex:1;overflow-y:auto;display:flex;flex-direction:column;gap:10px;';
    if (!alerts.length) {
      body.appendChild(el('div', 'All cluster nodes and resources look healthy.', 'cp-inset muted'));
    } else {
      alerts.forEach((a) => {
        const box = el('div', null, 'cp-inset');
        box.style.borderLeft = `2.5px solid ${a.sev === 'err' ? 'var(--err)' : 'var(--warn)'}`;
        box.append(el('div', a.title || 'Alert', ''), el('div', a.detail || '', 'muted'));
        box.firstChild.style.fontWeight = '600';
        box.lastChild.style.cssText = 'font-size:11.5px;margin-top:3px;';
        body.appendChild(box);
      });
    }
    const foot = el('div', null, '');
    foot.style.cssText = 'padding:14px 16px;border-top:1px solid var(--border);';
    const mailBtn = el('button', 'Configure Gmail & Alert Rules →', 'btn btn-brand btn-sm');
    mailBtn.style.width = '100%';
    mailBtn.addEventListener('click', () => { closeDrawer(); navigateTo('mail'); });
    if (!isWorkerMode()) foot.appendChild(mailBtn);
    dr.append(head, body, foot);
  }

  async function loadLiveUsersPage() {
    try {
      const [luRes, usersRes, pcRes] = await Promise.all([
        api(`${ADMIN_BASE}/api/live-users`),
        isWorkerMode() ? Promise.resolve({ users: [] }) : api(`${ADMIN_BASE}/api/app-users`).catch(() => ({ users: [] })),
        isWorkerMode() ? Promise.resolve({ channels: [] }) : api(`${ADMIN_BASE}/api/personal/channels`).catch(() => ({ channels: [] })),
      ]);
      cpLastLiveUsers = luRes.live_users || cpLastLiveUsers;
      cpLastAppUsers = usersRes.users || [];
      renderPersonalChannelsTable(pcRes);
      const rooms = Number(luRes.party_active_rooms || 0);
      if ($('luPartyRoomsSub')) $('luPartyRoomsSub').textContent = `${rooms} ${rooms === 1 ? 'room' : 'rooms'} live`;
      if ($('luEgressLabel')) $('luEgressLabel').textContent = `${(Number(luRes.bandwidth_live_bps || 0) / 1048576).toFixed(2)} MiB/s total egress`;
      renderLiveUsersPage();
    } catch (_) {}
  }

  function renderLiveUsersPage() {
    const lu = cpLastLiveUsers || {};
    const appC = Number(lu.streaming_app || 0), watchC = Number(lu.streaming_watch || 0);
    const dlC = Number(lu.downloading || 0), musC = Number(lu.music || 0);
    const sum = Math.max(1, appC + watchC + dlC + musC);
    if ($('luAppCount')) $('luAppCount').textContent = String(appC);
    if ($('luWatchCount')) $('luWatchCount').textContent = String(watchC);
    if ($('luDownloadCount')) $('luDownloadCount').textContent = String(dlC);
    if ($('luMusicCount')) $('luMusicCount').textContent = String(musC);
    if ($('luThreadsSub')) $('luThreadsSub').textContent = `${lu.total_threads || 0} threads`;
    if ($('luBarApp')) $('luBarApp').style.width = `${(appC / sum) * 100}%`;
    if ($('luBarWatch')) $('luBarWatch').style.width = `${(watchC / sum) * 100}%`;
    if ($('luBarDL')) $('luBarDL').style.width = `${(dlC / sum) * 100}%`;
    if ($('luBarMusic')) $('luBarMusic').style.width = `${(musC / sum) * 100}%`;
    if ($('luTabSessCount')) $('luTabSessCount').textContent = String((lu.sessions || []).length);
    if ($('luTabSignupCount')) $('luTabSignupCount').textContent = String(cpLastAppUsers.length);

    const q = ($('luSearchInp')?.value || '').trim().toLowerCase();
    const sess = (lu.sessions || []).filter((s) =>
      (cpLuFilter === 'all' || s.class === cpLuFilter) &&
      (!q || `${s.user} ${s.media_label} ${s.node_id} ${s.client_hint}`.toLowerCase().includes(q))
    );

    const cBars = $('luClientsBars');
    if (cBars) {
      cBars.innerHTML = '';
      const map = {};
      (lu.sessions || []).forEach((s) => { const k = s.client_hint || 'Client'; map[k] = (map[k] || 0) + 1; });
      const entries = Object.entries(map).sort((a, b) => b[1] - a[1]).slice(0, 4);
      if (!entries.length) cBars.appendChild(el('div', 'No active client traffic yet.', 'muted'));
      entries.forEach(([k, v]) => {
        const pct = Math.round((v / Math.max(1, (lu.sessions || []).length)) * 100);
        const r = el('div', null, '');
        r.style.cssText = 'display:flex;align-items:center;gap:10px;';
        const trk = el('div', null, 'track'); trk.style.flex = '1';
        const f = el('div', null, 'track-fill'); f.style.cssText = `width:${pct}%;background:var(--primary);`;
        trk.appendChild(f);
        r.append(el('span', k, ''), trk, el('span', `${pct}%`, 'mono muted'));
        r.firstChild.style.width = '110px';
        cBars.appendChild(r);
      });
    }

    $('luSessionsPanel')?.classList.toggle('hidden', cpLuTab !== 'sessions');
    $('luSignupsPanel')?.classList.toggle('hidden', cpLuTab !== 'signups');
    $('luSessionControls')?.classList.toggle('hidden', cpLuTab !== 'sessions');
    $('luCardsGrid')?.classList.toggle('hidden', cpLuView !== 'cards');
    $('luTableWrap')?.classList.toggle('hidden', cpLuView !== 'table');

    const nameOf = (s) => s.is_guest ? (cpLuMaskIP ? `guest·${s.masked_ip || '-'}` : (s.client_ip || s.masked_ip || 'guest')) : s.user;
    const grid = $('luCardsGrid');
    if (grid) {
      grid.innerHTML = '';
      if (!sess.length) grid.appendChild(el('div', 'No active sessions match the filter.', 'muted'));
      sess.forEach((s) => {
        const card = el('div', null, 'cp-inset');
        card.style.cssText = 'display:flex;flex-direction:column;gap:10px;';
        const top = el('div', null, ''); top.style.cssText = 'display:flex;justify-content:space-between;align-items:center;gap:8px;';
        const [bTxt, bCls] = cpClassBadge(s.class);
        const uWrap = el('div', null, '');
        uWrap.append(el('div', nameOf(s), ''), el('div', s.client_hint || '-', 'muted'));
        uWrap.firstChild.style.fontWeight = '600';
        uWrap.lastChild.style.fontSize = '11px';
        top.append(uWrap, el('span', bTxt, `badge ${bCls}`));
        const mid = el('div', s.media_label || 'Active stream', '');
        mid.style.cssText = 'font-size:12px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;';
        const bot = el('div', null, 'mono muted');
        bot.style.cssText = 'display:flex;justify-content:space-between;font-size:11px;padding-top:8px;border-top:1px solid var(--border-soft);';
        bot.append(el('span', `${s.node_id || '-'} · ${s.threads} thr → 1u`), el('span', fmtDuration(s.duration_sec || 0)));
        card.append(top, mid, bot);
        grid.appendChild(card);
      });
    }
    const tb = $('luTableBody');
    if (tb) {
      tb.innerHTML = '';
      sess.forEach((s) => {
        const tr = document.createElement('tr');
        const [bTxt, bCls] = cpClassBadge(s.class);
        tr.appendChild(el('td', nameOf(s)));
        const actTd = document.createElement('td'); actTd.appendChild(el('span', bTxt, `badge ${bCls}`)); tr.appendChild(actTd);
        tr.appendChild(el('td', s.media_label || '-', 'muted'));
        tr.appendChild(el('td', s.node_id || '-', 'mono muted'));
        tr.appendChild(el('td', `${s.threads} → 1`, 'mono'));
        tr.appendChild(el('td', fmtDuration(s.duration_sec || 0), 'mono muted'));
        tr.appendChild(el('td', s.client_hint || '-', 'muted'));
        tb.appendChild(tr);
      });
    }
    const sb = $('luSignupsBody');
    if (sb) {
      sb.innerHTML = '';
      cpLastAppUsers.slice(0, 40).forEach((u) => {
        const tr = document.createElement('tr');
        tr.appendChild(el('td', '@' + (u.username || '-'), 'mono'));
        tr.appendChild(el('td', u.display_name || '-'));
        const stTd = document.createElement('td'); stTd.appendChild(el('span', u.disabled ? 'Disabled' : 'Active', 'badge ' + (u.disabled ? 'badge-err' : 'badge-ok'))); tr.appendChild(stTd);
        tr.appendChild(el('td', u.created_at ? new Date(u.created_at).toLocaleString() : '-', 'mono muted'));
        tr.appendChild(el('td', u.last_login_at ? new Date(u.last_login_at).toLocaleString() : '-', 'mono muted'));
        const actTd = document.createElement('td');
        const btn = el('button', u.disabled ? 'Enable' : 'Disable', 'btn btn-sm');
        btn.addEventListener('click', async () => {
          try {
            await api(`${ADMIN_BASE}/api/app-users/${encodeURIComponent(u.username)}/toggle`, { method: 'POST', body: JSON.stringify({ disabled: !u.disabled }) });
            showToast(`${u.username} updated`);
            loadLiveUsersPage();
          } catch (err) { showToast(err.message); }
        });
        actTd.appendChild(btn);
        tr.appendChild(actTd);
        sb.appendChild(tr);
      });
    }
  }

  function renderPersonalChannelsTable(pcRes) {
    const tbody = $('pcTableBody');
    const lbl = $('pcSummaryLabel');
    if (!tbody) return;
    const channels = (pcRes && pcRes.channels) || [];
    const hrLim = Number((pcRes && pcRes.quota_hour_limit) || 30);
    const dayLim = Number((pcRes && pcRes.quota_day_limit) || 150);
    if (lbl) lbl.textContent = `${channels.length} linked`;
    tbody.innerHTML = '';
    if (!channels.length) {
      tbody.innerHTML = '<tr><td colspan="6" style="color:var(--muted);">No linked personal channels yet.</td></tr>';
      return;
    }
    channels.forEach((ch) => {
      const tr = document.createElement('tr');
      const syncPaused = Boolean(ch.sync_disabled_by_admin);
      const badgeCls = syncPaused ? 'badge-warn' : 'badge-ok';
      const badgeTxt = syncPaused ? 'Quarantined' : (ch.sync_enabled ? 'Syncing' : 'Paused');
      [
        ch.user_key || '-',
        `${ch.channel_title || 'Private Channel'} (${ch.channel_id || 0})`,
        String(ch.mapped_count || 0),
        `${ch.forwards_hour_count || 0}/${hrLim} · ${ch.forwards_day_count || 0}/${dayLim}`,
      ].forEach((val, idx) => {
        const td = document.createElement('td');
        if (idx >= 2) td.className = 'mono';
        td.textContent = val;
        tr.appendChild(td);
      });
      const stTd = document.createElement('td');
      const badge = document.createElement('span');
      badge.className = `badge ${badgeCls}`;
      badge.textContent = badgeTxt;
      if (ch.quarantine_reason) badge.title = ch.quarantine_reason;
      stTd.appendChild(badge);
      tr.appendChild(stTd);

      const actTd = document.createElement('td');
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = syncPaused ? 'btn btn-sm btn-ok' : 'btn btn-sm btn-warn';
      btn.textContent = syncPaused ? 'Enable Sync' : 'Pause Sync';
      btn.addEventListener('click', async () => {
        const nextDisabled = !syncPaused;
        const reason = nextDisabled ? (window.prompt('Optional quarantine reason:', ch.quarantine_reason || '') || '') : '';
        try {
          await api(`${ADMIN_BASE}/api/personal/channels/${encodeURIComponent(ch.user_key)}/sync`, {
            method: 'POST',
            body: JSON.stringify({ disabled: nextDisabled, reason }),
          });
          showToast(`${ch.user_key}: sync ${nextDisabled ? 'quarantined' : 'enabled'}`);
          loadLiveUsersPage();
        } catch (err) {
          showToast(err.message);
        }
      });
      actTd.appendChild(btn);
      tr.appendChild(actTd);
      tbody.appendChild(tr);
    });
  }

  async function loadMailPage() {
    try {
      const d = await api(`${ADMIN_BASE}/api/mail/log`);
      const s = d.smtp || {};
      const logs = d.logs || [];
      cpMailPreset = s.preset || 'gmail';
      if ($('mailEnabled')) $('mailEnabled').checked = !!s.enabled;
      if ($('mailHost')) $('mailHost').value = s.host || 'smtp.gmail.com';
      if ($('mailPort')) $('mailPort').value = String(s.port || 587);
      if ($('mailUser')) $('mailUser').value = s.username || '';
      if ($('mailCooldown')) $('mailCooldown').value = String(s.cooldown_min || 30);
      if ($('mailFromName')) $('mailFromName').value = s.from_name || '';
      if ($('mailPrefix')) $('mailPrefix').value = s.subject_prefix || '[AuroraPlay]';
      if ($('mailRecipients')) $('mailRecipients').value = s.recipients || '';
      if ($('mailPassBadge')) {
        $('mailPassBadge').textContent = s.password_configured ? 'Sealed (AES-256-GCM)' : 'Not Saved';
        $('mailPassBadge').className = 'badge ' + (s.password_configured ? 'badge-ok' : 'badge-warn');
      }
      const rules = s.rules || {};
      if ($('mailRuleSignup')) $('mailRuleSignup').checked = rules.user_signup !== false;
      if ($('mailRuleOffline')) $('mailRuleOffline').checked = rules.node_offline !== false;
      if ($('mailRuleResources')) $('mailRuleResources').checked = rules.disk_ram_cpu !== false;
      if ($('mailRuleSkew')) $('mailRuleSkew').checked = rules.clock_skew !== false;
      if ($('mailRuleTLS')) $('mailRuleTLS').checked = rules.tls_expiry !== false;
      if ($('mailRuleFlood')) $('mailRuleFlood').checked = rules.flood_wait !== false;
      if ($('mailRuleCD')) $('mailRuleCD').checked = rules.cd_rollout !== false;
      if ($('mailRuleDigest')) $('mailRuleDigest').checked = !!rules.daily_digest;

      $('mailPresetSeg')?.querySelectorAll('button').forEach((b) => b.classList.toggle('active', b.dataset.preset === cpMailPreset));
      const activeRules = Object.values(rules).filter(Boolean).length;
      if ($('mailKpiRelay')) $('mailKpiRelay').textContent = s.enabled ? 'Online' : 'Off';
      if ($('mailDotRelay')) $('mailDotRelay').style.background = s.enabled ? 'var(--ok)' : 'var(--warn)';
      if ($('mailKpiHost')) $('mailKpiHost').textContent = s.host || 'smtp.gmail.com';
      if ($('mailKpiAuth')) $('mailKpiAuth').textContent = s.password_configured ? 'Sealed' : 'Unset';
      if ($('mailKpiRules')) $('mailKpiRules').textContent = `${activeRules}/8`;
      if ($('mailKpiSignup')) $('mailKpiSignup').textContent = rules.user_signup !== false ? 'Every' : 'Off';
      if ($('mailKpiSent')) $('mailKpiSent').textContent = String(logs.length);
      if ($('mailKpiPort')) $('mailKpiPort').textContent = `${String(s.tls_mode || 'starttls').toUpperCase()} ${s.port || 587}`;
      const okLogs = logs.filter((l) => l.ok);
      if ($('mailKpiRtt')) $('mailKpiRtt').textContent = okLogs.length ? `${Math.round(okLogs.reduce((a, b) => a + Number(b.rtt_ms || 0), 0) / okLogs.length)}ms` : '-';

      const mb = $('mailLogBody');
      if (mb) {
        mb.innerHTML = '';
        if (!logs.length) {
          const tr = document.createElement('tr');
          const td = el('td', 'No outbound emails recorded yet.', 'muted'); td.colSpan = 6; tr.appendChild(td); mb.appendChild(tr);
        } else {
          logs.forEach((l) => {
            const tr = document.createElement('tr');
            tr.appendChild(el('td', safeTime(l.ts), 'mono muted'));
            tr.appendChild(el('td', l.event || '-', 'mono'));
            tr.appendChild(el('td', l.recipients || '-', 'mono muted'));
            tr.appendChild(el('td', l.subject || l.error || '-'));
            const stTd = document.createElement('td'); stTd.appendChild(el('span', l.ok ? 'Delivered' : 'Failed', 'badge ' + (l.ok ? 'badge-ok' : 'badge-err'))); tr.appendChild(stTd);
            tr.appendChild(el('td', `${l.rtt_ms || 0}ms`, 'mono muted'));
            mb.appendChild(tr);
          });
        }
      }
    } catch (_) {}
  }

  function collectMailDraft() {
    const port = parseInt($('mailPort')?.value || '587', 10) || 587;
    return {
      enabled: !!$('mailEnabled')?.checked,
      preset: cpMailPreset,
      host: ($('mailHost')?.value || '').trim(),
      port,
      tls_mode: port === 465 ? 'tls' : 'starttls',
      username: ($('mailUser')?.value || '').trim(),
      password: ($('mailPass')?.value || '').trim(),
      from_name: ($('mailFromName')?.value || '').trim(),
      subject_prefix: ($('mailPrefix')?.value || '').trim(),
      recipients: ($('mailRecipients')?.value || '').trim(),
      cooldown_min: parseInt($('mailCooldown')?.value || '30', 10) || 30,
      rules: {
        user_signup: !!$('mailRuleSignup')?.checked,
        node_offline: !!$('mailRuleOffline')?.checked,
        disk_ram_cpu: !!$('mailRuleResources')?.checked,
        clock_skew: !!$('mailRuleSkew')?.checked,
        tls_expiry: !!$('mailRuleTLS')?.checked,
        flood_wait: !!$('mailRuleFlood')?.checked,
        cd_rollout: !!$('mailRuleCD')?.checked,
        daily_digest: !!$('mailRuleDigest')?.checked,
      },
    };
  }

  function bindControlPlaneEvents() {
    $('drawerBackdrop')?.addEventListener('click', (e) => { if (e.target === $('drawerBackdrop')) closeDrawer(); });
    $('alertBellBtn')?.addEventListener('click', openAlertsDrawer);
    $('ovProbeFleetBtn')?.addEventListener('click', () => { $('probeRemoteBtn')?.click(); });
    $('clProbeTopBtn')?.addEventListener('click', () => { $('probeRemoteBtn')?.click(); });

    $('liveBtn')?.addEventListener('click', () => {
      cpLivePaused = !cpLivePaused;
      if ($('liveDot')) $('liveDot').style.background = cpLivePaused ? 'var(--muted)' : 'var(--ok)';
      if ($('liveTxt')) $('liveTxt').textContent = cpLivePaused ? 'Paused' : 'Live';
      showToast(cpLivePaused ? 'Live polling paused' : 'Live polling resumed');
    });

    $('rangeSeg')?.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-range]');
      if (!btn) return;
      cpRange = btn.dataset.range || '5m';
      $('rangeSeg').querySelectorAll('button').forEach((b) => b.classList.toggle('active', b === btn));
      loadOverview();
    });

    $('heroMetricSeg')?.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-metric]');
      if (!btn) return;
      cpHeroMetric = btn.dataset.metric || 'bps';
      $('heroMetricSeg').querySelectorAll('button').forEach((b) => b.classList.toggle('active', b === btn));
      const lbls = { bps: 'Throughput', users: 'Concurrent Users', ttfb_ms: 'EWMA TTFB', cpu_pct: 'Host CPU', ram_pct: 'Host RAM' };
      if ($('heroMetricLabel')) $('heroMetricLabel').textContent = lbls[cpHeroMetric] || 'Metric';
      loadOverview();
    });

    $('ovWsTabs')?.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-ov-tab]');
      if (!btn) return;
      const t = btn.dataset.ovTab;
      $('ovWsTabs').querySelectorAll('.cp-tab').forEach((b) => b.classList.toggle('active', b === btn));
      $('ovTabUsers')?.classList.toggle('hidden', t !== 'users');
      $('ovTabNodes')?.classList.toggle('hidden', t !== 'nodes');
      $('ovTabIps')?.classList.toggle('hidden', t !== 'ips');
    });

    // Context switcher menu (Coordinator + Workers SSO)
    $('ctxBtn')?.addEventListener('click', (e) => {
      e.stopPropagation();
      const menu = $('ctxMenu');
      if (!menu) return;
      const willOpen = menu.classList.contains('hidden');
      if (!willOpen) { menu.classList.add('hidden'); return; }
      menu.innerHTML = '';
      const mainIt = el('button', null, 'ctx-item');
      mainIt.append(el('span', 'Coordinator (This Server)'), el('span', isWorkerMode() ? 'NODE' : 'ALL', 'mono muted'));
      mainIt.addEventListener('click', () => { menu.classList.add('hidden'); navigateTo('overview'); });
      menu.appendChild(mainIt);
      const remotes = (overviewSnap && overviewSnap.remote_workers) || [];
      remotes.forEach((rn) => {
        const it = el('button', null, 'ctx-item');
        it.append(el('span', rn.node_id || hostFromNodeUrl(rn.url)), el('span', rn.healthy ? 'Inspect' : 'Off', 'mono muted'));
        it.addEventListener('click', () => { menu.classList.add('hidden'); openNodeInspector(rn); });
        menu.appendChild(it);
      });
      menu.classList.remove('hidden');
    });
    document.addEventListener('click', () => $('ctxMenu')?.classList.add('hidden'));

    // Ctrl+K / Escape
    window.addEventListener('keydown', (e) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        $('jumpModal')?.classList.remove('hidden');
        setTimeout(() => $('cmdSearchInput')?.focus(), 20);
      }
      if (e.key === 'Escape') { closeOverlays(); closeDrawer(); }
    });
    $('cmdSearchInput')?.addEventListener('input', (e) => {
      const q = String(e.target.value || '').trim().toLowerCase();
      document.querySelectorAll('#jumpModal [data-jump-modal]').forEach((btn) => {
        btn.classList.toggle('hidden', !!q && !btn.textContent.toLowerCase().includes(q));
      });
    });

    // Logs Severity Strip + Copy Visible
    $('logSevStrip')?.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-log-sev]');
      if (!btn) return;
      const sev = btn.dataset.logSev || 'all';
      $('logSevStrip').querySelectorAll('button').forEach((b) => b.classList.toggle('active', b === btn));
      if ($('logLevelFilter')) $('logLevelFilter').value = sev;
      loadLogs(true);
    });
    $('copyLogsBtn')?.addEventListener('click', () => {
      if (!cpLastVisibleLogs) { showToast('No logs visible to copy'); return; }
      navigator.clipboard?.writeText(cpLastVisibleLogs).then(() => showToast('Visible logs copied'));
    });

    // Live Users page events
    $('luTabs')?.addEventListener('click', (e) => {
      const b = e.target.closest('[data-lu-tab]'); if (!b) return;
      cpLuTab = b.dataset.luTab;
      $('luTabs').querySelectorAll('.cp-tab').forEach((x) => x.classList.toggle('active', x === b));
      renderLiveUsersPage();
    });
    $('luFilterSeg')?.addEventListener('click', (e) => {
      const b = e.target.closest('[data-lu-filter]'); if (!b) return;
      cpLuFilter = b.dataset.luFilter;
      $('luFilterSeg').querySelectorAll('button').forEach((x) => x.classList.toggle('active', x === b));
      renderLiveUsersPage();
    });
    $('luViewSeg')?.addEventListener('click', (e) => {
      const b = e.target.closest('[data-lu-view]'); if (!b) return;
      cpLuView = b.dataset.luView;
      $('luViewSeg').querySelectorAll('button').forEach((x) => x.classList.toggle('active', x === b));
      renderLiveUsersPage();
    });
    $('luSearchInp')?.addEventListener('input', () => renderLiveUsersPage());
    $('luMaskIpBtn')?.addEventListener('click', () => {
      cpLuMaskIP = !cpLuMaskIP;
      if ($('luMaskIpBtn')) $('luMaskIpBtn').textContent = `Mask Guest IPs: ${cpLuMaskIP ? 'ON' : 'OFF'}`;
      renderLiveUsersPage();
    });
    $('luExportCsvBtn')?.addEventListener('click', () => {
      const rows = (cpLastLiveUsers.sessions || []).map((s) => [s.user, s.class, s.media_label, s.node_id, s.threads, s.duration_sec, s.client_hint].map((v) => `"${String(v || '').replace(/"/g, '""')}"`).join(','));
      const csv = ['user,class,media,node,threads,duration_sec,client', ...rows].join('\n');
      const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' });
      const a = document.createElement('a'); a.href = URL.createObjectURL(blob); a.download = 'aurora-live-users.csv'; a.click();
      showToast('Exported live users CSV');
    });

    // Mail page events
    $('mailTabs')?.addEventListener('click', (e) => {
      const b = e.target.closest('[data-mail-tab]'); if (!b) return;
      const t = b.dataset.mailTab;
      $('mailTabs').querySelectorAll('.cp-tab').forEach((x) => x.classList.toggle('active', x === b));
      $('mailPanelSmtp')?.classList.toggle('hidden', t !== 'smtp');
      $('mailPanelRules')?.classList.toggle('hidden', t !== 'rules');
      $('mailPanelLog')?.classList.toggle('hidden', t !== 'log');
    });
    $('mailPresetSeg')?.addEventListener('click', (e) => {
      const b = e.target.closest('[data-preset]'); if (!b) return;
      cpMailPreset = b.dataset.preset;
      $('mailPresetSeg').querySelectorAll('button').forEach((x) => x.classList.toggle('active', x === b));
      if (cpMailPreset === 'gmail') { if ($('mailHost')) $('mailHost').value = 'smtp.gmail.com'; if ($('mailPort')) $('mailPort').value = '587'; }
      if (cpMailPreset === 'outlook') { if ($('mailHost')) $('mailHost').value = 'smtp.office365.com'; if ($('mailPort')) $('mailPort').value = '587'; }
      if (cpMailPreset === 'zoho') { if ($('mailHost')) $('mailHost').value = 'smtp.zoho.com'; if ($('mailPort')) $('mailPort').value = '587'; }
    });
    $('mailSaveBtn')?.addEventListener('click', async () => {
      try {
        const draft = collectMailDraft();
        if (!draft.password) delete draft.password;
        await api(`${ADMIN_BASE}/api/settings`, { method: 'PUT', body: JSON.stringify({ smtp: draft }) });
        if ($('mailPass')) $('mailPass').value = '';
        showToast('SMTP settings encrypted & applied live');
        loadMailPage();
        loadOverview();
      } catch (err) { showToast(`Save failed: ${err.message}`); }
    });
    $('mailTestBtn')?.addEventListener('click', async () => {
      const box = $('mailTraceBox');
      const badgeEl = $('mailTraceBadge');
      if (badgeEl) badgeEl.textContent = 'Testing...';
      if (box) box.textContent = 'Running DNS -> TCP -> TLS -> AUTH -> SENT...';
      try {
        const res = await api(`${ADMIN_BASE}/api/mail/test`, { method: 'POST', body: JSON.stringify(collectMailDraft()) });
        if (box) {
          box.innerHTML = '';
          (res.steps || []).forEach((st) => {
            const line = el('div', null, '');
            const tag = el('span', `[${st.step}] `, '');
            tag.style.color = st.ok ? 'var(--ok)' : 'var(--err)';
            line.append(tag, document.createTextNode(st.message || ''));
            box.appendChild(line);
          });
        }
        if (badgeEl) badgeEl.textContent = 'OK';
        showToast('Test email delivered!');
        loadMailPage();
      } catch (err) {
        if (badgeEl) badgeEl.textContent = 'Failed';
        if (box) box.textContent = `ERROR: ${err.message}`;
        showToast(`SMTP test failed: ${err.message}`);
      }
    });
  }

  async function boot() {
    applyNodeModeUI(currentNodeMode);
    bindEvents();
    bindControlPlaneEvents();
    const initialSlug = resolveSlugFromLocation();
    navigateTo(initialSlug, { skipHistory: true, skipFetch: true });

    try {
      await api(`${ADMIN_BASE}/api/overview`);
      setAuthVisible(true);
      refreshPageData(initialSlug);
      if (!isWorkerMode()) {
        loadPromoterStatus();
        loadCatalogSources();
      }
      loadSettings();
      startPolling();
    } catch (_) {
      setAuthVisible(false);
    }
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', boot);
  } else {
    boot();
  }
})();
