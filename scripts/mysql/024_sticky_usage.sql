-- 在 023 之后手工升级。全局偏好复用 system_settings，NULL 代表继承全局最大绑定时长。
ALTER TABLE load_balance_groups
    ADD COLUMN sticky_scope VARCHAR(12) NOT NULL DEFAULT '',
    ADD COLUMN sticky_max_lifetime BIGINT NULL;

ALTER TABLE usage_logs
    ADD COLUMN shared_key VARCHAR(80) NULL,
    ADD COLUMN recorded_at DATETIME(3) NULL,
    ADD INDEX idx_usage_logs_recorded_at (recorded_at);

ALTER TABLE response_refs ADD COLUMN shared_key VARCHAR(80) NULL;
