-- 仅供未使用 AutoMigrate 的旧库升级。这里不保存请求或响应正文。
CREATE TABLE IF NOT EXISTS response_refs (
    response_id VARBINARY(191) PRIMARY KEY,
    user_id BIGINT NOT NULL,
    api_key_id BIGINT NOT NULL,
    model VARCHAR(255) NOT NULL,
    actual_model VARCHAR(255) NOT NULL,
    channel_id BIGINT NOT NULL,
    channel_name VARCHAR(64),
    channel_fingerprint VARCHAR(64) NOT NULL,
    request_id VARCHAR(64),
    is_stream BOOLEAN NOT NULL,
    pending BOOLEAN NOT NULL,
    next_poll DATETIME(3) NOT NULL,
    created_at DATETIME(3),
    INDEX idx_response_poll (pending, next_poll),
    INDEX idx_response_refs_created_at (created_at)
);
ALTER TABLE usage_logs
    ADD COLUMN tool_calls JSON NULL,
    ADD COLUMN tool_cost DECIMAL(20,8) NULL;
