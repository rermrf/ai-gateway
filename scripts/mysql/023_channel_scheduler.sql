-- 手动升级至全渠道调度。原渠道并发上限为 0，原负载均衡组保持粘性关闭。
CREATE TABLE IF NOT EXISTS concurrency_groups (
    id BIGINT AUTO_INCREMENT PRIMARY KEY,
    name VARCHAR(64) NOT NULL UNIQUE,
    max_concurrency BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

ALTER TABLE providers
    ADD COLUMN max_concurrency BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN concurrency_group_id BIGINT NOT NULL DEFAULT 0,
    ADD INDEX idx_providers_concurrency_group_id (concurrency_group_id);

ALTER TABLE provider_oauth_credentials
    ADD COLUMN binding_id VARCHAR(36) NOT NULL DEFAULT '',
    ADD COLUMN organization_id VARCHAR(128) NOT NULL DEFAULT '';

ALTER TABLE load_balance_groups
    MODIFY COLUMN strategy VARCHAR(32) NOT NULL DEFAULT 'round-robin',
    ADD COLUMN sticky_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN sticky_mode VARCHAR(8) NOT NULL DEFAULT '',
    ADD COLUMN sticky_ttl BIGINT NOT NULL DEFAULT 0;

ALTER TABLE usage_logs
    ADD COLUMN sticky_hit BOOLEAN DEFAULT FALSE,
    ADD COLUMN capacity_skips BIGINT DEFAULT 0,
    ADD COLUMN failovers BIGINT DEFAULT 0,
    ADD COLUMN schedule_ms BIGINT DEFAULT 0;

ALTER TABLE response_refs
    ADD COLUMN sticky_hit BOOLEAN DEFAULT FALSE,
    ADD COLUMN capacity_skips BIGINT DEFAULT 0,
    ADD COLUMN failovers BIGINT DEFAULT 0,
    ADD COLUMN schedule_ms BIGINT DEFAULT 0;
