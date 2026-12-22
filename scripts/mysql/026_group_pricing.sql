-- 仅用于手工升级。在 025 之后执行一次，升级时停止旧实例写入。
ALTER TABLE provider_groups
    ADD COLUMN price_multiplier DECIMAL(12,6) NOT NULL DEFAULT 1.000000;
ALTER TABLE response_refs ADD COLUMN pricing JSON NULL;
-- NULL 表示历史记录没有计费快照，不推算或改写原账单。
ALTER TABLE usage_logs
    MODIFY COLUMN model VARCHAR(255),
    ADD COLUMN price_multiplier DECIMAL(12,6) NULL,
    ADD COLUMN input_unit_price DECIMAL(20,8) NULL,
    ADD COLUMN output_unit_price DECIMAL(20,8) NULL,
    ADD COLUMN input_cost DECIMAL(28,14) NULL,
    ADD COLUMN output_cost DECIMAL(28,14) NULL,
    ADD COLUMN base_cost DECIMAL(28,14) NULL;
ALTER TABLE api_keys MODIFY COLUMN used_amount DECIMAL(20,8) DEFAULT 0;
