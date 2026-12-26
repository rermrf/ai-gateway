-- 手工迁移。NULL 沿用原计费规则，0 表示缓存读取免费。阶梯价保存在现有 tiers JSON 中。
ALTER TABLE model_rates ADD COLUMN cache_read_price DECIMAL(20,8) NULL;
ALTER TABLE usage_logs
    ADD COLUMN cache_read_unit_price DECIMAL(20,8) NULL,
    ADD COLUMN cache_read_cost DECIMAL(28,14) NULL;
