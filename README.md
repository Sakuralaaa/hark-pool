# Hark 三账号 MCP 调度池 (Go)

部署在 VPS 上的单容器云端调度池，将三个 Hark 账号（Gmail / QQ / GitHub）组织为带项目隔离的多智能体池：
- `/mcp`：官方 Go MCP SDK Streamable HTTP 端点，供主 Hark 指挥官远程派活，以及 Worker 提交结构化结果。
- `/api`：Bearer 鉴权 REST API 与短时签名文件下载，供本地主 Agent 派活和附件传输。
- `/panel`：内嵌 Web 管理面板，零环境变量启动，首次打开进入初始化向导，全部配置存 SQLite。

## 快速启动

### Docker Compose（推荐）

```bash
docker compose up -d --build
```

前面挂 Nginx / Caddy / Cloudflare Tunnel 做 HTTPS 反代到 `http://127.0.0.1:8080`（确保 `/mcp` 关闭代理缓冲 `proxy_buffering off` 并设置较长读超时 `proxy_read_timeout 180s` 以支持 `wait_task` 长轮询）。

首次访问 `https://<你的域名>/panel/`：
1. 设置管理员密码与公网域名（Cookie 加密密钥已在 `/data/master.key` 自动生成，权限 `0600`）。
2. 在「接入与登录」页导入 Gmail / QQ / GitHub 账号的 `__Secure-hark.session_token`（或使用邮箱 OTP 登录），系统自动验证 session、拉取日/月额度并同步项目列表。
3. 在各账号详情页给项目打角色标签（如 `research`、`writing`、`code`、`image`）。
4. 在「API Keys」页分别生成 `commander`（主 Hark MCP）、`local`（本地 Agent）、`worker_submit`（可选，Worker 结构化交差）密钥。

### 本地源码运行

```bash
go run ./cmd/server
# 默认监听 http://0.0.0.0:8080，数据保存在 ./data
```

## 主 Hark 连接远程 MCP 话术

在主 Hark（Gmail 号）聊天中输入（将域名替换为你的实际域名）：

```text
Connect the Hark Pool remote MCP server at https://pool.example.com/mcp over Streamable HTTP. Open Hark's secure API-key form so I can provide my commander API key as a Bearer token. Then call the pool_status tool to confirm the connection.
```

## 本地 Agent curl 派活示例

```bash
# 1. 派发调研任务
curl -sS -X POST https://pool.example.com/api/tasks \
  -H "Authorization: Bearer hk_loc_..." \
  -H "Content-Type: application/json" \
  -d '{
    "title": "竞品调研",
    "brief": "调研 2026 年主流 AI coding CLI 对比，给出表格与结论",
    "account": "qq",
    "role": "research"
  }'

# 2. 长轮询等待结果（最多 120s，未完成可继续用同一 task_id 轮询）
curl -sS "https://pool.example.com/api/tasks/tsk_xxxxxx/wait?timeout_s=90" \
  -H "Authorization: Bearer hk_loc_..."
```

## Nginx 反代参考片段

```nginx
server {
    listen 443 ssl http2;
    server_name pool.example.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_buffering off;
        proxy_read_timeout 180s;
    }
}
```
