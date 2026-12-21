-- 未使用 AutoMigrate 时手动执行。为供应商新增认证方式及 OAuth 加密凭据表。
ALTER TABLE providers
    ADD COLUMN auth_type VARCHAR(24) NOT NULL DEFAULT 'api_key',
    MODIFY COLUMN api_key VARCHAR(512) NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS provider_oauth_credentials (
    provider_id BIGINT PRIMARY KEY,
    provider_type VARCHAR(32) NOT NULL,
    auth_method VARCHAR(24) NOT NULL,
    account_id VARCHAR(128) NOT NULL DEFAULT '',
    email VARCHAR(255) NOT NULL DEFAULT '',
    plan_type VARCHAR(64) NOT NULL DEFAULT '',
    access_token_enc TEXT NOT NULL,
    refresh_token_enc TEXT NOT NULL,
    expires_at DATETIME(3) NOT NULL,
    last_refreshed_at DATETIME(3) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    last_error VARCHAR(512) NOT NULL DEFAULT '',
    created_at DATETIME(3) NULL,
    updated_at DATETIME(3) NULL,
    INDEX idx_provider_oauth_refresh (status, expires_at)
);
