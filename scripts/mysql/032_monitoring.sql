-- 手工迁移部署使用。按最终渠道和时间查询最近的调用。
CREATE INDEX idx_usage_channel_created ON usage_logs (channel_id, created_at);
