-- 仅供手工升级。未采集的历史账号和采购成本保持为空，不按当前绑定或新价格回填。
ALTER TABLE providers ADD COLUMN cost_multiplier DECIMAL(12,6) NULL;
ALTER TABLE usage_logs
    ADD COLUMN subscription_key VARCHAR(64) NULL,
    ADD COLUMN upstream_cost DECIMAL(24,8) NULL,
    ADD COLUMN local_reject BOOLEAN NOT NULL DEFAULT FALSE,
    ADD INDEX idx_usage_subscription_created (subscription_key, created_at);
