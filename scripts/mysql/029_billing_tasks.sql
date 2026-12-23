-- 手工升级时执行一次。历史用量没有结算 ID，唯一索引允许多个 NULL。
ALTER TABLE usage_logs
    ADD COLUMN settlement_id CHAR(36) NULL,
    ADD UNIQUE KEY uk_usage_settlement (settlement_id);

CREATE TABLE IF NOT EXISTS billing_tasks (
    id CHAR(36) NOT NULL PRIMARY KEY,
    user_id BIGINT NOT NULL,
    request_id VARCHAR(64),
    model VARCHAR(255),
    attempts BIGINT NOT NULL DEFAULT 0,
    last_error VARCHAR(128),
    next_attempt_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL,
    payload JSON NOT NULL,
    KEY idx_billing_due (next_attempt_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
