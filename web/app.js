(() => {
  const PRESET_TAGS = ["research", "writing", "code", "image", "data", "ops"];

  const state = {
    initialized: false,
    authenticated: false,
    publicBaseUrl: "",
    view: "overview", // overview | tasks | account | project | task | onboarding | keys | settings
    viewId: null,
    taskFilter: "",
    accounts: [],
    overview: null,
    tasksList: [],
    accountDetail: null,
    projectDetail: null,
    projectHistory: null,
    taskDetail: null,
    keys: [],
    lastCreatedKey: null,
    settings: null,
    onboardMode: "cookie", // cookie | otp
    otpEmail: "",
    modalOpen: false,
  };

  let pollTimer = null;
  const $ = (sel, root = document) => root.querySelector(sel);

  function esc(str) {
    if (str === null || str === undefined) return "";
    return String(str)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function fmtTime(ts) {
    if (!ts) return "—";
    const d = new Date(ts > 1e12 ? ts : ts * 1000);
    return d.toLocaleString("zh-CN", { hour12: false, month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
  }

  function fmtBytes(n) {
    if (!n) return "0 B";
    if (n < 1024) return n + " B";
    if (n < 1024 * 1024) return (n / 1024).toFixed(1) + " KB";
    return (n / (1024 * 1024)).toFixed(2) + " MB";
  }

  function toast(msg, kind = "ok") {
    const el = document.createElement("div");
    el.className = "toast " + kind;
    el.textContent = msg;
    $("#toast-container").appendChild(el);
    setTimeout(() => el.remove(), 3600);
  }

  async function api(path, opts = {}) {
    const res = await fetch(path, {
      credentials: "same-origin",
      headers: {
        ...(opts.body && !(opts.body instanceof FormData) ? { "Content-Type": "application/json" } : {}),
        ...(opts.headers || {}),
      },
      ...opts,
      body: opts.body && !(opts.body instanceof FormData) ? JSON.stringify(opts.body) : opts.body,
    });
    const text = await res.text();
    let data = {};
    try { data = text ? JSON.parse(text) : {}; } catch { data = { error: text }; }
    if (!res.ok) {
      if (res.status === 401 && state.authenticated) {
        state.authenticated = false;
        stopAutoPoll();
        render();
      }
      throw new Error(data.error || `HTTP ${res.status}`);
    }
    return data;
  }

  function statusBadge(status) {
    const map = {
      healthy: ["badge-ok", "正常"],
      expired: ["badge-err", "Cookie 失效"],
      error: ["badge-err", "异常"],
      pending: ["badge-warn", "待验证"],
      disabled: ["badge-neutral", "已暂停"],
      queued: ["badge-neutral", "排队中"],
      dispatched: ["badge-info", "已派发"],
      running: ["badge-info", "执行中"],
      awaiting_clarification: ["badge-warn", "待澄清"],
      done: ["badge-ok", "已完成"],
      failed: ["badge-err", "失败"],
      cancelled: ["badge-neutral", "已取消"],
    };
    const [cls, label] = map[status] || ["badge-neutral", status];
    return `<span class="badge ${cls}">${esc(label)}</span>`;
  }

  function sourceBadge(src) {
    const map = {
      commander_mcp: ["badge-info", "主 Hark MCP"],
      local_api: ["badge-neutral", "本地 API"],
      panel: ["badge-neutral", "面板"],
    };
    const [cls, label] = map[src] || ["badge-neutral", src || "—"];
    return `<span class="badge ${cls}">${esc(label)}</span>`;
  }

  function quotaBar(label, pct, used, limit, resetAt) {
    const p = Math.max(0, Math.min(100, Number(pct ?? 100)));
    const cls = p <= 10 ? "danger" : p <= 30 ? "warn" : "";
    const detail = limit > 0
      ? `剩 ${p}% · ${(limit - used).toLocaleString()} / ${limit.toLocaleString()}`
      : `剩 ${p}%`;
    return `
      <div class="quota-block">
        <div class="quota-row">
          <span>${esc(label)}</span>
          <span>${esc(detail)}</span>
        </div>
        <div class="progress"><div class="progress-fill ${cls}" style="width:${p}%"></div></div>
        ${resetAt ? `<div class="muted" style="font-size:11px;margin-top:2px;">重置：${esc(resetAt)}</div>` : ""}
      </div>
    `;
  }

  function currentOrigin() {
    return (state.publicBaseUrl || window.location.origin).replace(/\/+$/, "");
  }

  // =========================================================================
  // Auto-poll when tasks are active (pauses when modal/input is focused)
  // =========================================================================
  function startAutoPoll() {
    stopAutoPoll();
    pollTimer = setInterval(async () => {
      if (!state.authenticated || state.modalOpen) return;
      const activeTag = document.activeElement?.tagName;
      if (activeTag === "INPUT" || activeTag === "TEXTAREA" || activeTag === "SELECT") return;
      if (state.view === "overview") {
        try {
          const data = await api("/panel/api/overview");
          state.overview = data;
          state.accounts = data.accounts || [];
          render();
        } catch {}
      } else if (state.view === "task" && state.viewId) {
        const st = state.taskDetail?.task?.status;
        if (st && !["done", "failed", "cancelled"].includes(st)) {
          try {
            state.taskDetail = await api(`/panel/api/tasks/${encodeURIComponent(state.viewId)}`);
            render();
          } catch {}
        }
      } else if (state.view === "tasks") {
        try {
          const q = state.taskFilter ? `?status=${encodeURIComponent(state.taskFilter)}` : "";
          const res = await api(`/panel/api/tasks${q}`);
          state.tasksList = res.tasks || [];
          render();
        } catch {}
      }
    }, 8000);
  }

  function stopAutoPoll() {
    if (pollTimer) { clearInterval(pollTimer); pollTimer = null; }
  }

  // =========================================================================
  // Bootstrap & Navigation
  // =========================================================================
  async function bootstrap() {
    try {
      const st = await api("/panel/api/status");
      state.initialized = !!st.initialized;
      state.authenticated = !!st.authenticated;
      state.publicBaseUrl = st.public_base_url || "";
      if (state.initialized && state.authenticated) {
        startAutoPoll();
        await navigate("overview");
      } else {
        render();
      }
    } catch (e) {
      $("#app").innerHTML = `<div class="loading-screen">连接失败：${esc(e.message)}</div>`;
    }
  }

  async function refreshSidebarAccounts() {
    try {
      const res = await api("/panel/api/accounts");
      state.accounts = res.accounts || [];
    } catch {}
  }

  async function navigate(view, id = null) {
    state.view = view;
    state.viewId = id;
    render();
    try {
      if (view === "overview") {
        state.overview = await api("/panel/api/overview");
        state.accounts = state.overview.accounts || [];
        if (state.overview.settings?.public_base_url) {
          state.publicBaseUrl = state.overview.settings.public_base_url;
        }
      } else if (view === "tasks") {
        const q = state.taskFilter ? `?status=${encodeURIComponent(state.taskFilter)}&limit=100` : "?limit=100";
        const [tRes] = await Promise.all([api(`/panel/api/tasks${q}`), refreshSidebarAccounts()]);
        state.tasksList = tRes.tasks || [];
      } else if (view === "account") {
        const [d] = await Promise.all([api(`/panel/api/accounts/${encodeURIComponent(id)}`), refreshSidebarAccounts()]);
        state.accountDetail = d;
      } else if (view === "project") {
        state.projectDetail = await api(`/panel/api/projects/${encodeURIComponent(id)}`);
        state.projectHistory = null;
        render();
        try {
          const hist = await api(`/panel/api/projects/${encodeURIComponent(id)}/history`);
          state.projectHistory = hist.messages || [];
        } catch (he) {
          state.projectHistory = { error: he.message };
        }
      } else if (view === "task") {
        state.taskDetail = await api(`/panel/api/tasks/${encodeURIComponent(id)}`);
      } else if (view === "keys") {
        const [kRes] = await Promise.all([api("/panel/api/keys"), refreshSidebarAccounts()]);
        state.keys = kRes.keys || [];
      } else if (view === "settings") {
        const [s] = await Promise.all([api("/panel/api/settings"), refreshSidebarAccounts()]);
        state.settings = s;
        state.publicBaseUrl = s.public_base_url || "";
      } else if (view === "onboarding") {
        await refreshSidebarAccounts();
      }
      render();
    } catch (e) {
      toast(e.message, "err");
    }
  }

  // =========================================================================
  // Setup & Login Views
  // =========================================================================
  function renderSetup() {
    return `
      <div class="auth-wrap">
        <div class="auth-card">
          <div class="auth-mark"><span class="brand-square">H</span> Hark 调度池</div>
          <h1>首次启动初始化</h1>
          <p class="subtitle">设置管理员密码与公网域名即可开始。Cookie 加密密钥已在数据卷自动生成（权限 0600）。</p>
          <form id="setup-form">
            <div class="form-group">
              <label>管理员密码（至少 8 位）</label>
              <input type="password" id="setup-pw" required minlength="8" autocomplete="new-password" placeholder="输入管理员密码" />
            </div>
            <div class="form-group">
              <label>确认密码</label>
              <input type="password" id="setup-pw2" required minlength="8" autocomplete="new-password" placeholder="再次输入密码" />
            </div>
            <div class="form-group">
              <label>公网访问地址（可选，后续可改）</label>
              <input type="text" id="setup-url" value="${esc(window.location.origin)}" placeholder="https://pool.example.com" />
            </div>
            <button type="submit" class="btn btn-primary" style="width:100%;">完成初始化</button>
          </form>
        </div>
      </div>
    `;
  }

  function renderLogin() {
    return `
      <div class="auth-wrap">
        <div class="auth-card">
          <div class="auth-mark"><span class="brand-square">H</span> Hark 调度池</div>
          <h1>管理员登录</h1>
          <p class="subtitle">输入管理员密码进入调度控制台</p>
          <form id="login-form">
            <div class="form-group">
              <label>密码</label>
              <input type="password" id="login-pw" required autofocus autocomplete="current-password" placeholder="管理员密码" />
            </div>
            <button type="submit" class="btn btn-primary" style="width:100%;">进入面板</button>
          </form>
        </div>
      </div>
    `;
  }

  // =========================================================================
  // Shell Layout
  // =========================================================================
  function pageMeta() {
    if (state.view === "overview") return ["总览", "三账号状态、额度与近期调度"];
    if (state.view === "tasks") return ["任务队列", "按状态筛选、查看时间线或处理待澄清任务"];
    if (state.view === "account") {
      const a = state.accountDetail?.account;
      return [a ? `账号 · ${a.alias}` : "账号详情", a?.email || "主聊天、项目隔离列表与保活管理"];
    }
    if (state.view === "project") {
      const p = state.projectDetail?.project;
      return [p ? p.title : "项目详情", p ? `${p.account_alias} · ${p.hark_conversation_id}` : "会话历史与产出文件"];
    }
    if (state.view === "task") {
      const t = state.taskDetail?.task;
      return [t ? t.title : "任务详情", t ? `${t.id} · ${t.assigned_account_alias || "待分配"}` : ""];
    }
    if (state.view === "onboarding") return ["接入与登录", "导入 Hark Session Cookie 或邮箱 OTP 登录，并复制主 Hark MCP 引导语"];
    if (state.view === "keys") return ["API Keys", "按 commander / local / worker_submit 分权管理密钥"];
    if (state.view === "settings") return ["系统设置", "并发、超时、额度闸门、轮询与保活间隔即时生效"];
    return ["Hark 调度池", ""];
  }

  function renderSidebar() {
    const navBtn = (id, label, badgeHtml = "") => `
      <button class="nav-item ${state.view === id ? "active" : ""}" data-nav="${id}">
        <span class="nav-item-left"><span class="nav-item-label">${label}</span></span>
        ${badgeHtml}
      </button>
    `;
    const awaiting = state.overview?.task_counts?.awaiting_clarification || 0;
    const accItems = (state.accounts || []).map(a => {
      const dotCls = !a.enabled ? "" : a.status === "healthy" ? "ok" : a.status === "pending" ? "warn" : "err";
      const isAct = state.view === "account" && state.viewId === a.id;
      return `
        <button class="nav-item ${isAct ? "active" : ""}" data-open-account="${esc(a.id)}">
          <span class="nav-item-left">
            <span class="status-dot ${dotCls}"></span>
            <span class="nav-item-label">${esc(a.alias)}</span>
          </span>
          <span class="muted" style="font-size:11.5px;">${a.busy ? "忙" : `${a.project_count || 0}项`}</span>
        </button>
      `;
    }).join("");

    return `
      <aside class="sidebar">
        <div class="brand" data-nav="overview">
          <div class="brand-name"><span class="brand-square">H</span>Hark 调度池</div>
        </div>
        <button class="btn btn-primary" id="btn-open-dispatch" style="width:100%;margin-bottom:8px;">+ 派发任务</button>

        <div class="nav-section">工作台</div>
        ${navBtn("overview", "总览")}
        ${navBtn("tasks", "任务队列", awaiting > 0 ? `<span class="badge badge-warn">${awaiting}</span>` : "")}

        <div class="sidebar-accounts">
          <div class="nav-section">账号 (${state.accounts.length})</div>
          ${accItems || `<div class="muted" style="padding:4px 10px;font-size:12px;">尚未接入账号</div>`}
        </div>

        <div class="nav-section">管理</div>
        ${navBtn("onboarding", "接入与登录")}
        ${navBtn("keys", "API Keys")}
        ${navBtn("settings", "系统设置")}

        <div class="sidebar-footer">
          <button class="nav-item" id="btn-logout"><span class="nav-item-left">退出登录</span></button>
        </div>
      </aside>
    `;
  }

  // =========================================================================
  // Views
  // =========================================================================
  function renderOverview() {
    const data = state.overview;
    if (!data) return `<div class="card muted">加载中...</div>`;
    const accounts = data.accounts || [];
    const tasks = data.recent_tasks || [];
    const counts = data.task_counts || {};
    const healthyCount = accounts.filter(a => a.status === "healthy" && a.enabled).length;

    const accGrid = accounts.length === 0
      ? `<div class="card">
          <div class="flex-between">
            <div>
              <h3 class="card-title">还没有接入 Hark 账号</h3>
              <p class="subtext" style="margin:4px 0 0;">依次接入 Gmail（指挥官）、QQ（调研/写作）、GitHub（代码/生图）三个账号即可开始调度。</p>
            </div>
            <button class="btn btn-primary" data-nav="onboarding">去接入账号</button>
          </div>
        </div>`
      : `<div class="grid-3">${accounts.map(a => `
          <div class="card clickable ${a.status === "expired" || a.status === "error" ? "expired-card" : ""}" data-open-account="${esc(a.id)}">
            <div class="card-header">
              <div>
                <div style="font-size:16px;font-weight:650;">${esc(a.alias)}</div>
                <div class="muted" style="font-size:12px;">${esc(a.email || "未验证邮箱")}</div>
              </div>
              <div class="flex-gap">
                <span class="badge badge-neutral">${a.role === "commander" ? "指挥官" : "Worker"}</span>
                ${statusBadge(a.enabled ? a.status : "disabled")}
              </div>
            </div>
            <div class="flex-between" style="font-size:12.5px;color:var(--ink-2);">
              <span>套餐 <strong>${esc(a.plan_name || "—")}</strong></span>
              <span>${a.project_count || 0} 个项目 · ${a.busy ? `<strong style="color:var(--warn);">执行中 (${a.active_tasks})</strong>` : `<span style="color:var(--ok);">空闲</span>`}</span>
            </div>
            ${quotaBar("日额度", a.daily_remaining_pct, a.daily_used, a.daily_limit, a.daily_resets_at)}
            ${quotaBar("月度池", a.monthly_remaining_pct, a.monthly_used, a.monthly_limit, a.monthly_resets_at)}
            ${a.status === "expired" ? `
              <div class="banner banner-err mt-12" style="padding:8px 10px;margin-bottom:0;font-size:12px;">
                Cookie 已失效，已暂停接活并将排队任务自动改道。
              </div>` : ""}
            <div class="flex-between mt-12">
              <div>${(a.specialty || []).map(t => `<span class="tag">${esc(t)}</span>`).join("")}</div>
              <div class="flex-gap">
                ${a.status === "expired"
                  ? `<button class="btn btn-primary btn-sm" data-quick-relogin="${esc(a.id)}" data-alias="${esc(a.alias)}">重新登录</button>`
                  : `<button class="btn btn-sm" data-acc-sync="${esc(a.id)}">同步</button>
                     <button class="btn btn-sm" data-acc-keepalive="${esc(a.id)}">保活</button>`}
              </div>
            </div>
          </div>
        `).join("")}</div>`;

    return `
      <div class="metrics">
        <div class="metric"><div class="metric-label">健康账号</div><div class="metric-val">${healthyCount} <span class="muted" style="font-size:14px;font-weight:500;">/ ${accounts.length}</span></div></div>
        <div class="metric"><div class="metric-label">排队中</div><div class="metric-val">${counts.queued || 0}</div></div>
        <div class="metric"><div class="metric-label">执行中</div><div class="metric-val">${(counts.dispatched || 0) + (counts.running || 0)}</div></div>
        <div class="metric"><div class="metric-label">待澄清</div><div class="metric-val" style="color:${(counts.awaiting_clarification||0)>0?'var(--warn)':'inherit'}">${counts.awaiting_clarification || 0}</div></div>
        <div class="metric"><div class="metric-label">已完成</div><div class="metric-val">${counts.done || 0}</div></div>
      </div>

      ${accGrid}

      <div class="card mt-16">
        <div class="card-header">
          <h2 class="card-title">近期任务</h2>
          <button class="btn btn-sm" data-nav="tasks">查看全部</button>
        </div>
        ${renderTasksTable(tasks)}
      </div>
    `;
  }

  function renderTasksPage() {
    const filters = [
      ["", "全部"],
      ["running", "执行中"],
      ["awaiting_clarification", "待澄清"],
      ["queued", "排队中"],
      ["done", "已完成"],
      ["failed", "失败"],
    ];
    return `
      <div class="card">
        <div class="card-header">
          <div class="seg-tabs">
            ${filters.map(([v, label]) => `<button class="seg-tab ${state.taskFilter === v ? "active" : ""}" data-task-filter="${v}">${label}</button>`).join("")}
          </div>
          <button class="btn btn-primary btn-sm" id="btn-open-dispatch-2">+ 派发任务</button>
        </div>
        ${renderTasksTable(state.tasksList)}
      </div>
    `;
  }

  function renderTasksTable(tasks) {
    if (!tasks || tasks.length === 0) {
      return `<div class="muted" style="text-align:center;padding:28px 0;">暂无任务记录</div>`;
    }
    return `
      <div class="table-wrap">
        <table>
          <thead>
            <tr><th>任务</th><th>来源</th><th>状态</th><th>执行账号 / 项目</th><th>角色</th><th>时间</th></tr>
          </thead>
          <tbody>
            ${tasks.map(t => `
              <tr class="clickable-row" data-open-task="${esc(t.id)}">
                <td>
                  <div style="font-weight:600;">${esc(t.title)}</div>
                  <div class="muted mono" style="font-size:11.5px;">${esc(t.id)}</div>
                </td>
                <td>${sourceBadge(t.source)}</td>
                <td>${statusBadge(t.status)}</td>
                <td>
                  <div>${esc(t.assigned_account_alias || t.requested_account || "自动路由")}</div>
                  <div class="muted" style="font-size:12px;">${esc(t.assigned_project_title || t.requested_project || "—")}</div>
                </td>
                <td>${t.requested_role ? `<span class="tag">${esc(t.requested_role)}</span>` : `<span class="muted">—</span>`}</td>
                <td class="muted">${fmtTime(t.created_at)}</td>
              </tr>
            `).join("")}
          </tbody>
        </table>
      </div>
    `;
  }

  function renderAccountDetail() {
    const d = state.accountDetail;
    if (!d) return `<div class="card muted">加载中...</div>`;
    const a = d.account;
    const allProjects = d.projects || [];
    const mainChat = allProjects.find(p => p.kind === "main");
    const projects = allProjects.filter(p => p.kind !== "main");
    const activeCount = projects.filter(p => !p.archived).length;

    return `
      <div class="card ${a.status === "expired" ? "expired-card" : ""}">
        <div class="flex-between">
          <div>
            <div class="flex-gap">
              <h2 style="margin:0;font-size:18px;">${esc(a.alias)}</h2>
              <span class="badge badge-neutral">${a.role === "commander" ? "指挥官" : "Worker"}</span>
              ${statusBadge(a.enabled ? a.status : "disabled")}
            </div>
            <div class="muted mt-8" style="font-size:12.5px;">
              ${esc(a.email || "—")} · 套餐 ${esc(a.plan_name || "—")} · 上次保活 ${fmtTime(a.last_keepalive_at)} · 上次同步 ${fmtTime(a.last_sync_at)}
            </div>
            ${a.status_message && a.status !== "healthy" ? `<div style="color:var(--err);margin-top:6px;font-size:12.5px;">原因：${esc(a.status_message)}</div>` : ""}
          </div>
          <div class="flex-gap">
            <button class="btn btn-primary btn-sm" id="btn-new-project">+ 新建项目</button>
            <button class="btn btn-sm" data-acc-sync="${esc(a.id)}">同步项目</button>
            <button class="btn btn-sm" data-acc-keepalive="${esc(a.id)}">刷新额度</button>
            <button class="btn btn-sm" data-quick-relogin="${esc(a.id)}" data-alias="${esc(a.alias)}">重新登录</button>
            <button class="btn btn-sm" id="btn-toggle-enable">${a.enabled ? "暂停接活" : "恢复接活"}</button>
            <button class="btn btn-danger btn-sm" id="btn-delete-acc">删除</button>
          </div>
        </div>
        <div class="grid-2 mt-12">
          <div>${quotaBar("日额度", a.daily_remaining_pct, a.daily_used, a.daily_limit, a.daily_resets_at)}</div>
          <div>${quotaBar("月度池", a.monthly_remaining_pct, a.monthly_used, a.monthly_limit, a.monthly_resets_at)}</div>
        </div>
      </div>

      ${mainChat ? `
        <div class="card clickable" data-open-project="${esc(mainChat.id)}">
          <div class="flex-between">
            <div class="flex-gap">
              <span class="badge badge-neutral">置顶主聊天</span>
              <strong>${esc(mainChat.title)}</strong>
              <span class="muted mono" style="font-size:12px;">${esc(mainChat.hark_conversation_id)}</span>
            </div>
            <span class="subtext" style="font-size:13px;">查看会话 →</span>
          </div>
        </div>
      ` : ""}

      <div class="card">
        <div class="card-header">
          <h3 class="card-title">项目列表（共 ${projects.length} 个，活跃 ${activeCount} 个）</h3>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr><th>项目名称</th><th>角色标签</th><th>状态</th><th>任务数</th><th>最近任务</th><th>操作</th></tr>
            </thead>
            <tbody>
              ${projects.length === 0 ? `<tr><td colspan="6" class="muted" style="text-align:center;padding:24px;">暂无项目，点击上方「同步项目」或「新建项目」</td></tr>` :
                projects.map(p => `
                  <tr class="clickable-row" data-open-project="${esc(p.id)}">
                    <td>
                      <div style="font-weight:600;">${esc(p.title)}</div>
                      <div class="muted mono" style="font-size:11.5px;">${esc(p.hark_conversation_id)}</div>
                    </td>
                    <td>
                      ${(p.role_tags || []).length ? p.role_tags.map(t => `<span class="tag">${esc(t)}</span>`).join("") : `<span class="muted">未设置</span>`}
                    </td>
                    <td>
                      ${p.archived ? `<span class="badge badge-neutral">已归档</span>` :
                        p.busy_task_id ? `<span class="badge badge-warn">执行中</span>` :
                        `<span class="badge badge-ok">空闲</span>`}
                    </td>
                    <td>${p.task_count || 0}</td>
                    <td class="muted">${fmtTime(p.last_task_at)}</td>
                    <td>
                      <div class="flex-gap">
                        <button class="btn btn-sm" data-edit-tags="${esc(p.id)}" data-title="${esc(p.title)}" data-current-tags="${esc((p.role_tags||[]).join(","))}">编辑标签</button>
                        ${!p.archived ? `<button class="btn btn-sm" data-dispatch-project="${esc(p.id)}" data-dispatch-acc="${esc(a.alias)}">派活</button>` : ""}
                      </div>
                    </td>
                  </tr>
                `).join("")}
            </tbody>
          </table>
        </div>
      </div>
    `;
  }

  function renderProjectDetail() {
    const d = state.projectDetail;
    if (!d) return `<div class="card muted">加载中...</div>`;
    const p = d.project;
    const tasks = d.tasks || [];
    const files = d.files || [];

    let historyHtml = `<div class="muted">正在从 Hark 拉取会话历史...</div>`;
    if (state.projectHistory) {
      if (state.projectHistory.error) {
        historyHtml = `<div style="color:var(--err);">拉取失败：${esc(state.projectHistory.error)}</div>`;
      } else if (state.projectHistory.length === 0) {
        historyHtml = `<div class="muted">会话暂无消息</div>`;
      } else {
        historyHtml = state.projectHistory.map(m => `
          <div class="chat-msg ${m.role === "user" ? "user" : "assistant"}">
            <div class="chat-meta">${esc(m.role)} · ${fmtTime(m.timestamp)}${m.job_status ? ` · ${esc(m.job_status)}` : ""}</div>
            <div>${esc(m.content || (m.attachments?.length ? "[附件]" : "(空消息)"))}</div>
            ${(m.attachments || []).length ? `<div class="mt-8">${m.attachments.map(att => `<span class="tag">${esc(att.name || att.media_type)}</span>`).join("")}</div>` : ""}
          </div>
        `).join("");
      }
    }

    return `
      <div class="flex-between mb-12">
        <button class="btn btn-sm" data-open-account="${esc(p.account_id)}">← 返回 ${esc(p.account_alias)}</button>
        <div class="flex-gap">
          ${p.kind !== "main" && !p.archived ? `<button class="btn btn-primary btn-sm" data-dispatch-project="${esc(p.id)}" data-dispatch-acc="${esc(p.account_alias)}">向此项目派活</button>` : ""}
          ${p.kind !== "main" ? `<button class="btn btn-sm" data-edit-tags="${esc(p.id)}" data-title="${esc(p.title)}" data-current-tags="${esc((p.role_tags||[]).join(","))}">编辑标签</button>` : ""}
          ${p.kind !== "main" ? `<button class="btn btn-sm" id="btn-rotate-project">摘要轮换新项目</button>` : ""}
          ${p.kind !== "main" ? `<button class="btn btn-danger btn-sm" id="btn-archive-project">${p.archived ? "取消归档" : "归档"}</button>` : ""}
        </div>
      </div>

      <div class="card">
        <div class="flex-between">
          <div>
            <div class="flex-gap">
              <strong style="font-size:16px;">${esc(p.title)}</strong>
              ${p.kind === "main" ? `<span class="badge badge-neutral">主聊天</span>` : p.archived ? `<span class="badge badge-neutral">已归档</span>` : `<span class="badge badge-ok">活跃</span>`}
            </div>
            <div class="muted mono mt-8" style="font-size:12px;">${esc(p.id)} · ${esc(p.hark_conversation_id)} · ${p.message_count || 0} 条消息</div>
          </div>
          <div>${(p.role_tags || []).map(t => `<span class="tag">${esc(t)}</span>`).join("")}</div>
        </div>
      </div>

      <div class="card">
        <div class="card-header">
          <h3 class="card-title">会话历史</h3>
          <button class="btn btn-sm" id="btn-refresh-history">刷新</button>
        </div>
        <div class="chat-log">${historyHtml}</div>
        <form id="manual-msg-form" class="flex-gap">
          <input type="text" id="manual-msg-input" placeholder="直接向此 Hark 会话发消息..." style="flex:1;" />
          <button type="submit" class="btn btn-primary">发送</button>
        </form>
      </div>

      <div class="grid-2">
        <div class="card">
          <h3 class="card-title mb-12">任务记录 (${tasks.length})</h3>
          ${tasks.length === 0 ? `<div class="muted">暂无任务</div>` :
            `<div class="table-wrap"><table>
              <thead><tr><th>任务</th><th>状态</th><th>时间</th></tr></thead>
              <tbody>${tasks.map(t => `<tr class="clickable-row" data-open-task="${esc(t.id)}"><td>${esc(t.title)}</td><td>${statusBadge(t.status)}</td><td class="muted">${fmtTime(t.created_at)}</td></tr>`).join("")}</tbody>
            </table></div>`}
        </div>
        <div class="card">
          <h3 class="card-title mb-12">产出文件 (${files.length})</h3>
          ${files.length === 0 ? `<div class="muted">暂无文件</div>` :
            files.map(f => `
              <div class="flex-between" style="padding:8px 0;border-bottom:1px solid var(--border);">
                <div>
                  <div style="font-weight:550;">${esc(f.original_name)}</div>
                  <div class="muted" style="font-size:12px;">${esc(f.media_type)} · ${fmtBytes(f.size_bytes)} · ${fmtTime(f.created_at)}</div>
                </div>
                <a class="btn btn-sm" href="${esc(f.download_url)}" target="_blank">下载</a>
              </div>
            `).join("")}
        </div>
      </div>
    `;
  }

  function renderTaskDetail() {
    const d = state.taskDetail;
    if (!d) return `<div class="card muted">加载中...</div>`;
    const t = d.task;
    const events = d.events || [];
    const files = d.files || [];

    return `
      <div class="flex-between mb-12">
        <button class="btn btn-sm" data-nav="tasks">← 返回任务列表</button>
        <div class="flex-gap">
          ${(t.status === "failed" || t.status === "cancelled") ? `<button class="btn btn-primary btn-sm" id="btn-retry-task">重试/重派</button>` : ""}
          ${(!["done", "failed", "cancelled"].includes(t.status)) ? `<button class="btn btn-danger btn-sm" id="btn-cancel-task">取消任务</button>` : ""}
        </div>
      </div>

      <div class="card">
        <div class="flex-gap">
          <h2 style="margin:0;font-size:18px;">${esc(t.title)}</h2>
          ${statusBadge(t.status)}
          ${sourceBadge(t.source)}
        </div>
        <div class="muted mt-8" style="font-size:12.5px;">
          <span class="mono">${esc(t.id)}</span> ·
          账号 <strong>${esc(t.assigned_account_alias || t.requested_account || "待分配")}</strong> ·
          项目 ${t.assigned_project_id ? `<a href="#" data-open-project="${esc(t.assigned_project_id)}">${esc(t.assigned_project_title)}</a>` : esc(t.requested_project || "待分配")} ·
          重试 ${t.retry_count} · 超时 ${t.timeout_seconds}s
        </div>
        ${t.error_message ? `<div class="banner banner-err mt-12" style="margin-bottom:0;font-size:13px;">${esc(t.error_message)}</div>` : ""}
      </div>

      ${t.status === "awaiting_clarification" ? `
        <div class="banner banner-warn">
          <div style="font-weight:650;color:var(--warn);margin-bottom:6px;">Worker 正在等待你的澄清</div>
          <div style="white-space:pre-wrap;margin-bottom:12px;">${esc(t.clarification_question)}</div>
          <form id="clarify-form" class="flex-gap">
            <input type="text" id="clarify-input" required placeholder="输入答复，将在同一 Hark 会话中续聊..." style="flex:1;" />
            <button type="submit" class="btn btn-primary">回复并继续</button>
          </form>
        </div>
      ` : ""}

      <div class="grid-2">
        <div class="card">
          <h3 class="card-title mb-12">任务简报</h3>
          <div class="code-box">${esc(t.brief)}</div>
          ${t.result_text || t.result_summary ? `
            <div class="flex-between mt-16 mb-12">
              <h3 class="card-title">执行结果</h3>
              ${t.result_source ? `<span class="badge badge-neutral">${esc(t.result_source)}</span>` : ""}
            </div>
            <div class="code-box">${esc(t.result_text || t.result_summary)}</div>
          ` : ""}
          ${files.length ? `
            <h3 class="card-title mt-16 mb-12">关联文件 (${files.length})</h3>
            ${files.map(f => `
              <div class="flex-between" style="padding:8px 0;border-bottom:1px solid var(--border);">
                <div>
                  <span class="badge ${f.direction === "output" ? "badge-ok" : "badge-neutral"}">${f.direction === "output" ? "产出" : "输入"}</span>
                  <strong style="margin-left:6px;">${esc(f.original_name)}</strong>
                  <span class="muted" style="font-size:12px;margin-left:6px;">${fmtBytes(f.size_bytes)}</span>
                </div>
                <a class="btn btn-sm" href="${esc(f.download_url)}" target="_blank">签名下载</a>
              </div>
            `).join("")}
          ` : ""}
        </div>

        <div class="card">
          <h3 class="card-title mb-12">状态时间线</h3>
          <div class="timeline">
            ${events.map(ev => `
              <div class="timeline-item">
                <div style="font-weight:600;font-size:13px;">${esc(ev.event_type)}</div>
                <div class="subtext" style="font-size:12.5px;">${esc(ev.detail)}</div>
                <div class="timeline-time">${fmtTime(ev.created_at)}</div>
              </div>
            `).join("")}
          </div>
        </div>
      </div>
    `;
  }

  function renderOnboarding() {
    const mcpURL = `${currentOrigin()}/mcp`;
    const harkPrompt = `Connect the Hark Pool remote MCP server at ${mcpURL} over Streamable HTTP. Open Hark's secure API-key form so I can provide my commander API key as a Bearer token. Then call the pool_status tool to confirm the connection.`;

    return `
      <div class="card">
        <div class="card-header">
          <h2 class="card-title">添加 Hark 账号</h2>
          <div class="seg-tabs">
            <button class="seg-tab ${state.onboardMode === "cookie" ? "active" : ""}" data-onboard-mode="cookie">Session Cookie 导入（推荐）</button>
            <button class="seg-tab ${state.onboardMode === "otp" ? "active" : ""}" data-onboard-mode="otp">邮箱 OTP 登录</button>
          </div>
        </div>

        ${state.onboardMode === "cookie" ? `
          <p class="subtext" style="margin-top:0;font-size:13px;">
            浏览器登录 <strong>app.hark.com</strong> → DevTools → Application → Cookies → 复制 <code>__Secure-hark.session_token</code>（或整段 Cookie 头）。导入后立即校验 session、拉取额度并同步项目列表。
          </p>
          <form id="cookie-import-form">
            <div class="form-row">
              <div class="form-group">
                <label>账号别名</label>
                <input type="text" id="imp-alias" required placeholder="例如 gmail / qq / github" />
              </div>
              <div class="form-group">
                <label>角色</label>
                <select id="imp-role">
                  <option value="worker">Worker（接活执行）</option>
                  <option value="commander">指挥官（主号，也可接活）</option>
                </select>
              </div>
            </div>
            <div class="form-group">
              <label>擅长标签（点击快速勾选，或自定义）</label>
              <div class="flex-gap mb-12" id="imp-tag-chips">
                ${PRESET_TAGS.map(t => `<span class="chip" data-chip-tag="${t}">${t}</span>`).join("")}
              </div>
              <input type="text" id="imp-spec" placeholder="已选标签自动填入，可逗号补充" />
            </div>
            <div class="form-group">
              <label>__Secure-hark.session_token 或完整 Cookie 字符串</label>
              <textarea id="imp-cookie" required placeholder="粘贴 session_token..."></textarea>
            </div>
            <button type="submit" class="btn btn-primary">验证并接入账号</button>
          </form>
        ` : `
          <p class="subtext" style="margin-top:0;font-size:13px;">
            走 Hark 官方邮箱一次性验证码流程；若上游触发 Cloudflare Turnstile，请填入浏览器获取的 token 或切回 Cookie 导入。
          </p>
          <form id="otp-req-form">
            <div class="form-row">
              <div class="form-group">
                <label>Hark 账号邮箱</label>
                <input type="email" id="otp-email" required value="${esc(state.otpEmail)}" placeholder="you@example.com" />
              </div>
              <div class="form-group">
                <label>Turnstile Token（可选）</label>
                <input type="text" id="otp-captcha" placeholder="仅当提示 CAPTCHA_REQUIRED 时填写" />
              </div>
            </div>
            <button type="submit" class="btn">1. 发送邮箱验证码</button>
          </form>
          <hr style="border:none;border-top:1px solid var(--border);margin:18px 0;" />
          <form id="otp-verify-form">
            <div class="form-row">
              <div class="form-group">
                <label>账号别名</label>
                <input type="text" id="otp-alias" required placeholder="例如 qq" />
              </div>
              <div class="form-group">
                <label>角色</label>
                <select id="otp-role">
                  <option value="worker">Worker</option>
                  <option value="commander">指挥官</option>
                </select>
              </div>
              <div class="form-group">
                <label>6 位验证码</label>
                <input type="text" id="otp-code" required placeholder="输入邮件收到的 OTP" />
              </div>
            </div>
            <div class="form-group">
              <label>擅长标签（逗号分隔）</label>
              <input type="text" id="otp-spec" placeholder="research, writing" />
            </div>
            <button type="submit" class="btn btn-primary">2. 验证并接入</button>
          </form>
        `}
      </div>

      <div class="card">
        <div class="card-header">
          <h2 class="card-title">主 Hark 连接远程 MCP 话术</h2>
          <button class="btn btn-sm" id="btn-copy-mcp-prompt">复制话术</button>
        </div>
        <p class="subtext" style="margin-top:0;font-size:13px;">
          先到「API Keys」生成 <code>commander</code> 密钥，在主 Hark 聊天中发送以下消息即可通过安全表单绑定 Bearer Key：
        </p>
        <div class="code-box" id="mcp-prompt-box">${esc(harkPrompt)}</div>
      </div>
    `;
  }

  function renderKeys() {
    const accName = (id) => {
      if (!id) return "不限";
      const found = state.accounts.find(a => a.id === id);
      return found ? found.alias : id;
    };
    return `
      ${state.lastCreatedKey ? `
        <div class="banner banner-ok">
          <div class="flex-between">
            <strong>新 API Key 已生成（仅显示这一次，请立即保存）</strong>
            <button class="btn btn-sm" id="btn-copy-new-key">复制密钥</button>
          </div>
          <div class="code-box mt-8" id="new-key-value">${esc(state.lastCreatedKey.plaintext)}</div>
          <div class="subtext mt-8" style="font-size:12px;">
            Scope: <code>${esc(state.lastCreatedKey.key.scope)}</code> · MCP: <code>${esc(currentOrigin())}/mcp</code> · REST: <code>${esc(currentOrigin())}/api</code>
          </div>
        </div>
      ` : ""}

      <div class="card">
        <h2 class="card-title mb-12">生成新 Key</h2>
        <form id="create-key-form">
          <div class="form-row">
            <div class="form-group">
              <label>名称</label>
              <input type="text" id="key-name" required placeholder="例如：主 Hark 指挥官 / 本地 Agent" />
            </div>
            <div class="form-group">
              <label>权限范围 (Scope)</label>
              <select id="key-scope">
                <option value="commander">commander — 主 Hark MCP（派活 / 查结果 / 建项目）</option>
                <option value="local">local — 本地 Agent（含 MCP + REST + 文件上传）</option>
                <option value="worker_submit">worker_submit — Worker 专用（仅 submit_result）</option>
              </select>
            </div>
            <div class="form-group" id="key-bound-wrap" style="display:none;">
              <label>绑定 Worker 账号（可选）</label>
              <select id="key-bound">
                <option value="">不限定账号</option>
                ${state.accounts.map(a => `<option value="${esc(a.id)}">${esc(a.alias)} (${esc(a.email || a.id)})</option>`).join("")}
              </select>
            </div>
          </div>
          <button type="submit" class="btn btn-primary">生成 API Key</button>
        </form>
      </div>

      <div class="card">
        <h2 class="card-title mb-12">密钥列表</h2>
        <div class="table-wrap">
          <table>
            <thead>
              <tr><th>名称</th><th>前缀</th><th>Scope</th><th>绑定账号</th><th>最后使用</th><th>状态</th><th>操作</th></tr>
            </thead>
            <tbody>
              ${state.keys.length === 0 ? `<tr><td colspan="7" class="muted" style="text-align:center;padding:24px;">暂无密钥</td></tr>` :
                state.keys.map(k => `
                  <tr>
                    <td style="font-weight:600;">${esc(k.name)}</td>
                    <td class="mono">${esc(k.prefix)}...</td>
                    <td><span class="badge badge-neutral">${esc(k.scope)}</span></td>
                    <td>${esc(accName(k.bound_account_id))}</td>
                    <td class="muted">${fmtTime(k.last_used_at)}</td>
                    <td>${k.revoked ? `<span class="badge badge-err">已吊销</span>` : `<span class="badge badge-ok">生效中</span>`}</td>
                    <td>${k.revoked ? "—" : `<button class="btn btn-danger btn-sm" data-revoke-key="${esc(k.id)}" data-key-name="${esc(k.name)}">吊销</button>`}</td>
                  </tr>
                `).join("")}
            </tbody>
          </table>
        </div>
      </div>
    `;
  }

  function renderSettings() {
    const s = state.settings;
    if (!s) return `<div class="card muted">加载中...</div>`;
    return `
      <div class="card">
        <h2 class="card-title mb-12">运行参数（保存即时生效，存 SQLite）</h2>
        <form id="settings-form">
          <div class="form-row">
            <div class="form-group">
              <label>公网访问域名</label>
              <input type="text" id="set-public-url" value="${esc(s.public_base_url)}" placeholder="https://pool.example.com" />
            </div>
            <div class="form-group">
              <label>Hark 上游地址</label>
              <input type="text" id="set-hark-url" value="${esc(s.hark_base_url)}" />
            </div>
            <div class="form-group">
              <label>时区 (IANA)</label>
              <input type="text" id="set-tz" value="${esc(s.timezone)}" />
            </div>
          </div>
          <div class="form-row">
            <div class="form-group">
              <label>账号级并发上限（默认 1）</label>
              <input type="number" min="1" max="10" id="set-conc" value="${s.account_concurrency}" />
            </div>
            <div class="form-group">
              <label>单任务超时（秒，默认 1800）</label>
              <input type="number" min="30" id="set-timeout" value="${s.task_timeout_seconds}" />
            </div>
            <div class="form-group">
              <label>失败最大重试次数</label>
              <input type="number" min="0" max="10" id="set-retries" value="${s.max_task_retries}" />
            </div>
          </div>
          <div class="form-row">
            <div class="form-group">
              <label>额度闸门：日剩余最低 %</label>
              <input type="number" min="0" max="100" id="set-min-daily" value="${s.quota_min_daily_pct}" />
            </div>
            <div class="form-group">
              <label>额度闸门：月剩余最低 %</label>
              <input type="number" min="0" max="100" id="set-min-monthly" value="${s.quota_min_monthly_pct}" />
            </div>
            <div class="form-group">
              <label>签名下载链接有效期（分钟）</label>
              <input type="number" min="5" id="set-file-ttl" value="${s.file_url_ttl_minutes}" />
            </div>
          </div>
          <div class="form-row">
            <div class="form-group">
              <label>保活 + 刷新额度间隔（分钟）</label>
              <input type="number" min="5" id="set-keepalive" value="${s.keepalive_interval_minutes}" />
            </div>
            <div class="form-group">
              <label>项目列表自动同步间隔（分钟）</label>
              <input type="number" min="1" id="set-sync" value="${s.sync_interval_minutes}" />
            </div>
            <div class="form-group">
              <label>结果轮询间隔（最小 / 最大秒）</label>
              <div class="flex-gap">
                <input type="number" min="1" id="set-poll-min" value="${s.poll_min_seconds}" style="width:48%;" />
                <input type="number" min="1" id="set-poll-max" value="${s.poll_max_seconds}" style="width:48%;" />
              </div>
            </div>
          </div>
          <button type="submit" class="btn btn-primary">保存设置</button>
        </form>
      </div>

      <div class="card">
        <h2 class="card-title mb-12">修改管理员密码</h2>
        <form id="pw-form" style="max-width:400px;">
          <div class="form-group">
            <label>当前密码</label>
            <input type="password" id="pw-curr" required />
          </div>
          <div class="form-group">
            <label>新密码（至少 8 位）</label>
            <input type="password" id="pw-new" required minlength="8" />
          </div>
          <button type="submit" class="btn btn-primary">更新密码</button>
        </form>
      </div>
    `;
  }

  // =========================================================================
  // Modals (Zero window.prompt / window.confirm)
  // =========================================================================
  function openModal(html, onBind) {
    state.modalOpen = true;
    $("#modal-root").innerHTML = `<div class="modal-backdrop" id="modal-bg"><div class="modal-card">${html}</div></div>`;
    $("#modal-bg").onclick = (e) => { if (e.target.id === "modal-bg") closeModal(); };
    const closeBtn = $("#modal-close");
    if (closeBtn) closeBtn.onclick = closeModal;
    const cancelBtn = $("#modal-cancel");
    if (cancelBtn) cancelBtn.onclick = closeModal;
    if (onBind) onBind();
  }

  function closeModal() {
    state.modalOpen = false;
    $("#modal-root").innerHTML = "";
  }

  function confirmModal(title, message, confirmLabel, danger, onConfirm) {
    openModal(`
      <div class="card-header">
        <h3 class="card-title">${esc(title)}</h3>
        <button class="btn btn-ghost btn-sm" id="modal-close">✕</button>
      </div>
      <p class="subtext" style="margin:0 0 18px;">${esc(message)}</p>
      <div class="flex-gap" style="justify-content:flex-end;">
        <button class="btn" id="modal-cancel">取消</button>
        <button class="btn ${danger ? "btn-danger" : "btn-primary"}" id="modal-confirm">${esc(confirmLabel)}</button>
      </div>
    `, () => {
      $("#modal-confirm").onclick = async () => {
        $("#modal-confirm").disabled = true;
        try {
          await onConfirm();
          closeModal();
        } catch (err) {
          toast(err.message, "err");
          $("#modal-confirm").disabled = false;
        }
      };
    });
  }

  async function openDispatchModal(preset = {}) {
    if (state.accounts.length === 0) await refreshSidebarAccounts();
    let uploadedFileIds = [];

    openModal(`
      <div class="card-header">
        <h3 class="card-title">派发新任务</h3>
        <button class="btn btn-ghost btn-sm" id="modal-close">✕</button>
      </div>
      <form id="dispatch-form">
        <div class="form-group">
          <label>任务标题</label>
          <input type="text" id="d-title" required placeholder="例如：2026 AI 编程工具竞品调研" />
        </div>
        <div class="form-group">
          <label>任务简报 (Brief)</label>
          <textarea id="d-brief" required placeholder="清晰描述目标、背景与期望输出格式..."></textarea>
        </div>
        <div class="form-row">
          <div class="form-group">
            <label>指定账号（可选）</label>
            <select id="d-account">
              <option value="">自动路由（推荐）</option>
              ${state.accounts.map(a => `<option value="${esc(a.alias)}" data-acc-id="${esc(a.id)}" ${preset.account === a.alias ? "selected" : ""}>${esc(a.alias)} (${a.role === "commander" ? "指挥官" : "Worker"})</option>`).join("")}
            </select>
          </div>
          <div class="form-group">
            <label>指定项目（可选）</label>
            <select id="d-project">
              <option value="">自动挑空闲项目</option>
            </select>
          </div>
        </div>
        <div class="form-row">
          <div class="form-group">
            <label>角色路由标签</label>
            <input type="text" id="d-role" placeholder="research / writing / code / image" />
          </div>
          <div class="form-group">
            <label>优先级</label>
            <input type="number" id="d-priority" value="0" />
          </div>
        </div>
        <div class="form-group">
          <label>附带文件（可选，将自动上传给目标 Hark 会话）</label>
          <input type="file" id="d-file" />
          <div id="d-file-list" class="muted mt-8" style="font-size:12px;"></div>
        </div>
        <div class="flex-gap mt-12" style="justify-content:flex-end;">
          <button type="button" class="btn" id="modal-cancel">取消</button>
          <button type="submit" class="btn btn-primary" id="d-submit">提交派发</button>
        </div>
      </form>
    `, () => {
      const accSelect = $("#d-account");
      const prjSelect = $("#d-project");

      async function loadProjectsForAccount(alias) {
        prjSelect.innerHTML = `<option value="">自动挑空闲项目</option>`;
        if (!alias) return;
        const acc = state.accounts.find(a => a.alias === alias);
        if (!acc) return;
        try {
          const detail = await api(`/panel/api/accounts/${encodeURIComponent(acc.id)}`);
          const projs = (detail.projects || []).filter(p => p.kind !== "main" && !p.archived);
          prjSelect.innerHTML = `<option value="">自动挑空闲项目</option>` + projs.map(p =>
            `<option value="${esc(p.id)}" ${preset.project === p.id ? "selected" : ""}>${esc(p.title)}${p.busy_task_id ? " [忙碌]" : ""}</option>`
          ).join("");
        } catch {}
      }
      accSelect.onchange = () => loadProjectsForAccount(accSelect.value);
      if (preset.account) loadProjectsForAccount(preset.account);

      $("#d-file").onchange = async (e) => {
        const file = e.target.files?.[0];
        if (!file) return;
        const fd = new FormData();
        fd.append("file", file);
        try {
          const rec = await api("/api/files", { method: "POST", body: fd });
          uploadedFileIds.push(rec.id);
          $("#d-file-list").innerHTML = `已上传 ${uploadedFileIds.length} 个附件（${esc(rec.original_name)}）`;
          toast("附件已上传");
        } catch (err) {
          toast("附件上传失败：" + err.message, "err");
        }
      };

      $("#dispatch-form").onsubmit = async (e) => {
        e.preventDefault();
        $("#d-submit").disabled = true;
        try {
          const res = await api("/panel/api/tasks", {
            method: "POST",
            body: {
              title: $("#d-title").value.trim(),
              brief: $("#d-brief").value.trim(),
              account: accSelect.value,
              project: prjSelect.value,
              role: $("#d-role").value.trim(),
              priority: parseInt($("#d-priority").value || "0", 10),
              file_ids: uploadedFileIds,
            },
          });
          closeModal();
          toast("任务已派发：" + res.task.id);
          navigate("task", res.task.id);
        } catch (err) {
          toast(err.message, "err");
          $("#d-submit").disabled = false;
        }
      };
    });
  }

  function openTagsModal(projectId, projectTitle, currentTagsCsv) {
    const selected = new Set(currentTagsCsv.split(",").map(s => s.trim().toLowerCase()).filter(Boolean));
    openModal(`
      <div class="card-header">
        <h3 class="card-title">编辑角色标签 · ${esc(projectTitle)}</h3>
        <button class="btn btn-ghost btn-sm" id="modal-close">✕</button>
      </div>
      <p class="subtext" style="margin:0 0 12px;font-size:13px;">点击勾选常用角色标签，用于自动路由派活：</p>
      <div class="flex-gap mb-12" id="tag-chip-list">
        ${PRESET_TAGS.map(t => `<span class="chip ${selected.has(t) ? "selected" : ""}" data-m-tag="${t}">${t}</span>`).join("")}
      </div>
      <div class="form-group">
        <label>标签列表（逗号分隔，可自定义）</label>
        <input type="text" id="m-tags-input" value="${esc([...selected].join(", "))}" placeholder="research, writing" />
      </div>
      <div class="flex-gap" style="justify-content:flex-end;">
        <button class="btn" id="modal-cancel">取消</button>
        <button class="btn btn-primary" id="m-tags-save">保存标签</button>
      </div>
    `, () => {
      const inp = $("#m-tags-input");
      document.querySelectorAll("[data-m-tag]").forEach(ch => {
        ch.onclick = () => {
          const t = ch.dataset.mTag;
          const set = new Set(inp.value.split(",").map(s => s.trim().toLowerCase()).filter(Boolean));
          if (set.has(t)) { set.delete(t); ch.classList.remove("selected"); }
          else { set.add(t); ch.classList.add("selected"); }
          inp.value = [...set].join(", ");
        };
      });
      $("#m-tags-save").onclick = async () => {
        const tags = inp.value.split(",").map(s => s.trim()).filter(Boolean);
        try {
          await api(`/panel/api/projects/${encodeURIComponent(projectId)}/tags`, {
            method: "PATCH",
            body: { role_tags: tags },
          });
          closeModal();
          toast("标签已更新");
          navigate(state.view, state.viewId);
        } catch (err) {
          toast(err.message, "err");
        }
      };
    });
  }

  function openReloginModal(accountId, alias) {
    openModal(`
      <div class="card-header">
        <h3 class="card-title">重新登录 · ${esc(alias)}</h3>
        <button class="btn btn-ghost btn-sm" id="modal-close">✕</button>
      </div>
      <p class="subtext" style="margin:0 0 12px;font-size:13px;">粘贴新的 <code>__Secure-hark.session_token</code> 或完整 Cookie 头，保存后立即恢复健康状态并同步项目。</p>
      <form id="relogin-form">
        <div class="form-group">
          <label>新 Session Cookie</label>
          <textarea id="relogin-cookie" required placeholder="粘贴新的 session_token..."></textarea>
        </div>
        <div class="flex-gap" style="justify-content:flex-end;">
          <button type="button" class="btn" id="modal-cancel">取消</button>
          <button type="submit" class="btn btn-primary" id="relogin-submit">更新并验证</button>
        </div>
      </form>
    `, () => {
      $("#relogin-form").onsubmit = async (e) => {
        e.preventDefault();
        $("#relogin-submit").disabled = true;
        try {
          await api(`/panel/api/accounts/${encodeURIComponent(accountId)}/relogin-cookie`, {
            method: "POST",
            body: { cookie: $("#relogin-cookie").value.trim() },
          });
          closeModal();
          toast("Cookie 已更新并验证通过");
          navigate(state.view, state.viewId);
        } catch (err) {
          toast(err.message, "err");
          $("#relogin-submit").disabled = false;
        }
      };
    });
  }

  function openNewProjectModal(accountAlias) {
    openModal(`
      <div class="card-header">
        <h3 class="card-title">在 ${esc(accountAlias)} 新建项目</h3>
        <button class="btn btn-ghost btn-sm" id="modal-close">✕</button>
      </div>
      <p class="subtext" style="margin:0 0 14px;font-size:13px;">
        将向主聊天发送创建指令（自动追加 4 位随机后缀）并轮询项目列表 diff 锁定新项目 ID，约需 15–45 秒。
      </p>
      <form id="new-proj-form">
        <div class="form-group">
          <label>项目名称</label>
          <input type="text" id="np-name" required placeholder="例如：行业调研" />
        </div>
        <div class="form-group">
          <label>角色标签</label>
          <div class="flex-gap mb-12">
            ${PRESET_TAGS.map(t => `<span class="chip" data-np-tag="${t}">${t}</span>`).join("")}
          </div>
          <input type="text" id="np-tags" placeholder="逗号分隔，例如 research, writing" />
        </div>
        <div class="flex-gap" style="justify-content:flex-end;">
          <button type="button" class="btn" id="modal-cancel">取消</button>
          <button type="submit" class="btn btn-primary" id="np-submit">开始创建</button>
        </div>
      </form>
    `, () => {
      const inp = $("#np-tags");
      document.querySelectorAll("[data-np-tag]").forEach(ch => {
        ch.onclick = () => {
          const t = ch.dataset.npTag;
          const set = new Set(inp.value.split(",").map(s => s.trim().toLowerCase()).filter(Boolean));
          if (set.has(t)) { set.delete(t); ch.classList.remove("selected"); }
          else { set.add(t); ch.classList.add("selected"); }
          inp.value = [...set].join(", ");
        };
      });
      $("#new-proj-form").onsubmit = async (e) => {
        e.preventDefault();
        const btn = $("#np-submit");
        btn.disabled = true;
        btn.textContent = "等待 Hark 创建...";
        try {
          const tags = inp.value.split(",").map(s => s.trim()).filter(Boolean);
          await api("/panel/api/projects", {
            method: "POST",
            body: { account: accountAlias, name: $("#np-name").value.trim(), role_tags: tags },
          });
          closeModal();
          toast("新项目创建成功");
          navigate("account", state.viewId);
        } catch (err) {
          btn.disabled = false;
          btn.textContent = "开始创建";
          toast(err.message, "err");
        }
      };
    });
  }

  function openRotateModal(project) {
    openModal(`
      <div class="card-header">
        <h3 class="card-title">上下文摘要轮换</h3>
        <button class="btn btn-ghost btn-sm" id="modal-close">✕</button>
      </div>
      <p class="subtext" style="margin:0 0 14px;font-size:13px;">
        在同一账号创建一个新项目、继承当前角色标签并注入最近会话摘要，解决单项目上下文过长问题。
      </p>
      <form id="rotate-form">
        <div class="form-group">
          <label>新项目名称</label>
          <input type="text" id="rot-name" required value="${esc(project.title)}" />
        </div>
        <div class="form-group">
          <label style="display:flex;align-items:center;gap:8px;cursor:pointer;">
            <input type="checkbox" id="rot-archive" checked style="width:auto;" />
            轮换完成后自动归档旧项目
          </label>
        </div>
        <div class="flex-gap" style="justify-content:flex-end;">
          <button type="button" class="btn" id="modal-cancel">取消</button>
          <button type="submit" class="btn btn-primary" id="rot-submit">执行轮换</button>
        </div>
      </form>
    `, () => {
      $("#rotate-form").onsubmit = async (e) => {
        e.preventDefault();
        const btn = $("#rot-submit");
        btn.disabled = true;
        btn.textContent = "创建并交接上下文...";
        try {
          const res = await api(`/panel/api/projects/${encodeURIComponent(project.id)}/rotate`, {
            method: "POST",
            body: { new_name: $("#rot-name").value.trim(), archive_old: $("#rot-archive").checked },
          });
          closeModal();
          toast("轮换完成：" + res.project.title);
          navigate("project", res.project.id);
        } catch (err) {
          btn.disabled = false;
          btn.textContent = "执行轮换";
          toast(err.message, "err");
        }
      };
    });
  }

  // =========================================================================
  // Render & Event Binding
  // =========================================================================
  function render() {
    const root = $("#app");
    if (!state.initialized) {
      root.innerHTML = renderSetup();
      $("#setup-form").onsubmit = async (e) => {
        e.preventDefault();
        const pw = $("#setup-pw").value;
        if (pw !== $("#setup-pw2").value) { toast("两次密码不一致", "err"); return; }
        try {
          await api("/panel/api/setup", {
            method: "POST",
            body: { password: pw, public_base_url: $("#setup-url").value.trim() },
          });
          state.initialized = true;
          state.authenticated = true;
          startAutoPoll();
          toast("初始化完成");
          navigate("overview");
        } catch (err) { toast(err.message, "err"); }
      };
      return;
    }

    if (!state.authenticated) {
      root.innerHTML = renderLogin();
      $("#login-form").onsubmit = async (e) => {
        e.preventDefault();
        try {
          await api("/panel/api/login", { method: "POST", body: { password: $("#login-pw").value } });
          state.authenticated = true;
          startAutoPoll();
          navigate("overview");
        } catch (err) { toast(err.message, "err"); }
      };
      return;
    }

    const [title, sub] = pageMeta();
    let bodyHtml = "";
    if (state.view === "overview") bodyHtml = renderOverview();
    else if (state.view === "tasks") bodyHtml = renderTasksPage();
    else if (state.view === "account") bodyHtml = renderAccountDetail();
    else if (state.view === "project") bodyHtml = renderProjectDetail();
    else if (state.view === "task") bodyHtml = renderTaskDetail();
    else if (state.view === "onboarding") bodyHtml = renderOnboarding();
    else if (state.view === "keys") bodyHtml = renderKeys();
    else if (state.view === "settings") bodyHtml = renderSettings();

    root.innerHTML = `
      <div class="shell">
        ${renderSidebar()}
        <div class="workspace">
          <header class="topbar">
            <div>
              <h1 class="page-title">${esc(title)}</h1>
              ${sub ? `<div class="page-sub">${esc(sub)}</div>` : ""}
            </div>
            <div class="flex-gap">
              <button class="btn btn-sm" id="btn-refresh">刷新</button>
            </div>
          </header>
          <main class="content">${bodyHtml}</main>
        </div>
      </div>
    `;
    bindEvents();
  }

  function bindEvents() {
    document.querySelectorAll("[data-nav]").forEach(el => {
      el.onclick = () => navigate(el.dataset.nav);
    });
    document.querySelectorAll("[data-open-account]").forEach(el => {
      el.onclick = (e) => {
        if (e.target.closest("button") && el.tagName !== "BUTTON") return;
        navigate("account", el.dataset.openAccount);
      };
    });
    document.querySelectorAll("[data-open-project]").forEach(el => {
      el.onclick = (e) => {
        if (e.target.closest("button")) return;
        e.preventDefault();
        navigate("project", el.dataset.openProject);
      };
    });
    document.querySelectorAll("[data-open-task]").forEach(el => {
      el.onclick = () => navigate("task", el.dataset.openTask);
    });

    if ($("#btn-logout")) $("#btn-logout").onclick = async () => {
      await api("/panel/api/logout", { method: "POST" });
      state.authenticated = false;
      stopAutoPoll();
      render();
    };
    if ($("#btn-refresh")) $("#btn-refresh").onclick = () => navigate(state.view, state.viewId);
    if ($("#btn-open-dispatch")) $("#btn-open-dispatch").onclick = () => openDispatchModal();
    if ($("#btn-open-dispatch-2")) $("#btn-open-dispatch-2").onclick = () => openDispatchModal();

    // Task status filter tabs
    document.querySelectorAll("[data-task-filter]").forEach(btn => {
      btn.onclick = () => {
        state.taskFilter = btn.dataset.taskFilter;
        navigate("tasks");
      };
    });

    // Quick dispatch into project
    document.querySelectorAll("[data-dispatch-project]").forEach(btn => {
      btn.onclick = (e) => {
        e.stopPropagation();
        openDispatchModal({ account: btn.dataset.dispatchAcc, project: btn.dataset.dispatchProject });
      };
    });

    // Quick relogin modal
    document.querySelectorAll("[data-quick-relogin]").forEach(btn => {
      btn.onclick = (e) => {
        e.stopPropagation();
        openReloginModal(btn.dataset.quickRelogin, btn.dataset.alias);
      };
    });

    // Sync / Keepalive buttons
    document.querySelectorAll("[data-acc-sync]").forEach(btn => {
      btn.onclick = async (e) => {
        e.stopPropagation();
        btn.disabled = true;
        try {
          const r = await api(`/panel/api/accounts/${encodeURIComponent(btn.dataset.accSync)}/sync`, { method: "POST" });
          toast(`同步完成：${r.synced_count} 个项目（新增 ${r.new_count}，归档 ${r.archived_count}）`);
          navigate(state.view, state.viewId);
        } catch (err) { toast(err.message, "err"); btn.disabled = false; }
      };
    });
    document.querySelectorAll("[data-acc-keepalive]").forEach(btn => {
      btn.onclick = async (e) => {
        e.stopPropagation();
        btn.disabled = true;
        try {
          await api(`/panel/api/accounts/${encodeURIComponent(btn.dataset.accKeepalive)}/keepalive`, { method: "POST" });
          toast("保活及额度已刷新");
          navigate(state.view, state.viewId);
        } catch (err) { toast(err.message, "err"); btn.disabled = false; }
      };
    });

    // Edit project tags modal
    document.querySelectorAll("[data-edit-tags]").forEach(btn => {
      btn.onclick = (e) => {
        e.stopPropagation();
        openTagsModal(btn.dataset.editTags, btn.dataset.title || "", btn.dataset.currentTags || "");
      };
    });

    // Account detail
    if ($("#btn-new-project")) {
      $("#btn-new-project").onclick = () => openNewProjectModal(state.accountDetail.account.alias);
    }
    if ($("#btn-toggle-enable")) {
      $("#btn-toggle-enable").onclick = async () => {
        const a = state.accountDetail.account;
        try {
          await api(`/panel/api/accounts/${encodeURIComponent(a.id)}`, { method: "PATCH", body: { enabled: !a.enabled } });
          toast(a.enabled ? "已暂停该账号接活" : "已恢复接活");
          navigate("account", state.viewId);
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#btn-delete-acc")) {
      $("#btn-delete-acc").onclick = () => {
        const a = state.accountDetail.account;
        confirmModal("删除账号", `确认删除「${a.alias}」及其本地项目记录？此操作不会删除 Hark 云端数据。`, "确认删除", true, async () => {
          await api(`/panel/api/accounts/${encodeURIComponent(a.id)}`, { method: "DELETE" });
          toast("账号已删除");
          navigate("overview");
        });
      };
    }

    // Project detail
    if ($("#btn-refresh-history")) $("#btn-refresh-history").onclick = () => navigate("project", state.viewId);
    if ($("#manual-msg-form")) {
      $("#manual-msg-form").onsubmit = async (e) => {
        e.preventDefault();
        const inp = $("#manual-msg-input");
        if (!inp.value.trim()) return;
        try {
          await api(`/panel/api/projects/${encodeURIComponent(state.viewId)}/message`, { method: "POST", body: { message: inp.value.trim() } });
          inp.value = "";
          toast("消息已发送");
          setTimeout(() => navigate("project", state.viewId), 1200);
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#btn-archive-project")) {
      $("#btn-archive-project").onclick = async () => {
        const p = state.projectDetail.project;
        try {
          await api(`/panel/api/projects/${encodeURIComponent(p.id)}/archive`, { method: "POST", body: { archived: !p.archived } });
          toast(p.archived ? "已取消归档" : "项目已归档");
          navigate("project", p.id);
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#btn-rotate-project")) {
      $("#btn-rotate-project").onclick = () => openRotateModal(state.projectDetail.project);
    }

    // Task detail
    if ($("#clarify-form")) {
      $("#clarify-form").onsubmit = async (e) => {
        e.preventDefault();
        try {
          await api(`/panel/api/tasks/${encodeURIComponent(state.viewId)}/reply`, { method: "POST", body: { message: $("#clarify-input").value.trim() } });
          toast("已回复，Worker 继续执行");
          navigate("task", state.viewId);
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#btn-cancel-task")) {
      $("#btn-cancel-task").onclick = () => confirmModal("取消任务", "确认取消当前任务并释放目标项目锁？", "确认取消", true, async () => {
        await api(`/panel/api/tasks/${encodeURIComponent(state.viewId)}/cancel`, { method: "POST" });
        toast("任务已取消");
        navigate("task", state.viewId);
      });
    }
    if ($("#btn-retry-task")) {
      $("#btn-retry-task").onclick = async () => {
        try {
          await api(`/panel/api/tasks/${encodeURIComponent(state.viewId)}/retry`, { method: "POST" });
          toast("任务已重新入队");
          navigate("task", state.viewId);
        } catch (err) { toast(err.message, "err"); }
      };
    }

    // Onboarding
    document.querySelectorAll("[data-onboard-mode]").forEach(btn => {
      btn.onclick = () => { state.onboardMode = btn.dataset.onboardMode; render(); };
    });
    document.querySelectorAll("[data-chip-tag]").forEach(ch => {
      ch.onclick = () => {
        const inp = $("#imp-spec");
        const t = ch.dataset.chipTag;
        const set = new Set(inp.value.split(",").map(s => s.trim().toLowerCase()).filter(Boolean));
        if (set.has(t)) { set.delete(t); ch.classList.remove("selected"); }
        else { set.add(t); ch.classList.add("selected"); }
        inp.value = [...set].join(", ");
      };
    });
    if ($("#cookie-import-form")) {
      $("#cookie-import-form").onsubmit = async (e) => {
        e.preventDefault();
        try {
          const spec = $("#imp-spec").value.split(",").map(s => s.trim()).filter(Boolean);
          const res = await api("/panel/api/accounts/cookie", {
            method: "POST",
            body: {
              alias: $("#imp-alias").value.trim(),
              role: $("#imp-role").value,
              specialty: spec,
              cookie: $("#imp-cookie").value.trim(),
            },
          });
          if (res.warning) toast("已保存但验证失败：" + res.warning, "err");
          else toast("账号接入并同步成功");
          navigate("account", res.account.id);
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#otp-req-form")) {
      $("#otp-req-form").onsubmit = async (e) => {
        e.preventDefault();
        state.otpEmail = $("#otp-email").value.trim();
        try {
          await api("/panel/api/accounts/otp/request", {
            method: "POST",
            body: { email: state.otpEmail, captcha_token: $("#otp-captcha").value.trim() },
          });
          toast("验证码已发送至 " + state.otpEmail);
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#otp-verify-form")) {
      $("#otp-verify-form").onsubmit = async (e) => {
        e.preventDefault();
        try {
          const spec = $("#otp-spec").value.split(",").map(s => s.trim()).filter(Boolean);
          const res = await api("/panel/api/accounts/otp/verify", {
            method: "POST",
            body: {
              email: $("#otp-email").value.trim(),
              otp: $("#otp-code").value.trim(),
              alias: $("#otp-alias").value.trim(),
              role: $("#otp-role").value,
              specialty: spec,
            },
          });
          toast("OTP 登录成功");
          navigate("account", res.account.id);
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#btn-copy-mcp-prompt")) {
      $("#btn-copy-mcp-prompt").onclick = () => {
        navigator.clipboard?.writeText($("#mcp-prompt-box").textContent);
        toast("已复制接入话术");
      };
    }

    // Keys
    if ($("#key-scope")) {
      $("#key-scope").onchange = () => {
        $("#key-bound-wrap").style.display = $("#key-scope").value === "worker_submit" ? "block" : "none";
      };
    }
    if ($("#create-key-form")) {
      $("#create-key-form").onsubmit = async (e) => {
        e.preventDefault();
        try {
          const res = await api("/panel/api/keys", {
            method: "POST",
            body: {
              name: $("#key-name").value.trim(),
              scope: $("#key-scope").value,
              bound_account_id: $("#key-scope").value === "worker_submit" ? $("#key-bound").value : "",
            },
          });
          state.lastCreatedKey = res;
          toast("API Key 已生成");
          navigate("keys");
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#btn-copy-new-key")) {
      $("#btn-copy-new-key").onclick = () => {
        navigator.clipboard?.writeText($("#new-key-value").textContent);
        toast("已复制 API Key");
      };
    }
    document.querySelectorAll("[data-revoke-key]").forEach(btn => {
      btn.onclick = () => confirmModal("吊销 API Key", `确认吊销密钥「${btn.dataset.keyName}」？吊销后立即失效。`, "确认吊销", true, async () => {
        await api(`/panel/api/keys/${encodeURIComponent(btn.dataset.revokeKey)}/revoke`, { method: "POST" });
        toast("API Key 已吊销");
        navigate("keys");
      });
    });

    // Settings
    if ($("#settings-form")) {
      $("#settings-form").onsubmit = async (e) => {
        e.preventDefault();
        try {
          state.settings = await api("/panel/api/settings", {
            method: "PUT",
            body: {
              public_base_url: $("#set-public-url").value.trim(),
              hark_base_url: $("#set-hark-url").value.trim(),
              timezone: $("#set-tz").value.trim(),
              account_concurrency: parseInt($("#set-conc").value, 10),
              task_timeout_seconds: parseInt($("#set-timeout").value, 10),
              max_task_retries: parseInt($("#set-retries").value, 10),
              quota_min_daily_pct: parseInt($("#set-min-daily").value, 10),
              quota_min_monthly_pct: parseInt($("#set-min-monthly").value, 10),
              file_url_ttl_minutes: parseInt($("#set-file-ttl").value, 10),
              keepalive_interval_minutes: parseInt($("#set-keepalive").value, 10),
              sync_interval_minutes: parseInt($("#set-sync").value, 10),
              poll_min_seconds: parseInt($("#set-poll-min").value, 10),
              poll_max_seconds: parseInt($("#set-poll-max").value, 10),
              project_rotate_msg_threshold: state.settings.project_rotate_msg_threshold || 80,
            },
          });
          state.publicBaseUrl = state.settings.public_base_url || "";
          toast("设置已保存");
          render();
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#pw-form")) {
      $("#pw-form").onsubmit = async (e) => {
        e.preventDefault();
        try {
          await api("/panel/api/settings/password", {
            method: "POST",
            body: { current_password: $("#pw-curr").value, new_password: $("#pw-new").value },
          });
          $("#pw-curr").value = "";
          $("#pw-new").value = "";
          toast("管理员密码已更新");
        } catch (err) { toast(err.message, "err"); }
      };
    }
  }

  bootstrap();
})();
