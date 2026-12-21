-- 仅供未启用 AutoMigrate 的旧库手动升级。NULL 表示没有阶梯或历史记录未计量。
ALTER TABLE model_rates ADD COLUMN tiers JSON NULL;
ALTER TABLE usage_logs
    ADD COLUMN tier_above_tokens BIGINT NULL,
    ADD COLUMN cost DECIMAL(20,8) NULL;
