PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS accounts (
    id TEXT PRIMARY KEY,
    alias TEXT UNIQUE NOT NULL,
    role TEXT NOT NULL DEFAULT 'worker',
    specialty TEXT NOT NULL DEFAULT '[]',
    description TEXT NOT NULL DEFAULT '',
    email TEXT NOT NULL DEFAULT '',
    hark_user_id TEXT NOT NULL DEFAULT '',
    main_conversation_id TEXT NOT NULL DEFAULT '',
    cookie_ciphertext BLOB NOT NULL,
    cookie_nonce BLOB NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    status_message TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 1,
    plan_name TEXT NOT NULL DEFAULT '',
    daily_used INTEGER NOT NULL DEFAULT 0,
    daily_limit INTEGER NOT NULL DEFAULT 0,
    daily_remaining_pct INTEGER NOT NULL DEFAULT 100,
    daily_resets_at TEXT NOT NULL DEFAULT '',
    monthly_used INTEGER NOT NULL DEFAULT 0,
    monthly_limit INTEGER NOT NULL DEFAULT 0,
    monthly_remaining_pct INTEGER NOT NULL DEFAULT 100,
    monthly_resets_at TEXT NOT NULL DEFAULT '',
    last_keepalive_at INTEGER,
    last_sync_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS projects (
    id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    hark_conversation_id TEXT NOT NULL,
    title TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'project',
    role_tags TEXT NOT NULL DEFAULT '[]',
    archived INTEGER NOT NULL DEFAULT 0,
    busy_task_id TEXT NOT NULL DEFAULT '',
    message_count INTEGER NOT NULL DEFAULT 0,
    task_count INTEGER NOT NULL DEFAULT 0,
    last_task_at INTEGER,
    last_synced_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE(account_id, hark_conversation_id)
);

CREATE INDEX IF NOT EXISTS idx_projects_account ON projects(account_id);

CREATE TABLE IF NOT EXISTS tasks (
    id TEXT PRIMARY KEY,
    idempotency_key TEXT UNIQUE,
    source TEXT NOT NULL,
    title TEXT NOT NULL,
    brief TEXT NOT NULL,
    requested_account TEXT NOT NULL DEFAULT '',
    requested_project TEXT NOT NULL DEFAULT '',
    requested_role TEXT NOT NULL DEFAULT '',
    priority INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'queued',
    assigned_account_id TEXT REFERENCES accounts(id) ON DELETE SET NULL,
    assigned_project_id TEXT REFERENCES projects(id) ON DELETE SET NULL,
    hark_conversation_id TEXT NOT NULL DEFAULT '',
    last_user_message_id TEXT NOT NULL DEFAULT '',
    last_assistant_message_id TEXT NOT NULL DEFAULT '',
    result_source TEXT NOT NULL DEFAULT '',
    result_summary TEXT NOT NULL DEFAULT '',
    result_text TEXT NOT NULL DEFAULT '',
    clarification_question TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    retry_count INTEGER NOT NULL DEFAULT 0,
    timeout_seconds INTEGER NOT NULL DEFAULT 1800,
    input_file_ids TEXT NOT NULL DEFAULT '[]',
    output_file_ids TEXT NOT NULL DEFAULT '[]',
    created_at INTEGER NOT NULL,
    dispatched_at INTEGER,
    started_at INTEGER,
    completed_at INTEGER,
    updated_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_tasks_status_priority ON tasks(status, priority DESC, created_at ASC);
CREATE INDEX IF NOT EXISTS idx_tasks_project ON tasks(assigned_project_id);
CREATE INDEX IF NOT EXISTS idx_tasks_account ON tasks(assigned_account_id);

CREATE TABLE IF NOT EXISTS task_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_task_events_task ON task_events(task_id, id ASC);

CREATE TABLE IF NOT EXISTS files (
    id TEXT PRIMARY KEY,
    task_id TEXT REFERENCES tasks(id) ON DELETE SET NULL,
    project_id TEXT REFERENCES projects(id) ON DELETE SET NULL,
    account_id TEXT REFERENCES accounts(id) ON DELETE SET NULL,
    direction TEXT NOT NULL DEFAULT 'upload',
    original_name TEXT NOT NULL,
    stored_name TEXT NOT NULL,
    media_type TEXT NOT NULL DEFAULT 'application/octet-stream',
    size_bytes INTEGER NOT NULL DEFAULT 0,
    sha256 TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_files_task ON files(task_id);
CREATE INDEX IF NOT EXISTS idx_files_project ON files(project_id);

CREATE TABLE IF NOT EXISTS api_keys (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    prefix TEXT NOT NULL,
    key_hash TEXT UNIQUE NOT NULL,
    scope TEXT NOT NULL DEFAULT 'custom',
    permissions TEXT NOT NULL DEFAULT '[]',
    bound_account_id TEXT REFERENCES accounts(id) ON DELETE SET NULL,
    revoked INTEGER NOT NULL DEFAULT 0,
    last_used_at INTEGER,
    created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS admin_sessions (
    token_hash TEXT PRIMARY KEY,
    expires_at INTEGER NOT NULL,
    created_at INTEGER NOT NULL
);
