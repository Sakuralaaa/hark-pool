(() => {
  const PERMISSIONS = [
    { id: "pool:read", label: "读取账号与项目", defaultOn: true },
    { id: "tasks:dispatch", label: "派发与管理任务", defaultOn: true },
    { id: "projects:create", label: "创建项目", defaultOn: true },
    { id: "files:upload", label: "上传附件", defaultOn: true },
  ];

  const ICONS = {
    grid: `<svg class="icon" viewBox="0 0 24 24"><rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/></svg>`,
    list: `<svg class="icon" viewBox="0 0 24 24"><path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/></svg>`,
    plus: `<svg class="icon" viewBox="0 0 24 24"><path d="M12 5v14M5 12h14"/></svg>`,
    key: `<svg class="icon" viewBox="0 0 24 24"><circle cx="7.5" cy="15.5" r="4.5"/><path d="m21 2-9.6 9.6M15.5 7.5 19 11"/></svg>`,
    sliders: `<svg class="icon" viewBox="0 0 24 24"><path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6"/></svg>`,
    globe: `<svg class="icon" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/></svg>`,
    refresh: `<svg class="icon" viewBox="0 0 24 24"><path d="M21 12a9 9 0 1 1-2.64-6.36L21 8"/><path d="M21 3v5h-5"/></svg>`,
    logout: `<svg class="icon" viewBox="0 0 24 24"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9"/></svg>`,
    menu: `<svg class="icon" viewBox="0 0 24 24"><path d="M4 7h16M4 12h16M4 17h16"/></svg>`,
    copy: `<svg class="icon" viewBox="0 0 24 24"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>`,
    close: `<svg class="icon" viewBox="0 0 24 24"><path d="M18 6 6 18M6 6l12 12"/></svg>`,
    back: `<svg class="icon" viewBox="0 0 24 24"><path d="m15 18-6-6 6-6"/></svg>`,
    arrowUp: `<svg class="icon" viewBox="0 0 24 24"><path d="M12 19V5M5 12l7-7 7 7"/></svg>`,
    file: `<svg class="icon" viewBox="0 0 24 24"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/></svg>`,
  };

  const state = {
    initialized: false,
    authenticated: false,
    publicBaseUrl: "",
    view: "overview",
    viewId: null,
    taskFilter: "",
    taskResultRaw: false,
    projectTab: "chat",
    accounts: [],
    overview: null,
    tasksList: [],
    accountDetail: null,
    accountEditTags: [],
    projectDetail: null,
    projectHistory: null,
    taskDetail: null,
    keys: [],
    lastCreatedKey: null,
    selectedPerms: new Set(PERMISSIONS.filter(p => p.defaultOn).map(p => p.id)),
    settings: null,
    onboardMode: "browser",
    browserStatus: null,
    batchCookieResult: null,
    overviewDigest: "",
    chatPollUntil: 0,
    otpEmail: "",
    modalOpen: false,
    drawerOpen: false,
  };

  let pollTimer = null;
  let browserPollTimer = null;
  let chatPollTimer = null;
  let copyStore = [];
  const $ = (sel, root = document) => root.querySelector(sel);

  async function copyText(text) {
    const val = String(text ?? "");
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(val);
        return true;
      }
    } catch {}
    const ta = document.createElement("textarea");
    ta.value = val;
    ta.setAttribute("readonly", "");
    ta.style.position = "fixed";
    ta.style.left = "-9999px";
    document.body.appendChild(ta);
    ta.select();
    let ok = false;
    try { ok = document.execCommand("copy"); } catch {}
    ta.remove();
    return ok;
  }

  function registerCopy(text) {
    const idx = copyStore.length;
    copyStore.push(String(text ?? ""));
    return idx;
  }

  function esc(str) {
    if (str === null || str === undefined) return "";
    return String(str)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  // =========================================================================
  // Safe, Zero-Dependency Markdown Renderer
  // =========================================================================
  function renderInlineMd(raw) {
    let s = esc(raw);
    const tokens = [];
    const stash = (html) => {
      const id = tokens.length;
      tokens.push(html);
      return `\x00TK${id}\x00`;
    };

    // 1. Inline code (protect contents from further formatting)
    s = s.replace(/`([^`\n]+)`/g, (_, code) => stash(`<code>${code}</code>`));

    // 2. Images ![alt](url)
    s = s.replace(/!\[([^\]]*)\]\((https?:\/\/[^\s)]+)\)/g, (_, alt, url) =>
      stash(`<img src="${url}" alt="${alt}" loading="lazy" />`)
    );

    // 3. Links [text](url)
    s = s.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, (_, text, url) =>
      stash(`<a href="${url}" target="_blank" rel="noopener noreferrer">${text}</a>`)
    );

    // 4. Bare URLs
    s = s.replace(/(^|[\s(（：:])(https?:\/\/[^\s<>()）\]'"，。；！？]+)/g, (_, pre, url) =>
      `${pre}${stash(`<a href="${url}" target="_blank" rel="noopener noreferrer">${url}</a>`)}`
    );

    // 5. Bold (**...** and __...__)
    s = s.replace(/\*\*([^\n]+?)\*\*/g, "<strong>$1</strong>");
    s = s.replace(/__([^\n]+?)__/g, "<strong>$1</strong>");

    // 6. Strikethrough (~~...~~)
    s = s.replace(/~~([^\n]+?)~~/g, "<del>$1</del>");

    // 7. Italic (*...*)
    s = s.replace(/(^|[\s(（\[「【])\*([^*\n]+?)\*(?=[\s).,。，；：!！?？\]」】]|$)/g, "$1<em>$2</em>");

    // Restore stashed HTML tokens
    s = s.replace(/\x00TK(\d+)\x00/g, (_, idx) => tokens[Number(idx)]);
    return s;
  }

  function renderMarkdown(md) {
    if (!md) return "";
    const text = String(md).replace(/\r\n/g, "\n").trim();
    if (!text) return "";

    // Extract fenced code blocks (including unclosed trailing fence while streaming)
    const codeBlocks = [];
    let withPlaceholders = text.replace(/```([a-zA-Z0-9_+-]*)[ \t]*\n([\s\S]*?)```/g, (_, lang, code) => {
      const idx = codeBlocks.length;
      codeBlocks.push({ lang: (lang || "code").trim(), code: code.replace(/\n$/, "") });
      return `\n\x00CB${idx}\x00\n`;
    });
    withPlaceholders = withPlaceholders.replace(/```([a-zA-Z0-9_+-]*)[ \t]*\n([\s\S]+)$/, (_, lang, code) => {
      const idx = codeBlocks.length;
      codeBlocks.push({ lang: (lang || "code").trim(), code: code.replace(/\n$/, "") });
      return `\n\x00CB${idx}\x00\n`;
    });

    const lines = withPlaceholders.split("\n");
    const out = [];
    let i = 0;

    const isTableSep = (line) => /^\s*\|?(\s*:?-{3,}:?\s*\|)+\s*:?-{3,}:?\s*\|?\s*$/.test(line);
    const splitTableRow = (line) => line.trim().replace(/^\|/, "").replace(/\|$/, "").split("|").map(c => c.trim());

    while (i < lines.length) {
      const line = lines[i];
      const trimmed = line.trim();

      if (!trimmed) { i++; continue; }

      // Code block placeholder
      const cbMatch = trimmed.match(/^\x00CB(\d+)\x00$/);
      if (cbMatch) {
        const cb = codeBlocks[Number(cbMatch[1])];
        const copyId = registerCopy(cb.code);
        out.push(
          `<div class="md-code-block">` +
            `<div class="md-code-head"><span>${esc(cb.lang)}</span><button type="button" class="md-code-copy" data-copy-id="${copyId}">复制</button></div>` +
            `<pre><code>${esc(cb.code)}</code></pre>` +
          `</div>`
        );
        i++;
        continue;
      }

      // Horizontal rule
      if (/^([-*_])\1{2,}\s*$/.test(trimmed)) {
        out.push("<hr />");
        i++;
        continue;
      }

      // Headings h1-h6
      const hMatch = trimmed.match(/^(#{1,6})\s+(.+)$/);
      if (hMatch) {
        const lvl = hMatch[1].length;
        out.push(`<h${lvl}>${renderInlineMd(hMatch[2].replace(/\s+#+$/, ""))}</h${lvl}>`);
        i++;
        continue;
      }

      // Blockquote
      if (/^>\s?/.test(trimmed)) {
        const bqLines = [];
        while (i < lines.length && /^>\s?/.test(lines[i].trim())) {
          bqLines.push(lines[i].trim().replace(/^>\s?/, ""));
          i++;
        }
        out.push(`<blockquote>${bqLines.map(l => l ? renderInlineMd(l) : "").join("<br />")}</blockquote>`);
        continue;
      }

      // Markdown Table
      if (trimmed.includes("|") && i + 1 < lines.length && isTableSep(lines[i + 1])) {
        const headers = splitTableRow(lines[i]);
        i += 2;
        const rows = [];
        while (i < lines.length && lines[i].trim().includes("|") && !/^\s*$/.test(lines[i])) {
          rows.push(splitTableRow(lines[i]));
          i++;
        }
        out.push(
          `<div class="md-table-wrap"><table><thead><tr>${headers.map(h => `<th>${renderInlineMd(h)}</th>`).join("")}</tr></thead>` +
          `<tbody>${rows.map(r => `<tr>${headers.map((_, ci) => `<td>${renderInlineMd(r[ci] || "")}</td>`).join("")}</tr>`).join("")}</tbody></table></div>`
        );
        continue;
      }

      // Lists (unordered, ordered, task checkboxes, nested indentation)
      if (/^(\s*)([-*+]|\d+\.)\s+/.test(line)) {
        const parseList = (startIdx) => {
          const firstMatch = lines[startIdx].match(/^(\s*)([-*+]|\d+\.)\s+(.*)$/);
          const baseIndent = firstMatch[1].length;
          const ordered = /^\d+\.$/.test(firstMatch[2]);
          const tag = ordered ? "ol" : "ul";
          const items = [];
          let j = startIdx;

          while (j < lines.length) {
            if (!lines[j].trim()) {
              // Allow a single blank line between list items of the same list
              if (j + 1 < lines.length && /^(\s*)([-*+]|\d+\.)\s+/.test(lines[j + 1])) {
                const nm = lines[j + 1].match(/^(\s*)([-*+]|\d+\.)\s+/);
                if (nm[1].length >= baseIndent && ordered === /^\d+\.$/.test(nm[2])) {
                  j++;
                  continue;
                }
              }
              break;
            }
            const m = lines[j].match(/^(\s*)([-*+]|\d+\.)\s+(.*)$/);
            if (!m) {
              if (lines[j].search(/\S/) > baseIndent && items.length > 0) {
                items[items.length - 1].html += `<br />${renderInlineMd(lines[j].trim())}`;
                j++;
                continue;
              }
              break;
            }
            const indent = m[1].length;
            if (indent < baseIndent) break;
            if (indent > baseIndent) {
              const sub = parseList(j);
              if (items.length > 0) items[items.length - 1].html += sub.html;
              else items.push({ task: false, html: sub.html });
              j = sub.nextIdx;
              continue;
            }
            const isSameKind = ordered === /^\d+\.$/.test(m[2]);
            if (!isSameKind) break;
            const taskMatch = !ordered ? m[3].match(/^\[([ xX])\]\s+(.*)$/) : null;
            if (taskMatch) {
              const checked = taskMatch[1].toLowerCase() === "x";
              items.push({
                task: true,
                html: `<span class="md-task-box ${checked ? "done" : ""}">${checked ? "✓" : ""}</span><span>${renderInlineMd(taskMatch[2])}</span>`,
              });
            } else {
              items.push({ task: false, html: renderInlineMd(m[3]) });
            }
            j++;
          }
          const liHtml = items.map(it => it.task ? `<li class="md-task">${it.html}</li>` : `<li>${it.html}</li>`).join("");
          return { html: `<${tag}>${liHtml}</${tag}>`, nextIdx: j };
        };
        const res = parseList(i);
        out.push(res.html);
        i = res.nextIdx;
        continue;
      }

      // Regular paragraph
      const para = [];
      while (i < lines.length) {
        const cur = lines[i];
        const t = cur.trim();
        if (!t || /^\x00CB\d+\x00$/.test(t) || /^(#{1,6})\s+/.test(t) || /^>\s?/.test(t) || /^([-*_])\1{2,}\s*$/.test(t) || /^(\s*)([-*+]|\d+\.)\s+/.test(cur)) {
          break;
        }
        if (t.includes("|") && i + 1 < lines.length && isTableSep(lines[i + 1])) break;
        para.push(renderInlineMd(t));
        i++;
      }
      if (para.length > 0) out.push(`<p>${para.join("<br />")}</p>`);
    }

    return `<div class="md-prose">${out.join("")}</div>`;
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

  function fmtTokens(n) {
    const num = Number(n || 0);
    if (num >= 1e6) {
      const v = num / 1e6;
      return (Number.isInteger(v) ? v.toFixed(0) : v.toFixed(v >= 10 ? 1 : 2).replace(/\.?0+$/, "")) + "M";
    }
    if (num >= 1e3) {
      const v = num / 1e3;
      return (Number.isInteger(v) ? v.toFixed(0) : v.toFixed(1).replace(/\.0$/, "")) + "K";
    }
    return String(num);
  }

  function toast(msg, kind = "ok") {
    const el = document.createElement("div");
    el.className = "toast " + kind;
    el.textContent = msg;
    $("#toast-container").appendChild(el);
    setTimeout(() => el.remove(), 3200);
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
        stopBrowserPoll();
        stopChatPoll();
        render();
      }
      throw new Error(data.error || `HTTP ${res.status}`);
    }
    return data;
  }

  function statusBadge(status) {
    const map = {
      healthy: ["badge-ok", "正常"],
      expired: ["badge-err", "需重登"],
      error: ["badge-err", "异常"],
      pending: ["badge-warn", "验证中"],
      disabled: ["badge-neutral", "已暂停"],
      queued: ["badge-neutral", "排队中"],
      dispatched: ["badge-neutral", "已派发"],
      running: ["badge-ok", "执行中"],
      awaiting_clarification: ["badge-warn", "待澄清"],
      done: ["badge-ok", "已完成"],
      failed: ["badge-err", "失败"],
      cancelled: ["badge-neutral", "已取消"],
    };
    const [cls, label] = map[status] || ["badge-neutral", status];
    return `<span class="badge ${cls}">${esc(label)}</span>`;
  }

  function permLabel(id) {
    if (id === "tasks:submit") return "提交结果";
    return PERMISSIONS.find(p => p.id === id)?.label || id;
  }

  function quotaBar(label, pct, used, limit) {
    const p = Math.max(0, Math.min(100, Number(pct ?? 100)));
    const cls = p <= 10 ? "danger" : p <= 30 ? "warn" : "";
    const rem = Math.max(0, Number(limit || 0) - Number(used || 0));
    const exactTip = limit > 0 ? `剩余 ${rem.toLocaleString()} / 总额 ${Number(limit).toLocaleString()}` : `${p}%`;
    const rightHtml = limit > 0
      ? `<span class="quota-val" title="${esc(exactTip)}"><strong>${p}%</strong> · ${fmtTokens(rem)} / ${fmtTokens(limit)}</span>`
      : `<span class="quota-val"><strong>${p}%</strong></span>`;
    return `
      <div class="quota-block">
        <div class="quota-row"><span>${esc(label)}</span>${rightHtml}</div>
        <div class="progress"><div class="progress-fill ${cls}" style="width:${p}%"></div></div>
      </div>
    `;
  }

  function currentOrigin() {
    return (state.publicBaseUrl || window.location.origin).replace(/\/+$/, "");
  }

  // =========================================================================
  // Polling
  // =========================================================================
  function startAutoPoll() {
    stopAutoPoll();
    pollTimer = setInterval(async () => {
      if (!state.authenticated || state.modalOpen) return;
      const tag = document.activeElement?.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
      if (state.view === "overview") {
        try {
          const next = await api("/panel/api/overview");
          const digest = JSON.stringify({ a: next.accounts, t: next.recent_tasks, c: next.task_counts });
          if (digest !== state.overviewDigest) {
            state.overviewDigest = digest;
            state.overview = next;
            state.accounts = next.accounts || [];
            render();
          }
        } catch {}
      } else if (state.view === "task" && state.viewId) {
        const st = state.taskDetail?.task?.status;
        if (st && !["done", "failed", "cancelled"].includes(st)) {
          try {
            state.taskDetail = await api(`/panel/api/tasks/${encodeURIComponent(state.viewId)}`);
            render();
          } catch {}
        }
      }
    }, 8000);
  }

  function stopAutoPoll() {
    if (pollTimer) { clearInterval(pollTimer); pollTimer = null; }
  }

  function stopChatPoll() {
    if (chatPollTimer) { clearInterval(chatPollTimer); chatPollTimer = null; }
  }

  const ACTIVE_JOB_STATES = new Set(["queued", "pending", "running", "processing", "in_progress", "streaming"]);

  function isMsgActive(m) {
    if (!m) return false;
    if (m.is_streaming) return true;
    if (m.job_status && ACTIVE_JOB_STATES.has(String(m.job_status).toLowerCase())) return true;
    if (Array.isArray(m.tool_calls) && m.tool_calls.some(tc => tc.status && ACTIVE_JOB_STATES.has(String(tc.status).toLowerCase()))) {
      return true;
    }
    return false;
  }

  function startChatPollIfNeeded() {
    stopChatPoll();
    if (state.view !== "project" || state.projectTab !== "chat" || !state.viewId) return;
    const msgs = Array.isArray(state.projectHistory) ? state.projectHistory : [];
    const hasActive = msgs.some(isMsgActive);
    if (!hasActive && Date.now() > state.chatPollUntil) return;

    const targetProjId = state.viewId;
    chatPollTimer = setInterval(async () => {
      if (state.view !== "project" || state.projectTab !== "chat" || state.viewId !== targetProjId || !state.authenticated) {
        stopChatPoll();
        return;
      }
      const msgsNow = Array.isArray(state.projectHistory) ? state.projectHistory : [];
      if (!msgsNow.some(isMsgActive) && Date.now() > state.chatPollUntil) {
        stopChatPoll();
        return;
      }
      try {
        const hist = await api(`/panel/api/projects/${encodeURIComponent(targetProjId)}/history`);
        const nextMsgs = hist.messages || [];
        if (JSON.stringify(nextMsgs) !== JSON.stringify(state.projectHistory)) {
          state.projectHistory = nextMsgs;
          const stream = $("#chat-stream");
          const col = $(".chat-column");
          if (stream && col) {
            const nearBottom = (stream.scrollHeight - stream.scrollTop - stream.clientHeight) < 80;
            copyStore = [];
            col.innerHTML = buildChatMessagesHtml();
            bindCopyButtons(col);
            if (nearBottom) stream.scrollTop = stream.scrollHeight;
          }
          const lastMsg = nextMsgs[nextMsgs.length - 1];
          if (!nextMsgs.some(isMsgActive) && nextMsgs.length > msgsNow.length && lastMsg?.role === "assistant" && (lastMsg.content || "").trim()) {
            state.chatPollUntil = 0;
            stopChatPoll();
          }
        }
      } catch {}
    }, 3000);
  }

  function startBrowserPoll(onCompleted) {
    stopBrowserPoll();
    browserPollTimer = setInterval(async () => {
      try {
        const st = await api("/panel/api/browser-login/status");
        state.browserStatus = st;
        if (st.status === "completed") {
          stopBrowserPoll();
          toast(`已自动接入：${st.account_alias}`);
          if (onCompleted) onCompleted(st);
          else {
            closeModal();
            navigate("account", st.account_id);
          }
          return;
        }
        if (st.status === "failed" || st.status === "cancelled") {
          stopBrowserPoll();
          if (st.status === "failed") toast(st.message || "浏览器登录失败", "err");
          if (!state.modalOpen && state.view === "onboarding") render();
        }
      } catch {}
    }, 1800);
  }

  function stopBrowserPoll() {
    if (browserPollTimer) { clearInterval(browserPollTimer); browserPollTimer = null; }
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
    state.drawerOpen = false;
    stopChatPoll();
    if (state.view === "onboarding" && view !== "onboarding") {
      stopBrowserPoll();
      state.batchCookieResult = null;
    }
    if (view === "task") state.taskResultRaw = false;
    if (view === "project" && (state.view !== "project" || state.viewId !== id)) {
      state.projectTab = "chat";
      state.chatPollUntil = 0;
    }
    state.view = view;
    state.viewId = id;
    render();
    try {
      if (view === "overview") {
        state.overview = await api("/panel/api/overview");
        state.overviewDigest = JSON.stringify({ a: state.overview.accounts, t: state.overview.recent_tasks, c: state.overview.task_counts });
        state.accounts = state.overview.accounts || [];
        if (state.overview.settings?.public_base_url) state.publicBaseUrl = state.overview.settings.public_base_url;
      } else if (view === "tasks") {
        const q = state.taskFilter ? `?status=${encodeURIComponent(state.taskFilter)}&limit=100` : "?limit=100";
        const [tRes] = await Promise.all([api(`/panel/api/tasks${q}`), refreshSidebarAccounts()]);
        state.tasksList = tRes.tasks || [];
      } else if (view === "account") {
        const [d] = await Promise.all([api(`/panel/api/accounts/${encodeURIComponent(id)}`), refreshSidebarAccounts()]);
        state.accountDetail = d;
        state.accountEditTags = [...(d.account?.specialty || [])];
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
        const [bs] = await Promise.all([api("/panel/api/browser-login/status"), refreshSidebarAccounts()]);
        state.browserStatus = bs;
        if (bs.active) startBrowserPoll();
      }
      render();
      if (view === "project" && state.projectTab === "chat") {
        const stream = $("#chat-stream");
        if (stream) stream.scrollTop = stream.scrollHeight;
        startChatPollIfNeeded();
      }
    } catch (e) {
      toast(e.message, "err");
    }
  }

  // =========================================================================
  // Setup & Login
  // =========================================================================
  function renderSetup() {
    return `
      <div class="auth-wrap">
        <div class="auth-card">
          <div class="auth-mark"><span class="brand-mark">H</span>Hark Pool</div>
          <h1>初始化控制台</h1>
          <form id="setup-form">
            <div class="form-group">
              <label>管理员密码</label>
              <input type="password" id="setup-pw" required minlength="8" autocomplete="new-password" placeholder="至少 8 位" />
            </div>
            <div class="form-group">
              <label>确认密码</label>
              <input type="password" id="setup-pw2" required minlength="8" autocomplete="new-password" placeholder="再次输入" />
            </div>
            <div class="form-group">
              <label>公网地址</label>
              <input type="text" id="setup-url" value="${esc(window.location.origin)}" placeholder="https://hark.example.com" />
            </div>
            <button type="submit" class="btn btn-primary" style="width:100%;">进入控制台</button>
          </form>
        </div>
      </div>
    `;
  }

  function renderLogin() {
    return `
      <div class="auth-wrap">
        <div class="auth-card">
          <div class="auth-mark"><span class="brand-mark">H</span>Hark Pool</div>
          <h1>登录</h1>
          <form id="login-form">
            <div class="form-group">
              <label>管理员密码</label>
              <input type="password" id="login-pw" required autofocus autocomplete="current-password" />
            </div>
            <button type="submit" class="btn btn-primary" style="width:100%;">登录</button>
          </form>
        </div>
      </div>
    `;
  }

  // =========================================================================
  // Shell
  // =========================================================================
  function pageTitle() {
    if (state.view === "overview") return "概览";
    if (state.view === "tasks") return "调用记录";
    if (state.view === "account") return state.accountDetail?.account?.alias || "账号";
    if (state.view === "project") return state.projectDetail?.project?.title || "项目";
    if (state.view === "task") return state.taskDetail?.task?.title || "任务详情";
    if (state.view === "onboarding") return "接入账号";
    if (state.view === "keys") return "API 密钥";
    if (state.view === "settings") return "设置";
    return "Hark Pool";
  }

  function renderSidebar() {
    const nav = (id, icon, label, badge = "") => `
      <button class="nav-item ${state.view === id ? "active" : ""}" data-nav="${id}">
        <span class="nav-item-left">${icon}<span class="nav-item-label">${label}</span></span>
        ${badge}
      </button>
    `;
    const awaiting = state.overview?.task_counts?.awaiting_clarification || 0;
    const accItems = state.accounts.map(a => {
      const dotCls = !a.enabled ? "" : a.status === "healthy" ? "ok" : a.status === "pending" ? "warn" : "err";
      const act = state.view === "account" && state.viewId === a.id;
      return `
        <button class="nav-item ${act ? "active" : ""}" data-open-account="${esc(a.id)}">
          <span class="nav-item-left">
            <span class="dot ${dotCls}"></span>
            <span class="nav-item-label">${esc(a.alias)}</span>
          </span>
          <span class="muted" style="font-size:11.5px;">${a.busy ? "忙" : `${a.daily_remaining_pct}%`}</span>
        </button>
      `;
    }).join("");

    return `
      <div class="drawer-backdrop ${state.drawerOpen ? "open" : ""}" id="drawer-bg"></div>
      <aside class="sidebar ${state.drawerOpen ? "open" : ""}">
        <div class="brand" data-nav="overview">
          <span class="brand-mark">H</span>
          <span class="brand-title">Hark Pool</span>
        </div>

        ${nav("overview", ICONS.grid, "概览")}
        ${nav("tasks", ICONS.list, "调用记录", awaiting > 0 ? `<span class="badge badge-warn">${awaiting}</span>` : "")}

        <div class="nav-section">
          <span>账号 (${state.accounts.length})</span>
          <button class="nav-section-btn" data-nav="onboarding" title="接入账号">${ICONS.plus}</button>
        </div>
        ${accItems || `<div class="muted" style="padding:4px 10px;font-size:12px;">暂无账号</div>`}

        <div class="nav-section"><span>系统</span></div>
        ${nav("onboarding", ICONS.globe, "接入账号")}
        ${nav("keys", ICONS.key, "API 密钥")}
        ${nav("settings", ICONS.sliders, "设置")}

        <div class="sidebar-footer">
          <button class="nav-item" id="btn-logout"><span class="nav-item-left">${ICONS.logout}<span>退出</span></span></button>
        </div>
      </aside>
    `;
  }

  // =========================================================================
  // Pages
  // =========================================================================
  function renderOverview() {
    const data = state.overview;
    if (!data) return `<div class="card muted">加载中...</div>`;
    const accounts = data.accounts || [];
    const tasks = data.recent_tasks || [];
    const counts = data.task_counts || {};
    const healthy = accounts.filter(a => a.status === "healthy" && a.enabled).length;

    const accGrid = accounts.length === 0
      ? `<div class="card flex-between">
          <span class="subtext">尚未接入 Hark 账号</span>
          <button class="btn btn-primary" data-nav="onboarding">${ICONS.plus}接入账号</button>
        </div>`
      : `<div class="grid-3">${accounts.map(a => `
          <div class="card clickable ${a.status === "expired" || a.status === "error" ? "expired-card" : ""}" data-open-account="${esc(a.id)}">
            <div class="card-header" style="margin-bottom:10px;">
              <div class="flex-gap" style="gap:10px;min-width:0;">
                <div class="acc-avatar">${esc((a.alias || "H").slice(0, 1))}</div>
                <div style="min-width:0;">
                  <div style="font-size:14.5px;font-weight:600;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${esc(a.alias)}</div>
                  <div class="muted" style="font-size:12px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${esc(a.email || "—")}</div>
                </div>
              </div>
              ${statusBadge(a.enabled ? a.status : "disabled")}
            </div>

            ${a.description ? `<div class="subtext" style="font-size:12.5px;margin-bottom:9px;line-height:1.5;">${esc(a.description)}</div>` : ""}
            ${(a.specialty || []).length ? `<div class="flex-gap" style="gap:5px;margin-bottom:10px;">${a.specialty.map(t => `<span class="tag">${esc(t)}</span>`).join("")}</div>` : ""}

            <div class="flex-between muted" style="font-size:12px;">
              <span>${esc(a.plan_name || "—")} · ${a.project_count || 0} 项目</span>
              <span>${a.busy ? `<strong style="color:var(--warn);">运行中 (${a.active_tasks})</strong>` : "空闲"}</span>
            </div>

            ${quotaBar("日额度", a.daily_remaining_pct, a.daily_used, a.daily_limit)}
            ${quotaBar("月度池", a.monthly_remaining_pct, a.monthly_used, a.monthly_limit)}

            ${a.status === "expired" ? `
              <div class="mt-12">
                <button class="btn btn-primary btn-sm" data-browser-relogin="${esc(a.id)}" data-alias="${esc(a.alias)}">网页重新登录</button>
              </div>` : ""}
          </div>
        `).join("")}</div>`;

    return `
      <div class="metrics">
        <div class="metric"><div class="metric-label">可用账号</div><div class="metric-val">${healthy} <span class="muted" style="font-size:13px;font-weight:500;">/ ${accounts.length}</span></div></div>
        <div class="metric"><div class="metric-label">执行中</div><div class="metric-val">${(counts.dispatched || 0) + (counts.running || 0)}</div></div>
        <div class="metric"><div class="metric-label">排队 / 待澄清</div><div class="metric-val">${counts.queued || 0} / ${counts.awaiting_clarification || 0}</div></div>
        <div class="metric"><div class="metric-label">已完成</div><div class="metric-val">${counts.done || 0}</div></div>
      </div>

      ${accGrid}

      <div class="card mt-16">
        <div class="card-header">
          <h2 class="card-title">最近调用</h2>
          <button class="btn btn-ghost btn-sm" data-nav="tasks">全部</button>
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
      ["queued", "排队"],
      ["done", "完成"],
      ["failed", "失败"],
    ];
    return `
      <div class="card">
        <div class="card-header">
          <div class="seg-tabs">
            ${filters.map(([v, label]) => `<button class="seg-tab ${state.taskFilter === v ? "active" : ""}" data-task-filter="${v}">${label}</button>`).join("")}
          </div>
        </div>
        ${renderTasksTable(state.tasksList)}
      </div>
    `;
  }

  function renderTasksTable(tasks) {
    if (!tasks || tasks.length === 0) {
      return `<div class="muted" style="text-align:center;padding:32px 0;">暂无调用记录</div>`;
    }
    return `
      <div class="table-wrap">
        <table>
          <thead>
            <tr><th>任务</th><th>状态</th><th>账号 / 项目</th><th>时间</th></tr>
          </thead>
          <tbody>
            ${tasks.map(t => `
              <tr class="clickable-row" data-open-task="${esc(t.id)}">
                <td>
                  <div style="font-weight:550;">${esc(t.title)}</div>
                  <div class="muted mono" style="font-size:11.5px;">${esc(t.id)}</div>
                </td>
                <td>${statusBadge(t.status)}</td>
                <td>
                  <div>${esc(t.assigned_account_alias || "自动")}</div>
                  <div class="muted" style="font-size:12px;">${esc(t.assigned_project_title || "—")}</div>
                </td>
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

    return `
      <div class="card ${a.status === "expired" ? "expired-card" : ""}">
        <div class="flex-between">
          <div class="flex-gap" style="gap:12px;">
            <div class="acc-avatar" style="width:42px;height:42px;font-size:15.5px;">${esc((a.alias || "H").slice(0, 1))}</div>
            <div>
              <div class="flex-gap">
                <strong style="font-size:16.5px;">${esc(a.alias)}</strong>
                ${statusBadge(a.enabled ? a.status : "disabled")}
                <span class="badge badge-neutral">${esc(a.plan_name || "—")}</span>
              </div>
              <div class="muted" style="font-size:12.5px;margin-top:3px;">${esc(a.email || "—")} · 保活 ${fmtTime(a.last_keepalive_at)}</div>
              ${a.status_message && a.status !== "healthy" ? `<div style="color:var(--err);margin-top:4px;font-size:12.5px;">${esc(a.status_message)}</div>` : ""}
            </div>
          </div>
          <div class="flex-gap">
            <button class="btn btn-sm" data-browser-relogin="${esc(a.id)}" data-alias="${esc(a.alias)}">${ICONS.globe}网页重登</button>
            <button class="btn btn-sm" id="btn-cookie-relogin">贴 Cookie</button>
            <button class="btn btn-sm" data-acc-sync="${esc(a.id)}">同步项目</button>
            <button class="btn btn-sm" data-acc-keepalive="${esc(a.id)}">刷新额度</button>
            <button class="btn btn-sm" id="btn-toggle-enable">${a.enabled ? "暂停" : "启用"}</button>
            <button class="btn btn-danger btn-sm" id="btn-delete-acc">删除</button>
          </div>
        </div>
        <div class="grid-2 mt-12">
          <div>${quotaBar("日额度", a.daily_remaining_pct, a.daily_used, a.daily_limit)}</div>
          <div>${quotaBar("月度池", a.monthly_remaining_pct, a.monthly_used, a.monthly_limit)}</div>
        </div>
      </div>

      <div class="card">
        <div class="card-header">
          <h3 class="card-title">账号定位与用途</h3>
          <button class="btn btn-primary btn-sm" id="btn-save-profile">保存</button>
        </div>
        <div class="form-row">
          <div class="form-group">
            <label>显示名称</label>
            <input type="text" id="acc-alias-input" value="${esc(a.alias)}" />
          </div>
          <div class="form-group">
            <label>能力标签（回车添加）</label>
            <div class="tag-input-wrap" id="acc-tags-box">
              ${state.accountEditTags.map(t => `<span class="tag">${esc(t)}<button type="button" class="tag-remove" data-rm-acctag="${esc(t)}">×</button></span>`).join("")}
              <input type="text" id="acc-tag-new" placeholder="生图、coding、审阅、创意、搜集..." />
            </div>
          </div>
        </div>
        <div class="form-group" style="margin-bottom:0;">
          <label>用途说明</label>
          <textarea id="acc-desc-input" rows="2" style="min-height:64px;" placeholder="描述这个账号适合处理什么任务，Agent 调度时会直接读取">${esc(a.description || "")}</textarea>
        </div>
      </div>

      ${mainChat ? `
        <div class="card clickable" data-open-project="${esc(mainChat.id)}">
          <div class="flex-between">
            <div class="flex-gap">
              <span class="badge badge-neutral">主聊天</span>
              <strong>${esc(mainChat.title)}</strong>
              <span class="muted mono" style="font-size:12px;">${esc(mainChat.hark_conversation_id)}</span>
            </div>
            <span class="muted" style="font-size:12.5px;">进入对话 →</span>
          </div>
        </div>
      ` : ""}

      <div class="card">
        <div class="card-header">
          <h3 class="card-title">项目 (${projects.length})</h3>
          <button class="btn btn-sm" id="btn-new-project">${ICONS.plus}新建项目</button>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr><th>项目</th><th>标签</th><th>状态</th><th>任务数</th><th>操作</th></tr>
            </thead>
            <tbody>
              ${projects.length === 0 ? `<tr><td colspan="5" class="muted" style="text-align:center;padding:24px;">暂无项目</td></tr>` :
                projects.map(p => `
                  <tr class="clickable-row" data-open-project="${esc(p.id)}">
                    <td>
                      <div style="font-weight:550;">${esc(p.title)}</div>
                      <div class="muted mono" style="font-size:11.5px;">${esc(p.hark_conversation_id)}</div>
                    </td>
                    <td>
                      ${(p.role_tags || []).length ? p.role_tags.map(t => `<span class="tag">${esc(t)}</span>`).join("") : `<span class="muted">—</span>`}
                    </td>
                    <td>
                      ${p.archived ? `<span class="badge badge-neutral">归档</span>` :
                        p.busy_task_id ? `<span class="badge badge-warn">运行中</span>` :
                        `<span class="badge badge-ok">空闲</span>`}
                    </td>
                    <td>${p.task_count || 0}</td>
                    <td>
                      <button class="btn btn-sm" data-edit-tags="${esc(p.id)}" data-title="${esc(p.title)}" data-current-tags="${esc((p.role_tags||[]).join(","))}">标签</button>
                    </td>
                  </tr>
                `).join("")}
            </tbody>
          </table>
        </div>
      </div>
    `;
  }

  function buildChatMessagesHtml() {
    if (!state.projectHistory) {
      return `<div class="muted" style="text-align:center;padding:56px 0;">加载对话中...</div>`;
    }
    if (state.projectHistory.error) {
      return `<div class="banner banner-err">${esc(state.projectHistory.error)}</div>`;
    }
    const msgs = state.projectHistory.filter(m => (m.content && m.content.trim()) || (m.attachments && m.attachments.length > 0));
    if (msgs.length === 0) {
      return `<div class="muted" style="text-align:center;padding:64px 0;">暂无对话消息</div>`;
    }
    return msgs.map(m => {
      const isUser = m.role === "user";
      const attHtml = (m.attachments || []).length
        ? `<div class="flex-gap mt-8">${m.attachments.map(att => `<span class="att-chip">${ICONS.file}${esc(att.name || att.media_type)}</span>`).join("")}</div>`
        : "";
      if (isUser) {
        return `
          <div class="msg-row user">
            <div class="msg-bubble-user">
              ${renderMarkdown(m.content || "")}
              ${attHtml}
            </div>
            <div class="msg-user-time">${fmtTime(m.timestamp)}</div>
          </div>
        `;
      }
      const copyId = registerCopy(m.content || "");
      return `
        <div class="msg-row assistant">
          <div class="msg-avatar">H</div>
          <div class="msg-assistant-wrap">
            <div class="msg-assistant-head">
              <div class="msg-assistant-meta">
                <strong>Hark</strong>
                ${isMsgActive(m) ? `<span class="streaming-pill">生成中</span>` : `<span>${fmtTime(m.timestamp)}</span>`}
              </div>
              <button type="button" class="msg-copy-btn" data-copy-id="${copyId}">${ICONS.copy}复制</button>
            </div>
            ${renderMarkdown(m.content || "")}
            ${attHtml}
          </div>
        </div>
      `;
    }).join("");
  }

  function renderProjectDetail() {
    const d = state.projectDetail;
    if (!d) return `<div class="card muted">加载中...</div>`;
    const p = d.project;
    const tasks = d.tasks || [];
    const files = d.files || [];

    const toolbar = `
      <div class="project-toolbar">
        <div class="project-toolbar-left">
          <button class="btn btn-sm" data-open-account="${esc(p.account_id)}">${ICONS.back}${esc(p.account_alias)}</button>
          <div class="seg-tabs">
            <button class="seg-tab ${state.projectTab === "chat" ? "active" : ""}" data-proj-tab="chat">对话</button>
            <button class="seg-tab ${state.projectTab === "tasks" ? "active" : ""}" data-proj-tab="tasks">任务 (${tasks.length})</button>
            <button class="seg-tab ${state.projectTab === "files" ? "active" : ""}" data-proj-tab="files">文件 (${files.length})</button>
          </div>
        </div>
        <div class="flex-gap">
          ${p.kind !== "main" ? `<button class="btn btn-sm" data-edit-tags="${esc(p.id)}" data-title="${esc(p.title)}" data-current-tags="${esc((p.role_tags||[]).join(","))}">标签</button>` : ""}
          ${p.kind !== "main" ? `<button class="btn btn-sm" id="btn-rotate-project">轮换</button>` : ""}
          ${p.kind !== "main" ? `<button class="btn btn-danger btn-sm" id="btn-archive-project">${p.archived ? "恢复" : "归档"}</button>` : ""}
        </div>
      </div>
    `;

    if (state.projectTab === "tasks") {
      return `
        ${toolbar}
        <div class="card">
          <div class="card-header">
            <h3 class="card-title">关联任务 (${tasks.length})</h3>
          </div>
          ${tasks.length === 0 ? `<div class="muted" style="text-align:center;padding:28px 0;">暂无任务记录</div>` :
            `<div class="table-wrap"><table>
              <thead><tr><th>任务</th><th>状态</th><th>时间</th></tr></thead>
              <tbody>${tasks.map(t => `<tr class="clickable-row" data-open-task="${esc(t.id)}"><td><div style="font-weight:550;">${esc(t.title)}</div><div class="muted mono" style="font-size:11.5px;">${esc(t.id)}</div></td><td>${statusBadge(t.status)}</td><td class="muted">${fmtTime(t.created_at)}</td></tr>`).join("")}</tbody>
            </table></div>`}
        </div>
      `;
    }

    if (state.projectTab === "files") {
      return `
        ${toolbar}
        <div class="card">
          <div class="card-header">
            <h3 class="card-title">产出文件 (${files.length})</h3>
          </div>
          ${files.length === 0 ? `<div class="muted" style="text-align:center;padding:28px 0;">暂无产出文件</div>` :
            files.map(f => `
              <div class="flex-between" style="padding:11px 0;border-bottom:1px solid var(--border);">
                <div>
                  <div style="font-weight:550;">${esc(f.original_name)}</div>
                  <div class="muted" style="font-size:12px;">${fmtBytes(f.size_bytes)} · ${fmtTime(f.created_at)}</div>
                </div>
                <a class="btn btn-sm" href="${esc(f.download_url)}" target="_blank">下载</a>
              </div>
            `).join("")}
        </div>
      `;
    }

    const historyHtml = buildChatMessagesHtml();

    return `
      ${toolbar}
      <div class="chat-shell">
        <div class="chat-header">
          <div class="chat-header-title">
            <strong>${esc(p.title)}</strong>
            ${p.kind === "main" ? `<span class="badge badge-neutral">主聊天</span>` : ""}
            ${(p.role_tags || []).map(t => `<span class="tag">${esc(t)}</span>`).join("")}
          </div>
          <button class="btn btn-ghost btn-sm" id="btn-refresh-history">${ICONS.refresh}刷新</button>
        </div>

        <div class="chat-stream" id="chat-stream">
          <div class="chat-column">${historyHtml}</div>
        </div>

        <div class="chat-composer-area">
          <form id="manual-msg-form" class="chat-composer">
            <textarea id="manual-msg-input" rows="1" placeholder="给 Hark 发消息..."></textarea>
            <div class="chat-composer-foot">
              <span class="chat-composer-hint">Enter 发送 · Shift+Enter 换行</span>
              <button type="submit" class="chat-send-btn" id="btn-send-msg" title="发送">${ICONS.arrowUp}</button>
            </div>
          </form>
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
    const resultBody = t.result_text || t.result_summary || "";
    const resultCopyId = resultBody ? registerCopy(resultBody) : -1;

    return `
      <div class="flex-between mb-12">
        <button class="btn btn-sm" data-nav="tasks">${ICONS.back}调用记录</button>
        <div class="flex-gap">
          ${(t.status === "failed" || t.status === "cancelled") ? `<button class="btn btn-primary btn-sm" id="btn-retry-task">重试</button>` : ""}
          ${(!["done", "failed", "cancelled"].includes(t.status)) ? `<button class="btn btn-danger btn-sm" id="btn-cancel-task">取消</button>` : ""}
        </div>
      </div>

      <div class="card">
        <div class="flex-gap">
          <strong style="font-size:17px;letter-spacing:-0.02em;">${esc(t.title)}</strong>
          ${statusBadge(t.status)}
        </div>
        <div class="muted mt-8" style="font-size:12.5px;">
          <span class="mono">${esc(t.id)}</span> · ${esc(t.assigned_account_alias || "—")} ·
          ${t.assigned_project_id ? `<a href="#" data-open-project="${esc(t.assigned_project_id)}">${esc(t.assigned_project_title)}</a>` : "—"}
        </div>
        ${t.error_message ? `<div class="banner banner-err mt-12" style="margin-bottom:0;">${esc(t.error_message)}</div>` : ""}
      </div>

      ${t.status === "awaiting_clarification" ? `
        <div class="banner banner-warn">
          <div style="font-weight:600;color:var(--warn);margin-bottom:8px;">等待澄清</div>
          <div class="mb-12">${renderMarkdown(t.clarification_question)}</div>
          <form id="clarify-form" class="flex-gap">
            <input type="text" id="clarify-input" required placeholder="输入答复..." style="flex:1;" />
            <button type="submit" class="btn btn-primary">回复</button>
          </form>
        </div>
      ` : ""}

      <div class="grid-2" style="grid-template-columns: minmax(0, 2fr) minmax(260px, 1fr);">
        <div>
          ${resultBody ? `
            <div class="card">
              <div class="card-header">
                <h3 class="card-title">返回结果</h3>
                <div class="flex-gap">
                  <div class="seg-tabs">
                    <button type="button" class="seg-tab ${!state.taskResultRaw ? "active" : ""}" data-result-mode="md">阅读</button>
                    <button type="button" class="seg-tab ${state.taskResultRaw ? "active" : ""}" data-result-mode="raw">源码</button>
                  </div>
                  <button type="button" class="btn btn-ghost btn-sm" data-copy-id="${resultCopyId}">${ICONS.copy}复制</button>
                </div>
              </div>
              ${state.taskResultRaw ? `<div class="code-box">${esc(resultBody)}</div>` : renderMarkdown(resultBody)}
            </div>
          ` : ""}

          <div class="card">
            <h3 class="card-title mb-12">任务简报</h3>
            ${renderMarkdown(t.brief)}
            ${files.length ? `
              <h3 class="card-title mt-16 mb-12">文件 (${files.length})</h3>
              ${files.map(f => `
                <div class="flex-between" style="padding:8px 0;border-bottom:1px solid var(--border);">
                  <span>${esc(f.original_name)} <span class="muted">(${fmtBytes(f.size_bytes)})</span></span>
                  <a class="btn btn-sm" href="${esc(f.download_url)}" target="_blank">下载</a>
                </div>
              `).join("")}
            ` : ""}
          </div>
        </div>

        <div class="card" style="align-self:start;">
          <h3 class="card-title mb-12">时间线</h3>
          <div class="timeline">
            ${events.map(ev => `
              <div class="timeline-item">
                <div style="font-weight:550;font-size:13px;">${esc(ev.event_type)}</div>
                <div class="subtext" style="font-size:12px;">${esc(ev.detail)}</div>
                <div class="timeline-time">${fmtTime(ev.created_at)}</div>
              </div>
            `).join("")}
          </div>
        </div>
      </div>
    `;
  }

  function renderOnboarding() {
    const bs = state.browserStatus || { available: false, active: false };
    return `
      <div class="card">
        <div class="card-header">
          <div class="seg-tabs">
            <button class="seg-tab ${state.onboardMode === "browser" ? "active" : ""}" data-onboard-mode="browser">网页登录</button>
            <button class="seg-tab ${state.onboardMode === "cookie" ? "active" : ""}" data-onboard-mode="cookie">Cookie 导入</button>
            <button class="seg-tab ${state.onboardMode === "otp" ? "active" : ""}" data-onboard-mode="otp">邮箱 OTP</button>
          </div>
        </div>

        ${state.onboardMode === "browser" ? (
          bs.active ? `
            <div class="vnc-shell">
              <div class="vnc-bar">
                <form id="vnc-paste-form" class="flex-gap" style="flex:1;min-width:220px;">
                  <input type="text" id="vnc-paste-input" placeholder="先点画面输入框，再把邮箱/密码/验证码贴这里填入" style="height:29px;font-size:12.5px;flex:1;max-width:360px;" />
                  <button type="submit" class="btn btn-sm">填入</button>
                  <button type="button" class="btn btn-sm" id="btn-vnc-clip">读取剪贴板填入</button>
                </form>
                <button type="button" class="btn btn-danger btn-sm" id="btn-stop-browser">关闭窗口</button>
              </div>
              <iframe class="vnc-frame" src="${esc(bs.vnc_url)}" allow="clipboard-read; clipboard-write"></iframe>
            </div>
          ` : `
            <form id="browser-start-form" style="max-width:440px;">
              <div class="form-group">
                <label>账号名称（可选，留空自动按邮箱命名）</label>
                <input type="text" id="brw-alias" placeholder="例如：主力号 / 生图号 / 代码号" />
              </div>
              <button type="submit" class="btn btn-primary" id="btn-start-browser" ${!bs.available ? "disabled" : ""}>
                ${ICONS.globe}${bs.available ? "打开 Hark 登录窗口" : "容器未启用远程浏览器"}
              </button>
            </form>
          `
        ) : state.onboardMode === "cookie" ? `
          <form id="cookie-import-form" style="max-width:640px;">
            <div class="form-group">
              <div class="flex-between" style="margin-bottom:5px;">
                <label style="margin:0;">Session Token / Cookie（每行一条，支持批量）</label>
                <span class="muted" id="imp-cookie-count" style="font-size:11.5px;">0 条</span>
              </div>
              <textarea id="imp-cookie" rows="7" class="mono" style="min-height:150px;font-size:12.5px;" required placeholder="每行一条 __Secure-hark.session_token 或完整 Cookie 头&#10;支持一次粘贴多条，自动去重并跳过已有账号"></textarea>
            </div>
            <div class="form-group" style="max-width:340px;">
              <label>账号名称（可选，仅单条时生效，多条自动按邮箱命名）</label>
              <input type="text" id="imp-alias" placeholder="留空自动按邮箱命名" />
            </div>
            <button type="submit" class="btn btn-primary" id="btn-imp-cookie">批量校验并接入</button>
          </form>
          ${state.batchCookieResult ? renderBatchCookieResult(state.batchCookieResult) : ""}
        ` : `
          <form id="otp-req-form" style="max-width:560px;">
            <div class="form-row">
              <div class="form-group">
                <label>邮箱</label>
                <input type="email" id="otp-email" required value="${esc(state.otpEmail)}" placeholder="you@example.com" />
              </div>
              <div class="form-group">
                <label>Turnstile Token（可选）</label>
                <input type="text" id="otp-captcha" />
              </div>
            </div>
            <button type="submit" class="btn">发送验证码</button>
          </form>
          <hr style="border:none;border-top:1px solid var(--border);margin:18px 0;" />
          <form id="otp-verify-form" style="max-width:560px;">
            <div class="form-row">
              <div class="form-group">
                <label>验证码</label>
                <input type="text" id="otp-code" required placeholder="6 位 OTP" />
              </div>
              <div class="form-group">
                <label>账号名称（可选）</label>
                <input type="text" id="otp-alias" placeholder="留空自动按邮箱命名" />
              </div>
            </div>
            <button type="submit" class="btn btn-primary">验证并接入</button>
          </form>
        `}
      </div>
    `;
  }

  function renderBatchCookieResult(res) {
    const statusMap = {
      imported: ["badge-ok", "已接入"],
      skipped_existing: ["badge-neutral", "已有，跳过"],
      skipped_duplicate: ["badge-neutral", "重复，跳过"],
      failed: ["badge-err", "失败"],
    };
    return `
      <div class="mt-16" style="padding-top:16px;border-top:1px solid var(--border);">
        <div class="flex-between mb-12">
          <div class="flex-gap">
            <strong style="font-size:13.5px;">导入结果</strong>
            <span class="badge badge-ok">新增 ${res.imported || 0}</span>
            ${(res.skipped_existing || 0) > 0 ? `<span class="badge badge-neutral">已有跳过 ${res.skipped_existing}</span>` : ""}
            ${(res.skipped_duplicate || 0) > 0 ? `<span class="badge badge-neutral">重复跳过 ${res.skipped_duplicate}</span>` : ""}
            ${(res.failed || 0) > 0 ? `<span class="badge badge-err">失败 ${res.failed}</span>` : ""}
          </div>
          <span class="muted" style="font-size:12px;">共 ${res.total || 0} 条</span>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr><th style="width:64px;">行号</th><th style="width:110px;">结果</th><th>账号 / 邮箱</th><th>说明</th></tr>
            </thead>
            <tbody>
              ${(res.items || []).map(it => {
                const [cls, lbl] = statusMap[it.status] || ["badge-neutral", it.status];
                const accCell = it.account_id
                  ? `<a href="#" data-open-account="${esc(it.account_id)}" style="font-weight:550;">${esc(it.account_alias || it.email || it.account_id)}</a>${it.email ? `<div class="muted" style="font-size:11.5px;">${esc(it.email)}</div>` : ""}`
                  : (it.email || it.account_alias ? `<div>${esc(it.account_alias || it.email)}</div>${it.email && it.account_alias ? `<div class="muted" style="font-size:11.5px;">${esc(it.email)}</div>` : ""}` : `<span class="muted">—</span>`);
                return `
                  <tr>
                    <td class="mono muted">#${it.line}</td>
                    <td><span class="badge ${cls}">${lbl}</span></td>
                    <td>${accCell}</td>
                    <td class="subtext" style="font-size:12.5px;">${esc(it.message || "")}</td>
                  </tr>
                `;
              }).join("")}
            </tbody>
          </table>
        </div>
      </div>
    `;
  }

  function renderKeys() {
    const mcpURL = `${currentOrigin()}/mcp`;
    const apiURL = `${currentOrigin()}/api`;
    const mcpCopyId = registerCopy(mcpURL);
    const apiCopyId = registerCopy(apiURL);
    const newKeyCopyId = state.lastCreatedKey ? registerCopy(state.lastCreatedKey.plaintext) : -1;
    const accName = (id) => {
      if (!id) return "不限";
      return state.accounts.find(a => a.id === id)?.alias || id;
    };

    return `
      <div class="endpoint-strip">
        <div class="endpoint-pill">
          <span class="muted">MCP</span>
          <code>${esc(mcpURL)}</code>
          <button class="btn btn-ghost btn-sm" data-copy-id="${mcpCopyId}">${ICONS.copy}</button>
        </div>
        <div class="endpoint-pill">
          <span class="muted">REST</span>
          <code>${esc(apiURL)}</code>
          <button class="btn btn-ghost btn-sm" data-copy-id="${apiCopyId}">${ICONS.copy}</button>
        </div>
      </div>

      ${state.lastCreatedKey ? `
        <div class="banner banner-ok">
          <div class="flex-between">
            <strong>新密钥（仅显示本次）</strong>
            <button class="btn btn-sm" data-copy-id="${newKeyCopyId}">${ICONS.copy}复制</button>
          </div>
          <div class="code-box mt-8">${esc(state.lastCreatedKey.plaintext)}</div>
        </div>
      ` : ""}

      <div class="card">
        <div class="card-header">
          <h2 class="card-title">新建密钥</h2>
          <div class="flex-gap">
            <button type="button" class="btn btn-ghost btn-sm" data-perm-preset="all">全选</button>
            <button type="button" class="btn btn-ghost btn-sm" data-perm-preset="readonly">仅只读</button>
          </div>
        </div>
        <form id="create-key-form">
          <div class="form-row">
            <div class="form-group">
              <label>名称</label>
              <input type="text" id="key-name" required placeholder="例如：本地 Agent / Claude" />
            </div>
            <div class="form-group">
              <label>限定账号（可选）</label>
              <select id="key-bound">
                <option value="">不限定</option>
                ${state.accounts.map(a => `<option value="${esc(a.id)}">${esc(a.alias)}</option>`).join("")}
              </select>
            </div>
          </div>
          <div class="form-group">
            <label>权限组合</label>
            <div class="perm-grid">
              ${PERMISSIONS.map(p => {
                const on = state.selectedPerms.has(p.id);
                return `
                  <label class="perm-card ${on ? "checked" : ""}" data-perm-toggle="${p.id}">
                    <input type="checkbox" ${on ? "checked" : ""} value="${p.id}" />
                    <div>
                      <div class="perm-name">${esc(p.label)}</div>
                      <div class="perm-code">${esc(p.id)}</div>
                    </div>
                  </label>
                `;
              }).join("")}
            </div>
          </div>
          <button type="submit" class="btn btn-primary">生成密钥</button>
        </form>
      </div>

      <div class="card">
        <h2 class="card-title mb-12">已有密钥</h2>
        <div class="table-wrap">
          <table>
            <thead>
              <tr><th>名称</th><th>前缀</th><th>权限</th><th>限定账号</th><th>最近使用</th><th>状态</th><th>操作</th></tr>
            </thead>
            <tbody>
              ${state.keys.length === 0 ? `<tr><td colspan="7" class="muted" style="text-align:center;padding:24px;">暂无密钥</td></tr>` :
                state.keys.map(k => `
                  <tr>
                    <td style="font-weight:550;">${esc(k.name)}</td>
                    <td class="mono">${esc(k.prefix)}...</td>
                    <td><div class="flex-gap" style="gap:4px;">${(k.permissions || []).map(p => `<span class="tag">${esc(permLabel(p))}</span>`).join("")}</div></td>
                    <td>${esc(accName(k.bound_account_id))}</td>
                    <td class="muted">${fmtTime(k.last_used_at)}</td>
                    <td>${k.revoked ? `<span class="badge badge-err">已吊销</span>` : `<span class="badge badge-ok">有效</span>`}</td>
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
        <h2 class="card-title mb-12">系统参数</h2>
        <form id="settings-form">
          <div class="form-row">
            <div class="form-group">
              <label>公网地址</label>
              <input type="text" id="set-public-url" value="${esc(s.public_base_url)}" placeholder="https://hark.example.com" />
            </div>
            <div class="form-group">
              <label>Hark 上游地址</label>
              <input type="text" id="set-hark-url" value="${esc(s.hark_base_url)}" />
            </div>
            <div class="form-group">
              <label>时区</label>
              <input type="text" id="set-tz" value="${esc(s.timezone)}" />
            </div>
          </div>
          <div class="form-row">
            <div class="form-group">
              <label>单账号并发上限</label>
              <input type="number" min="1" max="10" id="set-conc" value="${s.account_concurrency}" />
            </div>
            <div class="form-group">
              <label>任务超时（秒）</label>
              <input type="number" min="30" id="set-timeout" value="${s.task_timeout_seconds}" />
            </div>
            <div class="form-group">
              <label>失败重试次数</label>
              <input type="number" min="0" max="10" id="set-retries" value="${s.max_task_retries}" />
            </div>
          </div>
          <div class="form-row">
            <div class="form-group">
              <label>日额度保留下限 (%)</label>
              <input type="number" min="0" max="100" id="set-min-daily" value="${s.quota_min_daily_pct}" />
            </div>
            <div class="form-group">
              <label>月额度保留下限 (%)</label>
              <input type="number" min="0" max="100" id="set-min-monthly" value="${s.quota_min_monthly_pct}" />
            </div>
            <div class="form-group">
              <label>签名链接有效（分钟）</label>
              <input type="number" min="5" id="set-file-ttl" value="${s.file_url_ttl_minutes}" />
            </div>
          </div>
          <div class="form-row">
            <div class="form-group">
              <label>保活间隔（分钟）</label>
              <input type="number" min="5" id="set-keepalive" value="${s.keepalive_interval_minutes}" />
            </div>
            <div class="form-group">
              <label>项目同步间隔（分钟）</label>
              <input type="number" min="1" id="set-sync" value="${s.sync_interval_minutes}" />
            </div>
            <div class="form-group">
              <label>轮询退避（最小 / 最大秒）</label>
              <div class="flex-gap">
                <input type="number" min="1" id="set-poll-min" value="${s.poll_min_seconds}" style="width:48%;" />
                <input type="number" min="1" id="set-poll-max" value="${s.poll_max_seconds}" style="width:48%;" />
              </div>
            </div>
          </div>
          <button type="submit" class="btn btn-primary">保存</button>
        </form>
      </div>

      <div class="card">
        <h2 class="card-title mb-12">修改密码</h2>
        <form id="pw-form" style="max-width:380px;">
          <div class="form-group">
            <label>当前密码</label>
            <input type="password" id="pw-curr" required />
          </div>
          <div class="form-group">
            <label>新密码</label>
            <input type="password" id="pw-new" required minlength="8" />
          </div>
          <button type="submit" class="btn btn-primary">更新密码</button>
        </form>
      </div>
    `;
  }

  // =========================================================================
  // Modals
  // =========================================================================
  function openModal(html, onBind, wide = false) {
    state.modalOpen = true;
    $("#modal-root").innerHTML = `<div class="modal-backdrop" id="modal-bg"><div class="modal-card ${wide ? "wide" : ""}">${html}</div></div>`;
    $("#modal-bg").onclick = (e) => { if (e.target.id === "modal-bg") closeModal(); };
    if ($("#modal-close")) $("#modal-close").onclick = closeModal;
    if ($("#modal-cancel")) $("#modal-cancel").onclick = closeModal;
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
        <button class="btn btn-ghost btn-sm" id="modal-close">${ICONS.close}</button>
      </div>
      <p class="subtext" style="margin:0 0 18px;">${esc(message)}</p>
      <div class="flex-gap" style="justify-content:flex-end;">
        <button class="btn" id="modal-cancel">取消</button>
        <button class="btn ${danger ? "btn-danger" : "btn-primary"}" id="modal-confirm">${esc(confirmLabel)}</button>
      </div>
    `, () => {
      $("#modal-confirm").onclick = async () => {
        $("#modal-confirm").disabled = true;
        try { await onConfirm(); closeModal(); }
        catch (err) { toast(err.message, "err"); $("#modal-confirm").disabled = false; }
      };
    });
  }

  async function openBrowserReloginModal(accountId, alias) {
    try {
      const st = await api("/panel/api/browser-login/start", {
        method: "POST",
        body: { account_id: accountId, alias },
      });
      state.browserStatus = st;
      openModal(`
        <div class="card-header">
          <h3 class="card-title">网页重新登录 · ${esc(alias)}</h3>
          <button class="btn btn-danger btn-sm" id="modal-vnc-close">关闭窗口</button>
        </div>
        <div class="vnc-shell">
          <div class="vnc-bar">
            <form id="modal-vnc-paste-form" class="flex-gap" style="flex:1;min-width:220px;">
              <input type="text" id="modal-vnc-paste-input" placeholder="先点画面输入框，再把邮箱/密码/验证码贴这里填入" style="height:29px;font-size:12.5px;flex:1;max-width:360px;" />
              <button type="submit" class="btn btn-sm">填入</button>
              <button type="button" class="btn btn-sm" id="modal-vnc-clip">读取剪贴板填入</button>
            </form>
          </div>
          <iframe class="vnc-frame" src="${esc(st.vnc_url)}" allow="clipboard-read; clipboard-write"></iframe>
        </div>
      `, () => {
        $("#modal-vnc-paste-form").onsubmit = async (e) => {
          e.preventDefault();
          const inp = $("#modal-vnc-paste-input");
          if (!inp.value) return;
          try {
            await api("/panel/api/browser-login/type", { method: "POST", body: { text: inp.value } });
            inp.value = "";
            toast("已填入");
          } catch (err) { toast(err.message, "err"); }
        };
        $("#modal-vnc-clip").onclick = async () => {
          try {
            const text = await navigator.clipboard.readText();
            if (!text) { toast("剪贴板为空", "err"); return; }
            await api("/panel/api/browser-login/type", { method: "POST", body: { text } });
            toast("已填入");
          } catch { toast("请粘贴到左侧输入框点击填入", "err"); }
        };
        $("#modal-vnc-close").onclick = async () => {
          stopBrowserPoll();
          await api("/panel/api/browser-login/stop", { method: "POST" }).catch(() => {});
          closeModal();
        };
        startBrowserPoll((done) => {
          closeModal();
          navigate("account", done.account_id || accountId);
        });
      }, true);
    } catch (err) { toast(err.message, "err"); }
  }

  function openCookieReloginModal(accountId, alias) {
    openModal(`
      <div class="card-header">
        <h3 class="card-title">更新 Cookie · ${esc(alias)}</h3>
        <button class="btn btn-ghost btn-sm" id="modal-close">${ICONS.close}</button>
      </div>
      <form id="relogin-form">
        <div class="form-group">
          <label>Session Token / Cookie</label>
          <textarea id="relogin-cookie" required></textarea>
        </div>
        <div class="flex-gap" style="justify-content:flex-end;">
          <button type="button" class="btn" id="modal-cancel">取消</button>
          <button type="submit" class="btn btn-primary" id="relogin-submit">验证并保存</button>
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
          toast("已更新");
          navigate(state.view, state.viewId);
        } catch (err) { toast(err.message, "err"); $("#relogin-submit").disabled = false; }
      };
    });
  }

  function openTagsModal(projectId, projectTitle, currentCsv) {
    let tags = currentCsv.split(",").map(s => s.trim()).filter(Boolean);
    function renderTagsBox() {
      const box = $("#m-tags-box");
      if (!box) return;
      box.innerHTML = tags.map(t => `<span class="tag">${esc(t)}<button type="button" class="tag-remove" data-rm-mtag="${esc(t)}">×</button></span>`).join("") +
        `<input type="text" id="m-tag-new" placeholder="输入标签按回车..." />`;
      box.querySelectorAll("[data-rm-mtag]").forEach(b => {
        b.onclick = () => { tags = tags.filter(x => x !== b.dataset.rmMtag); renderTagsBox(); };
      });
      const inp = $("#m-tag-new");
      inp.onkeydown = (e) => {
        if (e.key === "Enter" || e.key === "," || e.key === "，") {
          e.preventDefault();
          const v = inp.value.trim().replace(/[,，]$/, "");
          if (v && !tags.includes(v)) tags.push(v);
          renderTagsBox();
          $("#m-tag-new")?.focus();
        }
      };
    }
    openModal(`
      <div class="card-header">
        <h3 class="card-title">项目标签 · ${esc(projectTitle)}</h3>
        <button class="btn btn-ghost btn-sm" id="modal-close">${ICONS.close}</button>
      </div>
      <div class="form-group">
        <label>标签</label>
        <div class="tag-input-wrap" id="m-tags-box"></div>
      </div>
      <div class="flex-gap" style="justify-content:flex-end;">
        <button class="btn" id="modal-cancel">取消</button>
        <button class="btn btn-primary" id="m-tags-save">保存</button>
      </div>
    `, () => {
      renderTagsBox();
      $("#m-tags-save").onclick = async () => {
        const pending = ($("#m-tag-new")?.value || "").trim();
        if (pending && !tags.includes(pending)) tags.push(pending);
        try {
          await api(`/panel/api/projects/${encodeURIComponent(projectId)}/tags`, { method: "PATCH", body: { role_tags: tags } });
          closeModal();
          toast("已保存");
          navigate(state.view, state.viewId);
        } catch (err) { toast(err.message, "err"); }
      };
    });
  }

  function openNewProjectModal(accountAlias) {
    openModal(`
      <div class="card-header">
        <h3 class="card-title">新建项目 · ${esc(accountAlias)}</h3>
        <button class="btn btn-ghost btn-sm" id="modal-close">${ICONS.close}</button>
      </div>
      <form id="new-proj-form">
        <div class="form-group">
          <label>项目名称</label>
          <input type="text" id="np-name" required />
        </div>
        <div class="form-group">
          <label>标签（逗号分隔，可选）</label>
          <input type="text" id="np-tags" placeholder="例如：生图, 调研" />
        </div>
        <div class="flex-gap" style="justify-content:flex-end;">
          <button type="button" class="btn" id="modal-cancel">取消</button>
          <button type="submit" class="btn btn-primary" id="np-submit">创建</button>
        </div>
      </form>
    `, () => {
      $("#new-proj-form").onsubmit = async (e) => {
        e.preventDefault();
        const btn = $("#np-submit");
        btn.disabled = true;
        btn.textContent = "创建中...";
        try {
          const tags = $("#np-tags").value.split(/[,，]/).map(s => s.trim()).filter(Boolean);
          await api("/panel/api/projects", {
            method: "POST",
            body: { account: accountAlias, name: $("#np-name").value.trim(), role_tags: tags },
          });
          closeModal();
          toast("已创建");
          navigate("account", state.viewId);
        } catch (err) { btn.disabled = false; btn.textContent = "创建"; toast(err.message, "err"); }
      };
    });
  }

  function openRotateModal(project) {
    openModal(`
      <div class="card-header">
        <h3 class="card-title">轮换新项目</h3>
        <button class="btn btn-ghost btn-sm" id="modal-close">${ICONS.close}</button>
      </div>
      <form id="rotate-form">
        <div class="form-group">
          <label>新项目名称</label>
          <input type="text" id="rot-name" required value="${esc(project.title)}" />
        </div>
        <div class="form-group">
          <label style="display:flex;align-items:center;gap:8px;cursor:pointer;">
            <input type="checkbox" id="rot-archive" checked style="width:auto;" />
            归档旧项目
          </label>
        </div>
        <div class="flex-gap" style="justify-content:flex-end;">
          <button type="button" class="btn" id="modal-cancel">取消</button>
          <button type="submit" class="btn btn-primary" id="rot-submit">执行</button>
        </div>
      </form>
    `, () => {
      $("#rotate-form").onsubmit = async (e) => {
        e.preventDefault();
        const btn = $("#rot-submit");
        btn.disabled = true;
        btn.textContent = "处理中...";
        try {
          const res = await api(`/panel/api/projects/${encodeURIComponent(project.id)}/rotate`, {
            method: "POST",
            body: { new_name: $("#rot-name").value.trim(), archive_old: $("#rot-archive").checked },
          });
          closeModal();
          toast("已轮换");
          navigate("project", res.project.id);
        } catch (err) { btn.disabled = false; btn.textContent = "执行"; toast(err.message, "err"); }
      };
    });
  }

  // =========================================================================
  // Main Render & Bindings
  // =========================================================================
  function render() {
    copyStore = [];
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

    let bodyHtml = "";
    if (state.view === "overview") bodyHtml = renderOverview();
    else if (state.view === "tasks") bodyHtml = renderTasksPage();
    else if (state.view === "account") bodyHtml = renderAccountDetail();
    else if (state.view === "project") bodyHtml = renderProjectDetail();
    else if (state.view === "task") bodyHtml = renderTaskDetail();
    else if (state.view === "onboarding") bodyHtml = renderOnboarding();
    else if (state.view === "keys") bodyHtml = renderKeys();
    else if (state.view === "settings") bodyHtml = renderSettings();

    const isChatPage = state.view === "project" && state.projectTab === "chat";
    root.innerHTML = `
      <div class="shell">
        ${renderSidebar()}
        <div class="workspace">
          <header class="topbar">
            <div class="topbar-left">
              <button class="mobile-menu-btn" id="btn-drawer">${ICONS.menu}</button>
              <h1 class="page-title">${esc(pageTitle())}</h1>
            </div>
            <button class="btn btn-sm" id="btn-refresh">${ICONS.refresh}刷新</button>
          </header>
          <main class="content ${isChatPage ? "content-chat" : ""}">${bodyHtml}</main>
        </div>
      </div>
    `;
    bindEvents();
  }

  function bindCopyButtons(root = document) {
    root.querySelectorAll("[data-copy-id]").forEach(btn => {
      btn.onclick = async () => {
        const text = copyStore[Number(btn.dataset.copyId)] ?? "";
        const ok = await copyText(text);
        toast(ok ? "已复制" : "复制失败", ok ? "ok" : "err");
      };
    });
  }

  function bindEvents() {
    if ($("#btn-drawer")) $("#btn-drawer").onclick = () => { state.drawerOpen = !state.drawerOpen; render(); };
    if ($("#drawer-bg")) $("#drawer-bg").onclick = () => { state.drawerOpen = false; render(); };

    document.querySelectorAll("[data-nav]").forEach(el => {
      el.onclick = () => navigate(el.dataset.nav);
    });
    document.querySelectorAll("[data-open-account]").forEach(el => {
      el.onclick = (e) => {
        if (e.target.closest("button") && el.tagName !== "BUTTON") return;
        if (el.tagName === "A") e.preventDefault();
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
    bindCopyButtons(document);

    if ($("#btn-logout")) $("#btn-logout").onclick = async () => {
      await api("/panel/api/logout", { method: "POST" });
      state.authenticated = false;
      stopAutoPoll();
      stopBrowserPoll();
      stopChatPoll();
      render();
    };
    if ($("#btn-refresh")) $("#btn-refresh").onclick = () => navigate(state.view, state.viewId);

    document.querySelectorAll("[data-task-filter]").forEach(btn => {
      btn.onclick = () => { state.taskFilter = btn.dataset.taskFilter; navigate("tasks"); };
    });

    document.querySelectorAll("[data-browser-relogin]").forEach(btn => {
      btn.onclick = (e) => {
        e.stopPropagation();
        openBrowserReloginModal(btn.dataset.browserRelogin, btn.dataset.alias);
      };
    });

    document.querySelectorAll("[data-acc-sync]").forEach(btn => {
      btn.onclick = async (e) => {
        e.stopPropagation();
        btn.disabled = true;
        try {
          const r = await api(`/panel/api/accounts/${encodeURIComponent(btn.dataset.accSync)}/sync`, { method: "POST" });
          toast(`已同步 ${r.synced_count} 个项目`);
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
          toast("额度已刷新");
          navigate(state.view, state.viewId);
        } catch (err) { toast(err.message, "err"); btn.disabled = false; }
      };
    });

    function renderAccountTagsBox() {
      const box = $("#acc-tags-box");
      if (!box) return;
      box.innerHTML =
        state.accountEditTags.map(t => `<span class="tag">${esc(t)}<button type="button" class="tag-remove" data-rm-acctag="${esc(t)}">×</button></span>`).join("") +
        `<input type="text" id="acc-tag-new" placeholder="生图、coding、审阅、创意、搜集..." />`;
      box.querySelectorAll("[data-rm-acctag]").forEach(btn => {
        btn.onclick = () => {
          state.accountEditTags = state.accountEditTags.filter(t => t !== btn.dataset.rmAcctag);
          renderAccountTagsBox();
        };
      });
      const inp = $("#acc-tag-new");
      if (inp) {
        inp.onkeydown = (e) => {
          if (e.key === "Enter" || e.key === "," || e.key === "，") {
            e.preventDefault();
            const v = inp.value.trim().replace(/[,，]$/, "");
            if (v && !state.accountEditTags.includes(v)) {
              state.accountEditTags.push(v);
              renderAccountTagsBox();
              $("#acc-tag-new")?.focus();
            } else {
              inp.value = "";
            }
          }
        };
      }
    }
    if ($("#acc-tags-box")) renderAccountTagsBox();
    if ($("#btn-save-profile")) {
      $("#btn-save-profile").onclick = async () => {
        const a = state.accountDetail.account;
        const pendingTag = ($("#acc-tag-new")?.value || "").trim();
        const tags = [...state.accountEditTags];
        if (pendingTag && !tags.includes(pendingTag)) tags.push(pendingTag);
        try {
          await api(`/panel/api/accounts/${encodeURIComponent(a.id)}`, {
            method: "PATCH",
            body: {
              alias: $("#acc-alias-input").value.trim(),
              specialty: tags,
              description: $("#acc-desc-input").value.trim(),
            },
          });
          toast("已保存");
          navigate("account", a.id);
        } catch (err) { toast(err.message, "err"); }
      };
    }

    if ($("#btn-cookie-relogin")) {
      $("#btn-cookie-relogin").onclick = () => openCookieReloginModal(state.accountDetail.account.id, state.accountDetail.account.alias);
    }
    if ($("#btn-new-project")) {
      $("#btn-new-project").onclick = () => openNewProjectModal(state.accountDetail.account.alias);
    }
    if ($("#btn-toggle-enable")) {
      $("#btn-toggle-enable").onclick = async () => {
        const a = state.accountDetail.account;
        try {
          await api(`/panel/api/accounts/${encodeURIComponent(a.id)}`, { method: "PATCH", body: { enabled: !a.enabled } });
          toast(a.enabled ? "已暂停" : "已启用");
          navigate("account", a.id);
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#btn-delete-acc")) {
      $("#btn-delete-acc").onclick = () => {
        const a = state.accountDetail.account;
        confirmModal("删除账号", `确认移除「${a.alias}」？`, "删除", true, async () => {
          await api(`/panel/api/accounts/${encodeURIComponent(a.id)}`, { method: "DELETE" });
          toast("已删除");
          navigate("overview");
        });
      };
    }

    document.querySelectorAll("[data-edit-tags]").forEach(btn => {
      btn.onclick = (e) => {
        e.stopPropagation();
        openTagsModal(btn.dataset.editTags, btn.dataset.title || "", btn.dataset.currentTags || "");
      };
    });

    // Project Detail tabs & composer
    document.querySelectorAll("[data-proj-tab]").forEach(btn => {
      btn.onclick = () => {
        state.projectTab = btn.dataset.projTab;
        render();
        if (state.projectTab === "chat") {
          const stream = $("#chat-stream");
          if (stream) stream.scrollTop = stream.scrollHeight;
          startChatPollIfNeeded();
        } else {
          stopChatPoll();
        }
      };
    });
    if ($("#btn-refresh-history")) $("#btn-refresh-history").onclick = () => navigate("project", state.viewId);
    if ($("#manual-msg-input")) {
      const ta = $("#manual-msg-input");
      ta.oninput = () => {
        ta.style.height = "auto";
        ta.style.height = Math.min(ta.scrollHeight, 150) + "px";
      };
      ta.onkeydown = (e) => {
        if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
          e.preventDefault();
          $("#manual-msg-form")?.requestSubmit();
        }
      };
    }
    if ($("#manual-msg-form")) {
      $("#manual-msg-form").onsubmit = async (e) => {
        e.preventDefault();
        const inp = $("#manual-msg-input");
        const val = inp.value.trim();
        if (!val) return;
        const btn = $("#btn-send-msg");
        if (btn) btn.disabled = true;
        try {
          await api(`/panel/api/projects/${encodeURIComponent(state.viewId)}/message`, { method: "POST", body: { message: val } });
          inp.value = "";
          inp.style.height = "auto";
          state.chatPollUntil = Date.now() + 180000;
          toast("已发送，正在等待 Hark 回复");
          setTimeout(async () => {
            if (state.view === "project" && state.projectTab === "chat" && state.viewId) {
              try {
                const hist = await api(`/panel/api/projects/${encodeURIComponent(state.viewId)}/history`);
                state.projectHistory = hist.messages || [];
                const stream = $("#chat-stream");
                const col = $(".chat-column");
                if (stream && col) {
                  copyStore = [];
                  col.innerHTML = buildChatMessagesHtml();
                  bindCopyButtons(col);
                  stream.scrollTop = stream.scrollHeight;
                }
                startChatPollIfNeeded();
              } catch {}
            }
            if (btn) btn.disabled = false;
          }, 1000);
        } catch (err) { toast(err.message, "err"); if (btn) btn.disabled = false; }
      };
    }
    if ($("#btn-archive-project")) {
      $("#btn-archive-project").onclick = async () => {
        const p = state.projectDetail.project;
        try {
          await api(`/panel/api/projects/${encodeURIComponent(p.id)}/archive`, { method: "POST", body: { archived: !p.archived } });
          toast(p.archived ? "已恢复" : "已归档");
          navigate("project", p.id);
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#btn-rotate-project")) $("#btn-rotate-project").onclick = () => openRotateModal(state.projectDetail.project);

    // Task detail
    document.querySelectorAll("[data-result-mode]").forEach(btn => {
      btn.onclick = () => { state.taskResultRaw = btn.dataset.resultMode === "raw"; render(); };
    });
    if ($("#clarify-form")) {
      $("#clarify-form").onsubmit = async (e) => {
        e.preventDefault();
        try {
          await api(`/panel/api/tasks/${encodeURIComponent(state.viewId)}/reply`, { method: "POST", body: { message: $("#clarify-input").value.trim() } });
          toast("已回复");
          navigate("task", state.viewId);
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#btn-cancel-task")) {
      $("#btn-cancel-task").onclick = () => confirmModal("取消任务", "确认取消当前任务？", "取消任务", true, async () => {
        await api(`/panel/api/tasks/${encodeURIComponent(state.viewId)}/cancel`, { method: "POST" });
        toast("已取消");
        navigate("task", state.viewId);
      });
    }
    if ($("#btn-retry-task")) {
      $("#btn-retry-task").onclick = async () => {
        try {
          await api(`/panel/api/tasks/${encodeURIComponent(state.viewId)}/retry`, { method: "POST" });
          toast("已重试");
          navigate("task", state.viewId);
        } catch (err) { toast(err.message, "err"); }
      };
    }

    // Onboarding
    document.querySelectorAll("[data-onboard-mode]").forEach(btn => {
      btn.onclick = () => { state.onboardMode = btn.dataset.onboardMode; render(); };
    });
    if ($("#browser-start-form")) {
      $("#browser-start-form").onsubmit = async (e) => {
        e.preventDefault();
        const btn = $("#btn-start-browser");
        btn.disabled = true;
        btn.textContent = "正在启动浏览器...";
        try {
          state.browserStatus = await api("/panel/api/browser-login/start", {
            method: "POST",
            body: { alias: $("#brw-alias").value.trim() },
          });
          render();
          startBrowserPoll();
        } catch (err) { toast(err.message, "err"); btn.disabled = false; btn.textContent = "打开 Hark 登录窗口"; }
      };
    }
    if ($("#vnc-paste-form")) {
      $("#vnc-paste-form").onsubmit = async (e) => {
        e.preventDefault();
        const inp = $("#vnc-paste-input");
        if (!inp.value) return;
        try {
          await api("/panel/api/browser-login/type", { method: "POST", body: { text: inp.value } });
          inp.value = "";
          toast("已填入");
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#btn-vnc-clip")) {
      $("#btn-vnc-clip").onclick = async () => {
        try {
          const text = await navigator.clipboard.readText();
          if (!text) { toast("剪贴板为空", "err"); return; }
          await api("/panel/api/browser-login/type", { method: "POST", body: { text } });
          toast("已填入");
        } catch { toast("请粘贴到左侧输入框点击填入", "err"); }
      };
    }
    if ($("#btn-stop-browser")) {
      $("#btn-stop-browser").onclick = async () => {
        stopBrowserPoll();
        await api("/panel/api/browser-login/stop", { method: "POST" }).catch(() => {});
        state.browserStatus = { available: true, active: false, status: "idle" };
        render();
      };
    }
    if ($("#imp-cookie")) {
      const ta = $("#imp-cookie");
      const updateCount = () => {
        const n = ta.value.split(/\r?\n/).map(s => s.trim()).filter(Boolean).length;
        const el = $("#imp-cookie-count");
        if (el) el.textContent = `${n} 条`;
      };
      ta.oninput = updateCount;
      updateCount();
    }
    if ($("#cookie-import-form")) {
      $("#cookie-import-form").onsubmit = async (e) => {
        e.preventDefault();
        const btn = $("#btn-imp-cookie");
        if (btn) {
          btn.disabled = true;
          btn.textContent = "正在校验并导入...";
        }
        try {
          const res = await api("/panel/api/accounts/cookies/batch", {
            method: "POST",
            body: { alias: $("#imp-alias").value.trim(), cookies: $("#imp-cookie").value },
          });
          await refreshSidebarAccounts();
          if (res.total === 1 && res.imported === 1 && res.items?.[0]?.account_id) {
            state.batchCookieResult = null;
            toast(`已接入：${res.items[0].account_alias}`);
            navigate("account", res.items[0].account_id);
            return;
          }
          state.batchCookieResult = res;
          const skipped = (res.skipped_duplicate || 0) + (res.skipped_existing || 0);
          toast(`导入完成：新增 ${res.imported}，跳过 ${skipped}，失败 ${res.failed}`, res.failed > 0 && res.imported === 0 ? "err" : "ok");
          render();
        } catch (err) {
          toast(err.message, "err");
          if (btn) {
            btn.disabled = false;
            btn.textContent = "批量校验并接入";
          }
        }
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
          toast("验证码已发送");
        } catch (err) { toast(err.message, "err"); }
      };
    }
    if ($("#otp-verify-form")) {
      $("#otp-verify-form").onsubmit = async (e) => {
        e.preventDefault();
        try {
          const res = await api("/panel/api/accounts/otp/verify", {
            method: "POST",
            body: {
              email: $("#otp-email").value.trim(),
              otp: $("#otp-code").value.trim(),
              alias: $("#otp-alias").value.trim(),
            },
          });
          toast("已接入");
          navigate("account", res.account.id);
        } catch (err) { toast(err.message, "err"); }
      };
    }

    // Keys
    document.querySelectorAll("[data-perm-toggle]").forEach(card => {
      const cb = card.querySelector("input[type=checkbox]");
      cb.onchange = () => {
        const id = card.dataset.permToggle;
        if (cb.checked) state.selectedPerms.add(id);
        else state.selectedPerms.delete(id);
        card.classList.toggle("checked", cb.checked);
      };
    });
    document.querySelectorAll("[data-perm-preset]").forEach(btn => {
      btn.onclick = () => {
        const p = btn.dataset.permPreset;
        if (p === "all") state.selectedPerms = new Set(PERMISSIONS.map(x => x.id));
        else if (p === "readonly") state.selectedPerms = new Set(["pool:read"]);
        render();
      };
    });
    if ($("#create-key-form")) {
      $("#create-key-form").onsubmit = async (e) => {
        e.preventDefault();
        const perms = [...state.selectedPerms];
        if (perms.length === 0) { toast("请至少勾选一项权限", "err"); return; }
        try {
          const res = await api("/panel/api/keys", {
            method: "POST",
            body: {
              name: $("#key-name").value.trim(),
              permissions: perms,
              bound_account_id: $("#key-bound").value,
            },
          });
          state.lastCreatedKey = res;
          toast("密钥已生成");
          navigate("keys");
        } catch (err) { toast(err.message, "err"); }
      };
    }
    document.querySelectorAll("[data-revoke-key]").forEach(btn => {
      btn.onclick = () => confirmModal("吊销密钥", `确认吊销「${btn.dataset.keyName}」？`, "吊销", true, async () => {
        await api(`/panel/api/keys/${encodeURIComponent(btn.dataset.revokeKey)}/revoke`, { method: "POST" });
        toast("已吊销");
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
          toast("已保存");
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
          toast("密码已更新");
        } catch (err) { toast(err.message, "err"); }
      };
    }
  }

  bootstrap();
})();
