# Hark Pool — Agent ↔ Hark 多账号调度网关

部署在 VPS 上的单容器 Go 服务，把多个 Hark 账号及其内部 Project 封装为统一的 **MCP (Streamable HTTP)** 与 **REST API** 调度池，供本地 Agent 或主 Hark 远程调度。

- `/mcp`：官方 Go MCP SDK Streamable HTTP 端点（Bearer API Key 鉴权）
- `/api`：REST API 与同域名短时签名文件下载
- `/panel`：内嵌 Web 控制台（零必填环境变量，首次启动设密码即可）

---

## 账号接入方式

### 1. 面板内置网页登录（推荐，手机与电脑通用）
容器内置按需启动的 **Camoufox（Camoucat）+ Xvfb + x11vnc + noVNC**。在面板「接入账号 → 网页登录」点击打开窗口，或账号详情页点「网页重登」：
- 在面板内直接打开真实 `app.hark.com/login` 页面（防检测 Firefox 内核，支持 Google / GitHub / 邮箱登录）；
- 后端通过 Playwright 上下文实时监听 `.hark.com` 的 `__Secure-hark.session_token`，登录完成并经 `GET /api/auth/get-session` 校验后自动 AES-256-GCM 加密写入 SQLite，并**立即销毁浏览器进程**（空闲不占内存）；
- 支持 `Ctrl+V` / `Cmd+V` 及顶栏剪贴板快捷填入（通过 `keyboard.insert_text` 直注入当前焦点输入框）；
- 5 分钟未完成自动超时清理。

### 2. 手动 Cookie 导入（备用）
浏览器登录 `https://app.hark.com` → DevTools → Application → Cookies → 复制 `__Secure-hark.session_token`（或整段 `Cookie:` 请求头），粘贴到「Cookie 导入」。Cookie 使用数据卷自动生成的 `master.key`（权限 `0600`）经 AES-256-GCM 加密存储，任何接口均不回显。

### 3. 邮箱 OTP 登录（备用）
走 Better Auth 官方 `/api/auth/email-otp/send-verification-otp` 与 `/api/auth/sign-in/email-otp`。若触发 Cloudflare Turnstile（`CAPTCHA_REQUIRED`），可在输入框提供浏览器签发的 `x-captcha-response` token，或直接使用网页登录。

---

## 账号定位与用途（供 Agent 调度读取）

在「账号详情」页可自由编辑每个账号的：
- **显示名称（`alias`）**
- **能力标签（`specialty`）**：自由输入任意中文/英文标签（如 `生图`、`coding`、`审阅`、`创意`、`搜集`）
- **用途说明（`description`）**：面向 Agent 的自然语言职责描述

Agent 调用 MCP `pool_status` 或 REST `GET /api/accounts` 时，会直接拿到每个账号的 `alias`、`specialty`、`description`、日/月剩余额度与忙闲状态，从而按需派活。

---

## API 密钥权限说明（自由勾选组合）

API Key 仅存 SHA-256 哈希，创建时可按需自由勾选权限组合（以及可选绑定单个账号）：

| 权限项 | 允许的 MCP 工具 | 允许的 REST 接口 |
|---|---|---|
| `pool:read` | `pool_status`, `list_projects` | `GET /api/pool/status`, `GET /api/accounts`, `GET /api/accounts/{id}/projects` |
| `tasks:dispatch` | `dispatch_task`, `wait_task`, `get_task`, `reply_task`, `cancel_task` | `POST /api/tasks`, `GET /api/tasks/{id}`, `GET /api/tasks/{id}/wait`, `POST /api/tasks/{id}/reply`, `POST /api/tasks/{id}/cancel` |
| `projects:create` | `create_project` | `POST /api/projects` |
| `files:upload` | — | `POST /api/files` |
| `tasks:submit` | `submit_result` | `POST /api/tasks/{id}/submit` |

MCP 服务端会根据每个 Key 的权限动态暴露对应工具列表（无权限的工具不会出现在 `tools/list` 中）。

---

## Agent 接入示例

### 本地 Agent（MCP 客户端）

```json
{
  "mcpServers": {
    "hark-pool": {
      "url": "https://<你的域名>/mcp",
      "headers": {
        "Authorization": "Bearer hk_你的密钥"
      }
    }
  }
}
```

### 主 Hark 连接远程 MCP 话术

在主 Hark 对话中发送：

```text
Connect the Hark Pool remote MCP server at https://<你的域名>/mcp over Streamable HTTP. Open Hark's secure API-key form so I can provide my API key as a Bearer token. Then call the pool_status tool to confirm the connection.
```

### REST API 调用

```bash
# 1. 可选：上传附件（需 files:upload 权限）
curl -sS -X POST https://<你的域名>/api/files \
  -H "Authorization: Bearer hk_你的密钥" \
  -F "file=@./input.pdf"

# 2. 派发任务（需 tasks:dispatch 权限）
curl -sS -X POST https://<你的域名>/api/tasks \
  -H "Authorization: Bearer hk_你的密钥" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "资料搜集",
    "brief": "整理目标主题的核心资料并输出结构化结论",
    "role": "搜集",
    "file_ids": ["fil_xxxx"]
  }'

# 3. 服务端长轮询取结果（单次最长 120s）
curl -sS "https://<你的域名>/api/tasks/tsk_xxxx/wait?timeout_s=90" \
  -H "Authorization: Bearer hk_你的密钥"
```

---

## 部署

```bash
docker run -d \
  --name hark-pool \
  --restart unless-stopped \
  -p 127.0.0.1:8080:8080 \
  -v hark_pool_data:/data \
  ghcr.io/sakuralaaa/hark-pool:latest
```

反代注意事项：
- 关闭代理缓冲（`proxy_buffering off`）并设置 `proxy_read_timeout 180s` 以支持 `wait_task` 长轮询与 noVNC WebSocket；
- 确保反代支持 WebSocket Upgrade（`Upgrade` / `Connection: upgrade`），用于面板内置远程登录窗口；
- 使用 Cloudflare 时建议关闭小黄云（DNS Only），避免 ACME 证书签发 525 及 100s 长轮询超时。
