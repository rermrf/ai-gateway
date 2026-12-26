-- 手工迁移在 033 后执行。未配置的写入价格保持 NULL，历史账单不重新结算。
ALTER TABLE model_rates
    ADD COLUMN cache_write_5m_price DECIMAL(20,8) NULL,
    ADD COLUMN cache_write_1h_price DECIMAL(20,8) NULL;
ALTER TABLE usage_logs
    ADD COLUMN cache_write_5m_tokens BIGINT NULL,
    ADD COLUMN cache_write_1h_tokens BIGINT NULL,
    ADD COLUMN cache_write_5m_unit_price DECIMAL(20,8) NULL,
    ADD COLUMN cache_write_1h_unit_price DECIMAL(20,8) NULL,
    ADD COLUMN cache_write_5m_cost DECIMAL(28,14) NULL,
    ADD COLUMN cache_write_1h_cost DECIMAL(28,14) NULL,
    ADD COLUMN claude_prefix_status VARCHAR(16) NULL;
