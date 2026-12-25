(() => {
  const PERMISSIONS = [
    { id: "pool:read", label: "读取账号与项目", defaultOn: true },
    { id: "tasks:dispatch", label: "派发与管理任务", defaultOn: true },
    { id: "projects:create", label: "创建项目", defaultOn: true },
    { id: "files:upload", label: "上传附件", defaultOn: true },
  ];

  const ACTIVE_JOB_STATES = new Set(["queued", "pending", "running", "processing", "in_progress", "streaming"]);

  const ICONS = {
    grid: `<svg class="icon" viewBox="0 0 24 24"><rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/></svg>`,
    activity: `<svg class="icon" viewBox="0 0 24 24"><path d="M22 12h-4l-3 9L9 3l-3 9H2"/></svg>`,
    plus: `<svg class="icon" viewBox="0 0 24 24"><path d="M12 5v14M5 12h14"/></svg>`,
    key: `<svg class="icon" viewBox="0 0 24 24"><circle cx="7.5" cy="15.5" r="4.5"/><path d="m21 2-9.6 9.6M15.5 7.5 19 11"/></svg>`,
    sliders: `<svg class="icon" viewBox="0 0 24 24"><path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6"/></svg>`,
    userPlus: `<svg class="icon" viewBox="0 0 24 24"><path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M19 8v6M22 11h-6"/></svg>`,
    globe: `<svg class="icon" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/></svg>`,
    refresh: `<svg class="icon" viewBox="0 0 24 24"><path d="M21 12a9 9 0 1 1-2.64-6.36L21 8"/><path d="M21 3v5h-5"/></svg>`,
    logout: `<svg class="icon" viewBox="0 0 24 24"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9"/></svg>`,
    menu: `<svg class="icon" viewBox="0 0 24 24"><path d="M4 7h16M4 12h16M4 17h16"/></svg>`,
    copy: `<svg class="icon icon-sm" viewBox="0 0 24 24"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>`,
    check: `<svg class="icon icon-sm" viewBox="0 0 24 24"><path d="M20 6 9 17l-5-5"/></svg>`,
    close: `<svg class="icon" viewBox="0 0 24 24"><path d="M18 6 6 18M6 6l12 12"/></svg>`,
    back: `<svg class="icon" viewBox="0 0 24 24"><path d="m15 18-6-6 6-6"/></svg>`,
    arrowRight: `<svg class="icon icon-sm" viewBox="0 0 24 24"><path d="M5 12h14M13 5l7 7-7 7"/></svg>`,
    arrowUp: `<svg class="icon" viewBox="0 0 24 24"><path d="M12 19V5M5 12l7-7 7 7"/></svg>`,
    file: `<svg class="icon icon-sm" viewBox="0 0 24 24"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/></svg>`,
    folder: `<svg class="icon" viewBox="0 0 24 24"><path d="M4 20h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.93a2 2 0 0 1-1.66-.9l-.82-1.2A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13c0 1.1.9 2 2 2Z"/></svg>`,
    chat: `<svg class="icon" viewBox="0 0 24 24"><path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/></svg>`,
    dots: `<svg class="icon" viewBox="0 0 24 24"><circle cx="5" cy="12" r="1.5" fill="currentColor" stroke="none"/><circle cx="12" cy="12" r="1.5" fill="currentColor" stroke="none"/><circle cx="19" cy="12" r="1.5" fill="currentColor" stroke="none"/></svg>`,
    sun: `<svg class="icon icon-sm" viewBox="0 0 24 24"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41"/></svg>`,
    moon: `<svg class="icon icon-sm" viewBox="0 0 24 24"><path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/></svg>`,
    search: `<svg class="icon icon-sm" viewBox="0 0 24 24"><circle cx="11" cy="11" r="7"/><path d="m21 21-4.3-4.3"/></svg>`,
  };

  function getSavedTheme() {
    try {
      const t = localStorage.getItem("hark_theme");
      if (t === "dark" || t === "light") return t;
    } catch {}
    return "light";
  }

  function applyTheme(t) {
    state.theme = t;
    document.documentElement.setAttribute("data-theme", t);
    try { localStorage.setItem("hark_theme", t); } catch {}
  }

  const state = {
    theme: getSavedTheme(),
    initialized: false,
    authenticated: false,
    publicBaseUrl: "",
    view: "overview",
    viewId: null,
    accountQuery: "",
    taskFilter: "",
    taskResultRaw: false,
    projectTab: "chat",
    accounts: [],
    overview: null,
    overviewDigest: "",
    tasksList: [],
    accountDetail: null,
    accountEditTags: [],
    projectDetail: null,
    projectHistory: null,
    chatPollUntil: 0,
    taskDetail: null,
    keys: [],
    lastCreatedKey: null,
    selectedPerms: new Set(PERMISSIONS.filter(p => p.defaultOn).map(p => p.id)),
    settings: null,
    onboardMode: "browser",
    browserStatus: null,
    batchCookieResult: null,
    otpEmail: "",
    modalOpen: false,
    drawerOpen: false,
  };

  let pollTimer = null;
  let browserPollTimer = null;
  let chatPollTimer = null;
  let copyStore = [];
  const $ = (sel, root = document) => root.querySelector(sel);

  function registerCopy(text) {
    const idx = copyStore.length;
    copyStore.push(String(text ?? ""));
    return idx;
  }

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

    s = s.replace(/`([^`\n]+)`/g, (_, code) => stash(`<code>${code}</code>`));
    s = s.replace(/!\[([^\]]*)\]\((https?:\/\/[^\s)]+)\)/g, (_, alt, url) =>
      stash(`<img src="${url}" alt="${alt}" loading="lazy" />`)
    );
    s = s.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, (_, text, url) =>
      stash(`<a href="${url}" target="_blank" rel="noopener noreferrer">${text}</a>`)
    );
    s = s.replace(/(^|[\s(（：:])(https?:\/\/[^\s<>()）\]'"，。；！？]+)/g, (_, pre, url) =>
      `${pre}${stash(`<a href="${url}" target="_blank" rel="noopener noreferrer">${url}</a>`)}`
    );
    s = s.replace(/\*\*([^\n]+?)\*\*/g, "<strong>$1</strong>");
    s = s.replace(/__([^\n]+?)__/g, "<strong>$1</strong>");
    s = s.replace(/~~([^\n]+?)~~/g, "<del>$1</del>");
    s = s.replace(/(^|[\s(（\[「【])\*([^*\n]+?)\*(?=[\s).,。，；：!！?？\]」】]|$)/g, "$1<em>$2</em>");
    s = s.replace(/\x00TK(\d+)\x00/g, (_, idx) => tokens[Number(idx)]);
    return s;
  }

  function renderMarkdown(md) {
    if (!md) return "";
    const text = String(md).replace(/\r\n/g, "\n").trim();
    if (!text) return "";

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

      if (/^([-*_])\1{2,}\s*$/.test(trimmed)) {
        out.push("<hr />");
        i++;
        continue;
      }

      const hMatch = trimmed.match(/^(#{1,6})\s+(.+)$/);
      if (hMatch) {
        const lvl = hMatch[1].length;
        out.push(`<h${lvl}>${renderInlineMd(hMatch[2].replace(/\s+#+$/, ""))}</h${lvl}>`);
        i++;
        continue;
      }

      if (/^>\s?/.test(trimmed)) {
        const bqLines = [];
        while (i < lines.length && /^>\s?/.test(lines[i].trim())) {
          bqLines.push(lines[i].trim().replace(/^>\s?/, ""));
          i++;
        }
        out.push(`<blockquote>${bqLines.map(l => l ? renderInlineMd(l) : "").join("<br />")}</blockquote>`);
        continue;
      }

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

  // =========================================================================
  // Formatting Helpers
  // =========================================================================
  function fmtTime(ts) {
    if (!ts) return "—";
    const d = new Date(ts > 1e12 ? ts : ts * 1000);
    return d.toLocaleString("zh-CN", { hour12: false, month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
  }

  function fmtRelTime(ts) {
    if (!ts) return "—";
    const ms = ts > 1e12 ? ts : ts * 1000;
    const diff = Math.floor((Date.now() - ms) / 1000);
    if (diff < 45) return "刚刚";
    if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`;
    if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`;
    if (diff < 86400 * 7) return `${Math.floor(diff / 86400)} 天前`;
    return fmtTime(ts);
  }

  function fmtResetTime(iso, withCountdown = false) {
    if (!iso) return { short: "", full: "" };
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return { short: "", full: "" };
    const mm = String(d.getMonth() + 1).padStart(2, "0");
    const dd = String(d.getDate()).padStart(2, "0");
    const hh = String(d.getHours()).padStart(2, "0");
    const mi = String(d.getMinutes()).padStart(2, "0");
    const dateStr = `${mm}/${dd} ${hh}:${mi}`;

    const diffMs = d.getTime() - Date.now();
    let cd = "";
    if (diffMs <= 0) {
      cd = "即将重置";
    } else if (diffMs < 3600 * 1000) {
      cd = `${Math.max(1, Math.ceil(diffMs / 60000))}m 后`;
    } else if (diffMs < 48 * 3600 * 1000) {
      const hrs = Math.floor(diffMs / 3600000);
      const mins = Math.floor((diffMs % 3600000) / 60000);
      cd = mins > 0 && hrs < 12 ? `${hrs}h${mins}m 后` : `${hrs}h 后`;
    } else {
      cd = `${Math.ceil(diffMs / 86400000)} 天后`;
    }

    const full = `${d.getFullYear()}-${mm}-${dd} ${hh}:${mi}（${cd === "即将重置" ? cd : cd + "重置"}）`;
    const short = withCountdown ? `${dateStr} · ${cd}` : `重置 ${dateStr}`;
    return { short, full };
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

  function statusDot(status) {
    const cls = status === "done" || status === "running" || status === "healthy"
      ? "ok"
      : status === "awaiting_clarification" || status === "pending"
      ? "warn"
      : status === "failed" || status === "expired" || status === "error"
      ? "err"
      : "";
    return `<span class="dot ${cls}"></span>`;
  }

  function permLabel(id) {
    if (id === "tasks:submit") return "提交结果";
    return PERMISSIONS.find(p => p.id === id)?.label || id;
  }

  function quotaMini(label, pct, used, limit, resetsAt = "", detailed = false) {
    const p = Math.max(0, Math.min(100, Number(pct ?? 100)));
    const cls = p <= 10 ? "danger" : p <= 30 ? "warn" : "";
    const rem = Math.max(0, Number(limit || 0) - Number(used || 0));
    const reset = fmtResetTime(resetsAt, detailed);
    const exactTip = [
      limit > 0 ? `剩余 ${rem.toLocaleString()} / 总额 ${Number(limit).toLocaleString()}` : `${p}%`,
      reset.full ? `重置时间：${reset.full}` : "",
    ].filter(Boolean).join("\n");
    return `
      <div title="${esc(exactTip)}">
        <div class="quota-mini-head">
          <span class="quota-mini-label">${esc(label)}</span>
          <span class="quota-mini-pct">${p}%</span>
        </div>
        <div class="progress"><div class="progress-fill ${cls}" style="width:${p}%"></div></div>
        ${detailed ? `
          <div class="quota-mini-row">
            <span>${limit > 0 ? `${fmtTokens(rem)} / ${fmtTokens(limit)}` : "—"}</span>
            ${reset.short ? `<span class="quota-reset">重置 ${esc(reset.short)}</span>` : ""}
          </div>
        ` : `
          <div class="quota-mini-sub">${limit > 0 ? `${fmtTokens(rem)} / ${fmtTokens(limit)}` : "—"}</div>
          ${reset.short ? `<div class="quota-mini-reset">${esc(reset.short)}</div>` : ""}
        `}
      </div>
    `;
  }

  function currentOrigin() {
    return (state.publicBaseUrl || window.location.origin).replace(/\/+$/, "");
  }

  function isMsgActive(m) {
    if (!m) return false;
    if (m.is_streaming) return true;
    if (m.job_status && ACTIVE_JOB_STATES.has(String(m.job_status).toLowerCase())) return true;
    if (Array.isArray(m.tool_calls) && m.tool_calls.some(tc => tc.status && ACTIVE_JOB_STATES.has(String(tc.status).toLowerCase()))) {
      return true;
    }
    return false;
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

  async function refreshAccountsCache() {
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
        const tRes = await api(`/panel/api/tasks${q}`);
        state.tasksList = tRes.tasks || [];
      } else if (view === "account") {
        const d = await api(`/panel/api/accounts/${encodeURIComponent(id)}`);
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
        const [kRes] = await Promise.all([api("/panel/api/keys"), refreshAccountsCache()]);
        state.keys = kRes.keys || [];
      } else if (view === "settings") {
        const s = await api("/panel/api/settings");
        state.settings = s;
        state.publicBaseUrl = s.public_base_url || "";
      } else if (view === "onboarding") {
        const bs = await api("/panel/api/browser-login/status");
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
  // Auth Pages
  // =========================================================================
  function renderThemeToggleButton(id = "btn-theme-toggle") {
    const isDark = state.theme === "dark";
    return `<button type="button" class="theme-pill-btn" id="${id}" title="切换深浅色主题">${isDark ? ICONS.sun : ICONS.moon}<span>${isDark ? "浅色" : "深色"}</span></button>`;
  }

  function renderSetup() {
    return `
      <div class="auth-wrap">
        <div class="auth-theme-toggle">${renderThemeToggleButton("btn-auth-theme")}</div>
        <div class="auth-card">
          <div class="auth-mark"><span class="brand-mark"><img src="/panel/favicon.png" alt="Hark Pool" /></span>Hark Pool</div>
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
            <button type="submit" class="btn btn-primary" style="width:100%;height:38px;">进入控制台</button>
          </form>
        </div>
      </div>
    `;
  }

  function renderLogin() {
    return `
      <div class="auth-wrap">
        <div class="auth-theme-toggle">${renderThemeToggleButton("btn-auth-theme")}</div>
        <div class="auth-card">
          <div class="auth-mark"><span class="brand-mark"><img src="/panel/favicon.png" alt="Hark Pool" /></span>Hark Pool</div>
          <h1>登录控制台</h1>
          <form id="login-form">
            <div class="form-group">
              <label>管理员密码</label>
              <input type="password" id="login-pw" required autofocus autocomplete="current-password" />
            </div>
            <button type="submit" class="btn btn-primary" style="width:100%;height:38px;">登录</button>
          </form>
        </div>
      </div>
    `;
  }

  // =========================================================================
  // Minimal Architectural Sidebar (No Account Expansion!)
  // =========================================================================
  function renderTopbarTitle() {
    if (state.view === "overview") return `<h1 class="page-title">总览</h1>`;
    if (state.view === "tasks") return `<h1 class="page-title">调用记录</h1>`;
    if (state.view === "onboarding") return `<h1 class="page-title">接入账号</h1>`;
    if (state.view === "keys") return `<h1 class="page-title">API 密钥</h1>`;
    if (state.view === "settings") return `<h1 class="page-title">设置</h1>`;
    if (state.view === "account") {
      const name = state.accountDetail?.account?.alias || "账号详情";
      return `<h1 class="page-title"><a href="#" data-nav="overview" class="muted" style="font-weight:500;">总览</a> <span class="breadcrumb-sep">/</span> ${esc(name)}</h1>`;
    }
    if (state.view === "project") {
      const p = state.projectDetail?.project;
      if (!p) return `<h1 class="page-title">项目</h1>`;
      return `<h1 class="page-title"><a href="#" data-open-account="${esc(p.account_id)}" class="muted" style="font-weight:500;">${esc(p.account_alias)}</a> <span class="breadcrumb-sep">/</span> ${esc(p.title)}</h1>`;
    }
    if (state.view === "task") {
      const title = state.taskDetail?.task?.title || "任务详情";
      return `<h1 class="page-title"><a href="#" data-nav="tasks" class="muted" style="font-weight:500;">调用记录</a> <span class="breadcrumb-sep">/</span> ${esc(title)}</h1>`;
    }
    return `<h1 class="page-title">Hark Pool</h1>`;
  }

  function renderSidebar() {
    const isOverviewActive = state.view === "overview" || state.view === "account" || state.view === "project";
    const isTasksActive = state.view === "tasks" || state.view === "task";
    const awaiting = state.overview?.task_counts?.awaiting_clarification || 0;
    const accCount = state.accounts.length;

    const nav = (id, active, icon, label, badge = "") => `
      <button class="nav-item ${active ? "active" : ""}" data-nav="${id}">
        <span class="nav-item-left">${icon}<span class="nav-item-label">${label}</span></span>
        ${badge}
      </button>
    `;

    return `
      <div class="drawer-backdrop ${state.drawerOpen ? "open" : ""}" id="drawer-bg"></div>
      <aside class="sidebar ${state.drawerOpen ? "open" : ""}">
        <div class="brand" data-nav="overview">
          <span class="brand-left">
            <span class="brand-mark"><img src="/panel/favicon.png" alt="Hark Pool" /></span>
            <span class="brand-title">Hark Pool</span>
          </span>
        </div>

        <div class="nav-section" style="padding-top:4px;"><span>工作台</span></div>
        ${nav("overview", isOverviewActive, ICONS.grid, "总览", accCount > 0 ? `<span class="nav-quota-pill">${accCount}</span>` : "")}
        ${nav("tasks", isTasksActive, ICONS.activity, "调用记录", awaiting > 0 ? `<span class="badge badge-warn">${awaiting}</span>` : "")}

        <div class="nav-section"><span>管理</span></div>
        ${nav("onboarding", state.view === "onboarding", ICONS.userPlus, "接入账号")}
        ${nav("keys", state.view === "keys", ICONS.key, "API 密钥")}
        ${nav("settings", state.view === "settings", ICONS.sliders, "设置")}

        <div class="sidebar-footer">
          <div class="sidebar-footer-row">
            ${renderThemeToggleButton("btn-theme-toggle")}
            <button type="button" class="theme-pill-btn" id="btn-logout" style="flex:0 0 auto;padding:0 11px;" title="退出登录">${ICONS.logout}</button>
          </div>
        </div>
      </aside>
    `;
  }

  // =========================================================================
  // Overview Page (KPI Strip + Account Bento Cards + Linear Task Rows)
  // =========================================================================
  function renderOverview() {
    const data = state.overview;
    if (!data) return `<div class="loading-screen" style="min-height:300px;"><span class="boot-spinner"></span></div>`;
    const allAccounts = data.accounts || [];
    const tasks = data.recent_tasks || [];
    const counts = data.task_counts || {};
    const healthy = allAccounts.filter(a => a.status === "healthy" && a.enabled).length;
    const running = (counts.dispatched || 0) + (counts.running || 0);

    const q = state.accountQuery.trim().toLowerCase();
    const accounts = q
      ? allAccounts.filter(a =>
          (a.alias || "").toLowerCase().includes(q) ||
          (a.email || "").toLowerCase().includes(q) ||
          (a.description || "").toLowerCase().includes(q) ||
          (a.specialty || []).some(t => t.toLowerCase().includes(q))
        )
      : allAccounts;

    const accGrid = allAccounts.length === 0
      ? `<div class="panel-box flex-between">
          <div>
            <div style="font-weight:600;margin-bottom:2px;">还没有接入任何 Hark 账号</div>
            <div class="muted" style="font-size:12.5px;">支持网页登录自动捕获、批量粘贴 Cookie 或邮箱验证码接入</div>
          </div>
          <button class="btn btn-primary" data-nav="onboarding">${ICONS.plus}接入账号</button>
        </div>`
      : accounts.length === 0
      ? `<div class="panel-box row-empty">没有匹配「${esc(state.accountQuery)}」的账号</div>`
      : `<div class="bento-grid">${accounts.map(a => `
          <div class="acc-card ${a.status === "expired" || a.status === "error" ? "expired" : ""}" data-open-account="${esc(a.id)}">
            <div class="acc-card-top">
              <div class="flex-gap" style="gap:11px;min-width:0;flex:1;">
                <div class="acc-avatar">${esc((a.alias || "H").slice(0, 1))}</div>
                <div style="min-width:0;flex:1;">
                  <div style="font-size:14.5px;font-weight:600;letter-spacing:-0.015em;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${esc(a.alias)}</div>
                  <div class="muted" style="font-size:12px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${esc(a.email || "—")}</div>
                </div>
              </div>
              ${statusBadge(a.enabled ? a.status : "disabled")}
            </div>

            ${a.description ? `<div class="acc-desc">${esc(a.description)}</div>` : ""}
            ${(a.specialty || []).length ? `<div class="flex-gap" style="gap:5px;margin-bottom:12px;">${a.specialty.map(t => `<span class="tag">${esc(t)}</span>`).join("")}</div>` : ""}

            <div class="acc-quotas">
              ${quotaMini("日额度", a.daily_remaining_pct, a.daily_used, a.daily_limit, a.daily_resets_at, false)}
              ${quotaMini("月度池", a.monthly_remaining_pct, a.monthly_used, a.monthly_limit, a.monthly_resets_at, false)}
            </div>

            <div class="acc-card-foot">
              <div class="flex-gap" style="gap:8px;">
                <span>${esc(a.plan_name || "—")}</span>
                <span>·</span>
                <span>${a.project_count || 0} 项目</span>
                ${a.busy ? `<span class="badge badge-warn" style="padding:1px 6px;">运行中 ${a.active_tasks}</span>` : ""}
              </div>
              ${a.status === "expired"
                ? `<button type="button" class="btn btn-primary btn-sm" data-browser-relogin="${esc(a.id)}" data-alias="${esc(a.alias)}">重登</button>`
                : `<span class="acc-arrow">${ICONS.arrowRight}</span>`}
            </div>
          </div>
        `).join("")}</div>`;

    return `
      <div class="kpi-strip">
        <div class="kpi-cell">
          <div class="kpi-label"><span class="dot ok"></span>可用账号</div>
          <div class="kpi-val">${healthy} <span class="kpi-sub">/ ${allAccounts.length}</span></div>
        </div>
        <div class="kpi-cell">
          <div class="kpi-label">执行中</div>
          <div class="kpi-val">${running}</div>
        </div>
        <div class="kpi-cell">
          <div class="kpi-label">排队 / 待澄清</div>
          <div class="kpi-val">${counts.queued || 0} <span class="kpi-sub">/ ${counts.awaiting_clarification || 0}</span></div>
        </div>
        <div class="kpi-cell">
          <div class="kpi-label">累计完成</div>
          <div class="kpi-val">${counts.done || 0}</div>
        </div>
      </div>

      <div class="section-head">
        <h2 class="section-title">账号池 <span class="section-count">${allAccounts.length}</span></h2>
        <div class="flex-gap">
          ${allAccounts.length > 5 ? `
            <div style="position:relative;width:200px;">
              <input type="text" id="acc-search-input" value="${esc(state.accountQuery)}" placeholder="筛选账号 / 标签..." style="height:29px;padding:0 10px;font-size:12px;" />
            </div>
          ` : ""}
          <button class="btn btn-primary btn-sm" data-nav="onboarding">${ICONS.plus}接入账号</button>
        </div>
      </div>

      ${accGrid}

      <div class="section-head">
        <h2 class="section-title">最近调用</h2>
        <button class="btn btn-ghost btn-sm" data-nav="tasks">全部记录 ${ICONS.arrowRight}</button>
      </div>
      ${renderTaskRowList(tasks.slice(0, 12))}
    `;
  }

  function renderTaskRowList(tasks) {
    if (!tasks || tasks.length === 0) {
      return `<div class="row-list"><div class="row-empty">暂无调用记录</div></div>`;
    }
    return `
      <div class="row-list">
        ${tasks.map(t => `
          <div class="row-item clickable" data-open-task="${esc(t.id)}">
            <div class="row-main">
              ${statusDot(t.status)}
              <div class="row-text">
                <div class="row-title">${esc(t.title)}</div>
                <div class="row-sub">
                  <span class="mono">${esc(t.id)}</span>
                  ${t.assigned_account_alias ? `<span>·</span><span>${esc(t.assigned_account_alias)}</span>` : ""}
                  ${t.assigned_project_title ? `<span>/</span><span>${esc(t.assigned_project_title)}</span>` : ""}
                </div>
              </div>
            </div>
            <div class="row-meta">
              ${statusBadge(t.status)}
              <span class="muted" style="font-size:12px;min-width:54px;text-align:right;" title="${esc(fmtTime(t.created_at))}">${fmtRelTime(t.created_at)}</span>
            </div>
          </div>
        `).join("")}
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
      <div class="flex-between mb-12" style="margin-bottom:18px;">
        <div class="seg-tabs">
          ${filters.map(([v, label]) => `<button class="seg-tab ${state.taskFilter === v ? "active" : ""}" data-task-filter="${v}">${label}</button>`).join("")}
        </div>
        <span class="muted" style="font-size:12px;">共 ${state.tasksList.length} 条</span>
      </div>
      ${renderTaskRowList(state.tasksList)}
    `;
  }

  // =========================================================================
  // Account Detail (Integrated Hero + 2-Column Studio Split)
  // =========================================================================
  function renderAccountDetail() {
    const d = state.accountDetail;
    if (!d) return `<div class="loading-screen" style="min-height:300px;"><span class="boot-spinner"></span></div>`;
    const a = d.account;
    const allProjects = d.projects || [];
    const mainChat = allProjects.find(p => p.kind === "main");
    const projects = allProjects.filter(p => p.kind !== "main");

    return `
      <div class="hero-header">
        <div class="flex-gap" style="gap:14px;">
          <div class="acc-avatar acc-avatar-lg">${esc((a.alias || "H").slice(0, 1))}</div>
          <div>
            <div class="flex-gap" style="gap:8px;">
              <strong style="font-size:19px;letter-spacing:-0.025em;">${esc(a.alias)}</strong>
              ${statusBadge(a.enabled ? a.status : "disabled")}
              <span class="badge badge-neutral">${esc(a.plan_name || "—")}</span>
            </div>
            <div class="muted" style="font-size:12.5px;margin-top:4px;">
              ${esc(a.email || "—")} · 最近保活 <span title="${esc(fmtTime(a.last_keepalive_at))}">${fmtRelTime(a.last_keepalive_at)}</span>
            </div>
            ${a.status_message && a.status !== "healthy" ? `<div style="color:var(--err);margin-top:5px;font-size:12.5px;">${esc(a.status_message)}</div>` : ""}
          </div>
        </div>
        <div class="flex-gap">
          <button class="btn btn-sm" data-acc-sync="${esc(a.id)}">${ICONS.refresh}同步项目</button>
          <button class="btn btn-primary btn-sm" data-browser-relogin="${esc(a.id)}" data-alias="${esc(a.alias)}">${ICONS.globe}网页重登</button>
          <div class="dropdown" id="acc-more-menu">
            <button type="button" class="btn btn-icon btn-sm" data-dropdown-toggle="acc-more-menu" title="更多操作">${ICONS.dots}</button>
            <div class="dropdown-menu">
              <button type="button" class="dropdown-item" data-acc-keepalive="${esc(a.id)}">刷新配额与会话</button>
              <button type="button" class="dropdown-item" id="btn-cookie-relogin">粘贴更新 Cookie</button>
              <button type="button" class="dropdown-item" id="btn-toggle-enable">${a.enabled ? "暂停该账号接活" : "重新启用账号"}</button>
              <div class="dropdown-sep"></div>
              <button type="button" class="dropdown-item danger" id="btn-delete-acc">移除账号</button>
            </div>
          </div>
        </div>
      </div>

      <div class="split-studio">
        <div>
          ${mainChat ? `
            <div class="main-chat-banner" data-open-project="${esc(mainChat.id)}">
              <div class="flex-gap" style="gap:11px;min-width:0;">
                ${ICONS.chat}
                <div style="min-width:0;">
                  <div class="flex-gap" style="gap:7px;">
                    <strong style="font-size:13.5px;">${esc(mainChat.title)}</strong>
                    <span class="badge badge-neutral" style="padding:1px 6px;font-size:11px;">主聊天</span>
                  </div>
                  <div class="muted mono" style="font-size:11.5px;margin-top:2px;">${esc(mainChat.hark_conversation_id)}</div>
                </div>
              </div>
              <span class="muted flex-gap" style="font-size:12.5px;">进入对话 ${ICONS.arrowRight}</span>
            </div>
          ` : ""}

          <div class="section-head">
            <h3 class="section-title">项目工作区 <span class="section-count">${projects.length}</span></h3>
            <button class="btn btn-sm" id="btn-new-project">${ICONS.plus}新建项目</button>
          </div>

          <div class="row-list">
            ${projects.length === 0
              ? `<div class="row-empty">暂无项目，点击右上角「新建项目」或「同步项目」</div>`
              : projects.map(p => `
                <div class="row-item clickable" data-open-project="${esc(p.id)}">
                  <div class="row-main">
                    <span class="muted">${ICONS.folder}</span>
                    <div class="row-text">
                      <div class="flex-gap" style="gap:7px;">
                        <span class="row-title">${esc(p.title)}</span>
                        ${(p.role_tags || []).map(t => `<span class="tag">${esc(t)}</span>`).join("")}
                      </div>
                      <div class="row-sub">
                        <span class="mono">${esc(p.hark_conversation_id)}</span>
                        <span>·</span>
                        <span>${p.task_count || 0} 次任务</span>
                      </div>
                    </div>
                  </div>
                  <div class="row-meta">
                    ${p.archived ? `<span class="badge badge-neutral">归档</span>` :
                      p.busy_task_id ? `<span class="badge badge-warn">运行中</span>` :
                      `<span class="badge badge-ok">空闲</span>`}
                    <button type="button" class="btn btn-ghost btn-sm" data-edit-tags="${esc(p.id)}" data-title="${esc(p.title)}" data-current-tags="${esc((p.role_tags||[]).join(","))}">标签</button>
                  </div>
                </div>
              `).join("")}
          </div>
        </div>

        <div class="inspector-col">
          <div class="inspector-card">
            <div class="inspector-title"><span>配额余量</span><span class="muted" style="font-weight:500;">${esc(a.plan_name || "")}</span></div>
            <div style="display:flex;flex-direction:column;gap:14px;">
              ${quotaMini("今日剩余", a.daily_remaining_pct, a.daily_used, a.daily_limit, a.daily_resets_at, true)}
              ${quotaMini("月度总量", a.monthly_remaining_pct, a.monthly_used, a.monthly_limit, a.monthly_resets_at, true)}
            </div>
          </div>

          <div class="inspector-card">
            <div class="inspector-title">
              <span>Agent 调度画像</span>
              <button type="button" class="btn btn-primary btn-sm" id="btn-save-profile">保存</button>
            </div>
            <div class="form-group">
              <label>显示名称</label>
              <input type="text" id="acc-alias-input" value="${esc(a.alias)}" />
            </div>
            <div class="form-group">
              <label>能力标签（回车添加）</label>
              <div class="tag-input-wrap" id="acc-tags-box"></div>
            </div>
            <div class="form-group" style="margin-bottom:0;">
              <label>用途说明</label>
              <textarea id="acc-desc-input" rows="3" style="min-height:76px;" placeholder="例如：专攻生图与代码审阅，Agent 调度时会直接读取">${esc(a.description || "")}</textarea>
            </div>
          </div>
        </div>
      </div>
    `;
  }

  // =========================================================================
  // Project Detail (Full-Bleed Editorial Chat Workspace)
  // =========================================================================
  function buildChatMessagesHtml() {
    if (!state.projectHistory) {
      return `<div class="loading-screen" style="min-height:260px;"><span class="boot-spinner"></span></div>`;
    }
    if (state.projectHistory.error) {
      return `<div class="banner banner-err">${esc(state.projectHistory.error)}</div>`;
    }
    const msgs = state.projectHistory.filter(m => (m.content && m.content.trim()) || (m.attachments && m.attachments.length > 0));
    if (msgs.length === 0) {
      return `<div class="row-empty" style="padding:72px 0;">暂无对话记录，可以直接在下方发消息给 Hark</div>`;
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
            <div class="msg-user-time" title="${esc(fmtTime(m.timestamp))}">${fmtRelTime(m.timestamp)}</div>
          </div>
        `;
      }
      const copyId = registerCopy(m.content || "");
      return `
        <div class="msg-row assistant">
          <div class="msg-avatar">H</div>
          <div class="msg-assistant-body">
            <div class="msg-assistant-head">
              <div class="msg-assistant-meta">
                <strong>Hark</strong>
                ${isMsgActive(m) ? `<span class="streaming-pill">生成中</span>` : `<span title="${esc(fmtTime(m.timestamp))}">${fmtRelTime(m.timestamp)}</span>`}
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
    if (!d) return `<div class="loading-screen" style="min-height:300px;"><span class="boot-spinner"></span></div>`;
    const p = d.project;
    const tasks = d.tasks || [];
    const files = d.files || [];

    const bar = `
      <div class="chat-topbar-bar">
        <div class="flex-gap" style="gap:10px;">
          <button class="btn btn-ghost btn-sm" data-open-account="${esc(p.account_id)}">${ICONS.back}${esc(p.account_alias)}</button>
          <div class="seg-tabs">
            <button class="seg-tab ${state.projectTab === "chat" ? "active" : ""}" data-proj-tab="chat">对话</button>
            <button class="seg-tab ${state.projectTab === "tasks" ? "active" : ""}" data-proj-tab="tasks">任务 (${tasks.length})</button>
            <button class="seg-tab ${state.projectTab === "files" ? "active" : ""}" data-proj-tab="files">文件 (${files.length})</button>
          </div>
          ${(p.role_tags || []).map(t => `<span class="tag">${esc(t)}</span>`).join("")}
        </div>
        <div class="flex-gap">
          <button class="btn btn-ghost btn-sm" id="btn-refresh-history">${ICONS.refresh}刷新</button>
          ${p.kind !== "main" ? `
            <div class="dropdown" id="proj-more-menu">
              <button type="button" class="btn btn-icon btn-sm" data-dropdown-toggle="proj-more-menu" title="项目操作">${ICONS.dots}</button>
              <div class="dropdown-menu">
                <button type="button" class="dropdown-item" data-edit-tags="${esc(p.id)}" data-title="${esc(p.title)}" data-current-tags="${esc((p.role_tags||[]).join(","))}">编辑标签</button>
                <button type="button" class="dropdown-item" id="btn-rotate-project">轮换到新项目</button>
                <div class="dropdown-sep"></div>
                <button type="button" class="dropdown-item danger" id="btn-archive-project">${p.archived ? "取消归档" : "归档项目"}</button>
              </div>
            </div>
          ` : ""}
        </div>
      </div>
    `;

    if (state.projectTab === "tasks") {
      return `
        ${bar}
        <div class="content">
          <div class="section-head"><h3 class="section-title">关联任务 <span class="section-count">${tasks.length}</span></h3></div>
          ${renderTaskRowList(tasks)}
        </div>
      `;
    }

    if (state.projectTab === "files") {
      return `
        ${bar}
        <div class="content">
          <div class="section-head"><h3 class="section-title">产出文件 <span class="section-count">${files.length}</span></h3></div>
          <div class="row-list">
            ${files.length === 0 ? `<div class="row-empty">暂无产出文件</div>` :
              files.map(f => `
                <div class="row-item">
                  <div class="row-main">
                    <span class="muted">${ICONS.file}</span>
                    <div class="row-text">
                      <div class="row-title">${esc(f.original_name)}</div>
                      <div class="row-sub"><span>${fmtBytes(f.size_bytes)}</span><span>·</span><span>${fmtTime(f.created_at)}</span></div>
                    </div>
                  </div>
                  <a class="btn btn-sm" href="${esc(f.download_url)}" target="_blank">下载</a>
                </div>
              `).join("")}
          </div>
        </div>
      `;
    }

    const historyHtml = buildChatMessagesHtml();
    return `
      ${bar}
      <div class="chat-viewport">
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

  // =========================================================================
  // Task Detail
  // =========================================================================
  function renderTaskDetail() {
    const d = state.taskDetail;
    if (!d) return `<div class="loading-screen" style="min-height:300px;"><span class="boot-spinner"></span></div>`;
    const t = d.task;
    const events = d.events || [];
    const files = d.files || [];
    const resultBody = t.result_text || t.result_summary || "";
    const resultCopyId = resultBody ? registerCopy(resultBody) : -1;

    return `
      <div class="hero-header">
        <div>
          <div class="flex-gap" style="gap:9px;">
            <strong style="font-size:19px;letter-spacing:-0.025em;">${esc(t.title)}</strong>
            ${statusBadge(t.status)}
          </div>
          <div class="muted mt-8" style="font-size:12.5px;">
            <span class="mono">${esc(t.id)}</span>
            · ${esc(t.assigned_account_alias || "自动路由")}
            ${t.assigned_project_id ? `· <a href="#" class="link-underline" data-open-project="${esc(t.assigned_project_id)}">${esc(t.assigned_project_title)}</a>` : ""}
            · ${fmtTime(t.created_at)}
          </div>
        </div>
        <div class="flex-gap">
          ${(t.status === "failed" || t.status === "cancelled") ? `<button class="btn btn-primary btn-sm" id="btn-retry-task">重试</button>` : ""}
          ${(!["done", "failed", "cancelled"].includes(t.status)) ? `<button class="btn btn-danger btn-sm" id="btn-cancel-task">取消任务</button>` : ""}
        </div>
      </div>

      ${t.error_message ? `<div class="banner banner-err">${esc(t.error_message)}</div>` : ""}

      ${t.status === "awaiting_clarification" ? `
        <div class="banner banner-warn">
          <div style="font-weight:600;color:var(--warn);margin-bottom:8px;">等待澄清</div>
          <div class="mb-12">${renderMarkdown(t.clarification_question)}</div>
          <form id="clarify-form" class="flex-gap">
            <input type="text" id="clarify-input" required placeholder="输入答复继续对话..." style="flex:1;" />
            <button type="submit" class="btn btn-primary">回复</button>
          </form>
        </div>
      ` : ""}

      <div class="split-studio">
        <div>
          ${resultBody ? `
            <div class="panel-box">
              <div class="flex-between mb-12" style="padding-bottom:12px;border-bottom:1px solid var(--border-subtle);">
                <strong style="font-size:13.5px;">返回结果</strong>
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

          <div class="panel-box subtle">
            <div style="font-size:12.5px;font-weight:600;color:var(--ink-2);margin-bottom:10px;">任务简报</div>
            ${renderMarkdown(t.brief)}
          </div>

          ${files.length ? `
            <div class="section-head"><h3 class="section-title">产出文件 <span class="section-count">${files.length}</span></h3></div>
            <div class="row-list">
              ${files.map(f => `
                <div class="row-item">
                  <div class="row-main">
                    <span class="muted">${ICONS.file}</span>
                    <div class="row-text">
                      <div class="row-title">${esc(f.original_name)}</div>
                      <div class="row-sub">${fmtBytes(f.size_bytes)}</div>
                    </div>
                  </div>
                  <a class="btn btn-sm" href="${esc(f.download_url)}" target="_blank">下载</a>
                </div>
              `).join("")}
            </div>
          ` : ""}
        </div>

        <div class="inspector-col">
          <div class="inspector-card">
            <div class="inspector-title"><span>执行时间线</span></div>
            <div class="timeline">
              ${events.map(ev => `
                <div class="timeline-item">
                  <div style="font-weight:550;font-size:12.5px;">${esc(ev.event_type)}</div>
                  <div class="subtext" style="font-size:12px;">${esc(ev.detail)}</div>
                  <div class="timeline-time">${fmtTime(ev.created_at)}</div>
                </div>
              `).join("")}
            </div>
          </div>
        </div>
      </div>
    `;
  }

  // =========================================================================
  // Onboarding (Centered Studio Panel / Full-Width macOS Browser Frame)
  // =========================================================================
  function renderBatchCookieResult(res) {
    const statusMap = {
      imported: ["badge-ok", "已接入"],
      skipped_existing: ["badge-neutral", "已有，跳过"],
      skipped_duplicate: ["badge-neutral", "重复，跳过"],
      failed: ["badge-err", "失败"],
    };
    return `
      <div class="mt-16">
        <div class="section-head">
          <div class="flex-gap">
            <span class="section-title">导入结果</span>
            <span class="badge badge-ok">新增 ${res.imported || 0}</span>
            ${(res.skipped_existing || 0) > 0 ? `<span class="badge badge-neutral">已有跳过 ${res.skipped_existing}</span>` : ""}
            ${(res.skipped_duplicate || 0) > 0 ? `<span class="badge badge-neutral">重复跳过 ${res.skipped_duplicate}</span>` : ""}
            ${(res.failed || 0) > 0 ? `<span class="badge badge-err">失败 ${res.failed}</span>` : ""}
          </div>
          <span class="muted" style="font-size:12px;">共 ${res.total || 0} 条</span>
        </div>
        <div class="row-list">
          ${(res.items || []).map(it => {
            const [cls, lbl] = statusMap[it.status] || ["badge-neutral", it.status];
            const clickable = !!it.account_id;
            return `
              <div class="row-item ${clickable ? "clickable" : ""}" ${clickable ? `data-open-account="${esc(it.account_id)}"` : ""}>
                <div class="row-main">
                  <span class="mono muted" style="font-size:11.5px;min-width:26px;">#${it.line}</span>
                  <div class="row-text">
                    <div class="row-title">${esc(it.account_alias || it.email || "—")}</div>
                    <div class="row-sub">
                      ${it.email && it.account_alias ? `<span>${esc(it.email)}</span><span>·</span>` : ""}
                      <span>${esc(it.message || "")}</span>
                    </div>
                  </div>
                </div>
                <div class="row-meta"><span class="badge ${cls}">${lbl}</span></div>
              </div>
            `;
          }).join("")}
        </div>
      </div>
    `;
  }

  function renderOnboarding() {
    const bs = state.browserStatus || { available: false, active: false };
    const isFullVNC = state.onboardMode === "browser" && bs.active;

    const tabs = `
      <div class="flex-between mb-12" style="margin-bottom:20px;">
        <div class="seg-tabs">
          <button class="seg-tab ${state.onboardMode === "browser" ? "active" : ""}" data-onboard-mode="browser">网页登录</button>
          <button class="seg-tab ${state.onboardMode === "cookie" ? "active" : ""}" data-onboard-mode="cookie">Cookie 批量导入</button>
          <button class="seg-tab ${state.onboardMode === "otp" ? "active" : ""}" data-onboard-mode="otp">邮箱 OTP</button>
        </div>
      </div>
    `;

    if (isFullVNC) {
      return `
        ${tabs}
        <div class="vnc-shell">
          <div class="vnc-bar">
            <div class="flex-gap" style="gap:10px;">
              <span class="vnc-dots"><span class="vnc-dot"></span><span class="vnc-dot"></span><span class="vnc-dot"></span></span>
              <span class="vnc-url-pill">app.hark.com/login</span>
            </div>
            <form id="vnc-paste-form" class="flex-gap" style="flex:1;justify-content:center;min-width:220px;">
              <input type="text" id="vnc-paste-input" placeholder="先点画面输入框，再粘贴邮箱 / 密码 / 验证码点填入" style="height:29px;font-size:12px;flex:1;max-width:340px;" />
              <button type="submit" class="btn btn-sm">填入</button>
              <button type="button" class="btn btn-sm" id="btn-vnc-clip">剪贴板</button>
            </form>
            <button type="button" class="btn btn-danger btn-sm" id="btn-stop-browser">关闭窗口</button>
          </div>
          <iframe class="vnc-frame" src="${esc(bs.vnc_url)}" allow="clipboard-read; clipboard-write"></iframe>
        </div>
      `;
    }

    return `
      <div class="studio-center">
        ${tabs}
        <div class="panel-box">
          ${state.onboardMode === "browser" ? `
            <form id="browser-start-form">
              <div class="form-group">
                <label>账号名称（可选，留空自动按邮箱命名）</label>
                <input type="text" id="brw-alias" placeholder="例如：主力号 / 生图号 / 代码号" />
              </div>
              <button type="submit" class="btn btn-primary" id="btn-start-browser" ${!bs.available ? "disabled" : ""}>
                ${ICONS.globe}${bs.available ? "打开 Hark 登录窗口" : "容器未启用远程浏览器"}
              </button>
            </form>
          ` : state.onboardMode === "cookie" ? `
            <form id="cookie-import-form">
              <div class="form-group">
                <div class="flex-between" style="margin-bottom:5px;">
                  <label style="margin:0;">Session Token / Cookie（每行一条，支持批量）</label>
                  <span class="muted" id="imp-cookie-count" style="font-size:11.5px;">0 条</span>
                </div>
                <textarea id="imp-cookie" rows="7" class="mono" style="min-height:154px;font-size:12.5px;" required placeholder="每行一条 __Secure-hark.session_token 或完整 Cookie 头&#10;支持一次粘贴多条，自动去重并跳过已有账号"></textarea>
              </div>
              <div class="form-group">
                <label>账号名称（可选，仅单条时生效）</label>
                <input type="text" id="imp-alias" placeholder="留空自动按邮箱命名" />
              </div>
              <button type="submit" class="btn btn-primary" id="btn-imp-cookie">校验并导入</button>
            </form>
            ${state.batchCookieResult ? renderBatchCookieResult(state.batchCookieResult) : ""}
          ` : `
            <form id="otp-req-form">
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
            <div style="height:1px;background:var(--border);margin:20px 0;"></div>
            <form id="otp-verify-form">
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
      </div>
    `;
  }

  // =========================================================================
  // API Keys
  // =========================================================================
  function renderKeys() {
    const mcpURL = `${currentOrigin()}/mcp`;
    const apiURL = `${currentOrigin()}/api`;
    const mcpCopyId = registerCopy(mcpURL);
    const apiCopyId = registerCopy(apiURL);
    const newKeyCopyId = state.lastCreatedKey ? registerCopy(state.lastCreatedKey.plaintext) : -1;
    const accName = (id) => {
      if (!id) return "不限账号";
      return state.accounts.find(a => a.id === id)?.alias || id;
    };

    return `
      <div class="endpoint-strip">
        <div class="endpoint-pill">
          <span class="muted" style="font-weight:600;font-size:11.5px;">MCP</span>
          <code>${esc(mcpURL)}</code>
          <button type="button" class="btn btn-ghost btn-sm" data-copy-id="${mcpCopyId}">${ICONS.copy}</button>
        </div>
        <div class="endpoint-pill">
          <span class="muted" style="font-weight:600;font-size:11.5px;">REST</span>
          <code>${esc(apiURL)}</code>
          <button type="button" class="btn btn-ghost btn-sm" data-copy-id="${apiCopyId}">${ICONS.copy}</button>
        </div>
      </div>

      ${state.lastCreatedKey ? `
        <div class="banner banner-ok">
          <div class="flex-between">
            <strong>新密钥已生成（仅显示本次）</strong>
            <button type="button" class="btn btn-sm" data-copy-id="${newKeyCopyId}">${ICONS.copy}复制</button>
          </div>
          <div class="code-box mt-8">${esc(state.lastCreatedKey.plaintext)}</div>
        </div>
      ` : ""}

      <div class="panel-box">
        <div class="flex-between mb-12">
          <strong style="font-size:14px;">新建密钥</strong>
          <div class="flex-gap">
            <button type="button" class="btn btn-ghost btn-sm" data-perm-preset="all">全选</button>
            <button type="button" class="btn btn-ghost btn-sm" data-perm-preset="readonly">仅只读</button>
          </div>
        </div>
        <form id="create-key-form">
          <div class="form-row">
            <div class="form-group">
              <label>密钥名称</label>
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

      <div class="section-head"><h2 class="section-title">已有密钥 <span class="section-count">${state.keys.length}</span></h2></div>
      <div class="row-list">
        ${state.keys.length === 0 ? `<div class="row-empty">暂无 API 密钥</div>` :
          state.keys.map(k => `
            <div class="row-item">
              <div class="row-main">
                ${statusDot(k.revoked ? "expired" : "healthy")}
                <div class="row-text">
                  <div class="flex-gap" style="gap:8px;">
                    <span class="row-title">${esc(k.name)}</span>
                    <span class="tag mono" style="font-size:11px;">${esc(k.prefix)}...</span>
                    <span class="badge badge-neutral" style="font-size:11px;">${esc(accName(k.bound_account_id))}</span>
                  </div>
                  <div class="row-sub" style="margin-top:5px;">
                    ${(k.permissions || []).map(p => `<span class="tag">${esc(permLabel(p))}</span>`).join("")}
                  </div>
                </div>
              </div>
              <div class="row-meta">
                <span class="muted" style="font-size:12px;" title="${esc(fmtTime(k.last_used_at))}">${k.last_used_at ? fmtRelTime(k.last_used_at) : "尚未使用"}</span>
                ${k.revoked
                  ? `<span class="badge badge-err">已吊销</span>`
                  : `<button type="button" class="btn btn-danger btn-sm" data-revoke-key="${esc(k.id)}" data-key-name="${esc(k.name)}">吊销</button>`}
              </div>
            </div>
          `).join("")}
      </div>
    `;
  }

  // =========================================================================
  // Settings (Apple / Linear Grouped Sections)
  // =========================================================================
  function renderSettings() {
    const s = state.settings;
    if (!s) return `<div class="loading-screen" style="min-height:300px;"><span class="boot-spinner"></span></div>`;
    return `
      <form id="settings-form">
        <div class="settings-group">
          <div>
            <h3 class="settings-group-title">服务与连接</h3>
            <p class="settings-group-sub">对外访问地址、Hark 上游端点与默认时区</p>
          </div>
          <div class="settings-rows">
            <div class="settings-row">
              <span class="settings-row-label">公网地址</span>
              <div class="settings-row-control"><input type="text" id="set-public-url" value="${esc(s.public_base_url)}" placeholder="https://hark.example.com" /></div>
            </div>
            <div class="settings-row">
              <span class="settings-row-label">Hark 上游地址</span>
              <div class="settings-row-control"><input type="text" id="set-hark-url" value="${esc(s.hark_base_url)}" /></div>
            </div>
            <div class="settings-row">
              <span class="settings-row-label">时区</span>
              <div class="settings-row-control"><input type="text" id="set-tz" value="${esc(s.timezone)}" /></div>
            </div>
          </div>
        </div>

        <div class="settings-group">
          <div>
            <h3 class="settings-group-title">调度与配额保护</h3>
            <p class="settings-group-sub">控制并发上限、超时重试及剩余额度闸门</p>
          </div>
          <div class="settings-rows">
            <div class="settings-row">
              <span class="settings-row-label">单账号并发上限</span>
              <div class="settings-row-control"><input type="number" min="1" max="10" id="set-conc" value="${s.account_concurrency}" /></div>
            </div>
            <div class="settings-row">
              <span class="settings-row-label">单任务超时（秒）</span>
              <div class="settings-row-control"><input type="number" min="30" id="set-timeout" value="${s.task_timeout_seconds}" /></div>
            </div>
            <div class="settings-row">
              <span class="settings-row-label">失败重试次数</span>
              <div class="settings-row-control"><input type="number" min="0" max="10" id="set-retries" value="${s.max_task_retries}" /></div>
            </div>
            <div class="settings-row">
              <span class="settings-row-label">日额度保留下限 (%)</span>
              <div class="settings-row-control"><input type="number" min="0" max="100" id="set-min-daily" value="${s.quota_min_daily_pct}" /></div>
            </div>
            <div class="settings-row">
              <span class="settings-row-label">月额度保留下限 (%)</span>
              <div class="settings-row-control"><input type="number" min="0" max="100" id="set-min-monthly" value="${s.quota_min_monthly_pct}" /></div>
            </div>
          </div>
        </div>

        <div class="settings-group">
          <div>
            <h3 class="settings-group-title">保活、同步与轮询</h3>
            <p class="settings-group-sub">后台任务巡检频率与附件链接有效期</p>
          </div>
          <div class="settings-rows">
            <div class="settings-row">
              <span class="settings-row-label">保活间隔（分钟）</span>
              <div class="settings-row-control"><input type="number" min="5" id="set-keepalive" value="${s.keepalive_interval_minutes}" /></div>
            </div>
            <div class="settings-row">
              <span class="settings-row-label">项目同步间隔（分钟）</span>
              <div class="settings-row-control"><input type="number" min="1" id="set-sync" value="${s.sync_interval_minutes}" /></div>
            </div>
            <div class="settings-row">
              <span class="settings-row-label">轮询退避（最小 / 最大秒）</span>
              <div class="settings-row-control flex-gap" style="flex-wrap:nowrap;">
                <input type="number" min="1" id="set-poll-min" value="${s.poll_min_seconds}" />
                <input type="number" min="1" id="set-poll-max" value="${s.poll_max_seconds}" />
              </div>
            </div>
            <div class="settings-row">
              <span class="settings-row-label">签名链接有效（分钟）</span>
              <div class="settings-row-control"><input type="number" min="5" id="set-file-ttl" value="${s.file_url_ttl_minutes}" /></div>
            </div>
          </div>
        </div>

        <div class="flex-between" style="justify-content:flex-end;margin-top:16px;padding-bottom:26px;border-bottom:1px solid var(--border);">
          <button type="submit" class="btn btn-primary">保存系统参数</button>
        </div>
      </form>

      <form id="pw-form">
        <div class="settings-group">
          <div>
            <h3 class="settings-group-title">管理员密码</h3>
            <p class="settings-group-sub">修改后其他设备的登录会话将立即失效</p>
          </div>
          <div class="settings-rows">
            <div class="settings-row">
              <span class="settings-row-label">当前密码</span>
              <div class="settings-row-control"><input type="password" id="pw-curr" required /></div>
            </div>
            <div class="settings-row">
              <span class="settings-row-label">新密码（至少 8 位）</span>
              <div class="settings-row-control"><input type="password" id="pw-new" required minlength="8" /></div>
            </div>
            <div class="settings-row" style="justify-content:flex-end;">
              <button type="submit" class="btn btn-primary btn-sm">更新密码</button>
            </div>
          </div>
        </div>
      </form>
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
      <div class="flex-between mb-12">
        <strong style="font-size:15px;">${esc(title)}</strong>
        <button class="btn btn-ghost btn-icon btn-sm" id="modal-close">${ICONS.close}</button>
      </div>
      <p class="subtext" style="margin:0 0 20px;">${esc(message)}</p>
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
        <div class="flex-between mb-12">
          <strong style="font-size:15px;">网页重新登录 · ${esc(alias)}</strong>
          <button class="btn btn-danger btn-sm" id="modal-vnc-close">关闭窗口</button>
        </div>
        <div class="vnc-shell">
          <div class="vnc-bar">
            <span class="vnc-dots"><span class="vnc-dot"></span><span class="vnc-dot"></span><span class="vnc-dot"></span></span>
            <form id="modal-vnc-paste-form" class="flex-gap" style="flex:1;justify-content:center;min-width:220px;">
              <input type="text" id="modal-vnc-paste-input" placeholder="先点画面输入框，再粘贴邮箱 / 密码 / 验证码点填入" style="height:29px;font-size:12px;flex:1;max-width:340px;" />
              <button type="submit" class="btn btn-sm">填入</button>
              <button type="button" class="btn btn-sm" id="modal-vnc-clip">剪贴板</button>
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
      <div class="flex-between mb-12">
        <strong style="font-size:15px;">更新 Cookie · ${esc(alias)}</strong>
        <button class="btn btn-ghost btn-icon btn-sm" id="modal-close">${ICONS.close}</button>
      </div>
      <form id="relogin-form">
        <div class="form-group">
          <label>Session Token / Cookie</label>
          <textarea id="relogin-cookie" class="mono" required></textarea>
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
      <div class="flex-between mb-12">
        <strong style="font-size:15px;">项目标签 · ${esc(projectTitle)}</strong>
        <button class="btn btn-ghost btn-icon btn-sm" id="modal-close">${ICONS.close}</button>
      </div>
      <div class="form-group">
        <label>路由标签</label>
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
      <div class="flex-between mb-12">
        <strong style="font-size:15px;">新建项目 · ${esc(accountAlias)}</strong>
        <button class="btn btn-ghost btn-icon btn-sm" id="modal-close">${ICONS.close}</button>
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
      <div class="flex-between mb-12">
        <strong style="font-size:15px;">轮换到新项目</strong>
        <button class="btn btn-ghost btn-icon btn-sm" id="modal-close">${ICONS.close}</button>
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
  // Main Render & Event Bindings
  // =========================================================================
  function render() {
    copyStore = [];
    const root = $("#app");
    if (!state.initialized) {
      root.innerHTML = renderSetup();
      if ($("#btn-auth-theme")) {
        $("#btn-auth-theme").onclick = () => { applyTheme(state.theme === "dark" ? "light" : "dark"); render(); };
      }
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
      if ($("#btn-auth-theme")) {
        $("#btn-auth-theme").onclick = () => { applyTheme(state.theme === "dark" ? "light" : "dark"); render(); };
      }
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

    const contentCls = state.view === "project" ? "content content-full"
      : state.view === "settings" ? "content content-narrow"
      : "content";

    root.innerHTML = `
      <div class="shell">
        ${renderSidebar()}
        <div class="workspace">
          <header class="topbar">
            <div class="topbar-left">
              <button class="mobile-menu-btn" id="btn-drawer">${ICONS.menu}</button>
              ${renderTopbarTitle()}
            </div>
            <div class="topbar-actions">
              <button class="btn btn-ghost btn-sm" id="btn-refresh">${ICONS.refresh}刷新</button>
            </div>
          </header>
          <main class="${contentCls}">${bodyHtml}</main>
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
        if (ok) {
          const orig = btn.innerHTML;
          if (btn.classList.contains("md-code-copy")) {
            btn.textContent = "已复制";
          } else {
            btn.innerHTML = `${ICONS.check}${btn.textContent.trim() ? "已复制" : ""}`;
          }
          setTimeout(() => { btn.innerHTML = orig; }, 1400);
        } else {
          toast("复制失败", "err");
        }
      };
    });
  }

  function bindEvents() {
    if ($("#btn-drawer")) $("#btn-drawer").onclick = () => { state.drawerOpen = !state.drawerOpen; render(); };
    if ($("#drawer-bg")) $("#drawer-bg").onclick = () => { state.drawerOpen = false; render(); };
    if ($("#btn-theme-toggle")) {
      $("#btn-theme-toggle").onclick = () => {
        applyTheme(state.theme === "dark" ? "light" : "dark");
        render();
      };
    }

    // Dropdown menus
    document.querySelectorAll("[data-dropdown-toggle]").forEach(btn => {
      btn.onclick = (e) => {
        e.stopPropagation();
        const target = document.getElementById(btn.dataset.dropdownToggle);
        document.querySelectorAll(".dropdown.open").forEach(d => { if (d !== target) d.classList.remove("open"); });
        target?.classList.toggle("open");
      };
    });
    document.onclick = () => {
      document.querySelectorAll(".dropdown.open").forEach(d => d.classList.remove("open"));
    };

    document.querySelectorAll("[data-nav]").forEach(el => {
      el.onclick = (e) => {
        if (el.tagName === "A") e.preventDefault();
        navigate(el.dataset.nav);
      };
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

    if ($("#acc-search-input")) {
      const inp = $("#acc-search-input");
      inp.oninput = () => {
        const pos = inp.selectionStart;
        state.accountQuery = inp.value;
        render();
        const nextInp = $("#acc-search-input");
        if (nextInp) {
          nextInp.focus();
          nextInp.setSelectionRange(pos, pos);
        }
      };
    }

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

    // Account Detail inline tag editor (zero-flicker, preserves unsaved alias/description!)
    function renderAccountTagsBox() {
      const box = $("#acc-tags-box");
      if (!box) return;
      box.innerHTML =
        state.accountEditTags.map(t => `<span class="tag">${esc(t)}<button type="button" class="tag-remove" data-rm-acctag="${esc(t)}">×</button></span>`).join("") +
        `<input type="text" id="acc-tag-new" placeholder="生图、coding、审阅..." />`;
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
        confirmModal("移除账号", `确认移除「${a.alias}」？`, "移除", true, async () => {
          await api(`/panel/api/accounts/${encodeURIComponent(a.id)}`, { method: "DELETE" });
          toast("已移除");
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
        ta.style.height = Math.min(ta.scrollHeight, 160) + "px";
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
          await refreshAccountsCache();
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
            btn.textContent = "校验并导入";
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
          toast("系统参数已保存");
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
