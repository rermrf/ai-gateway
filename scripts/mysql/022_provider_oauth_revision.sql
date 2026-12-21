-- 未启用 AutoMigrate 时执行。历史凭据首次刷新后自动生成独立版本。
ALTER TABLE provider_oauth_credentials
    ADD COLUMN revision VARCHAR(36) NOT NULL DEFAULT '',
    ADD COLUMN refresh_lease_until DATETIME(3) NULL;
