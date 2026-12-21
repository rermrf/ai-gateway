-- 仅供没有运行 GORM AutoMigrate 的旧数据库手动升级。历史记录保留 NULL。
ALTER TABLE usage_logs
    ADD COLUMN api_key_name VARCHAR(64) NULL,
    ADD COLUMN api_key_masked VARCHAR(32) NULL,
    ADD COLUMN channel_id BIGINT NULL,
    ADD COLUMN channel_name VARCHAR(64) NULL,
    ADD COLUMN reasoning_effort VARCHAR(32) NULL,
    ADD COLUMN thinking_mode VARCHAR(16) NULL,
    ADD COLUMN thinking_budget BIGINT NULL,
    ADD COLUMN cached_tokens BIGINT NULL,
    ADD COLUMN cache_write_tokens BIGINT NULL,
    ADD COLUMN first_token_ms BIGINT NULL,
    ADD COLUMN is_stream BOOLEAN NULL,
    ADD COLUMN error_message VARCHAR(256) NULL;
