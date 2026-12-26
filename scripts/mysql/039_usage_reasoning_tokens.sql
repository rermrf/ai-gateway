-- 仅供不使用 GORM AutoMigrate 的部署手动升级。历史行保留 NULL，不改写用量和账单。
ALTER TABLE usage_logs
    ADD COLUMN reasoning_tokens BIGINT NULL COMMENT '上游报告的推理 Token，包含在输出用量中',
    ADD COLUMN output_tokens_reported BOOLEAN NULL COMMENT '输出用量由上游报告，历史来源未知为 NULL';
