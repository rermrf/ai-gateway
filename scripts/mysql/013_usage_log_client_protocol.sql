-- 供未使用 AutoMigrate 的部署手动升级。旧记录只知道上游协议，保留入口协议为空。
ALTER TABLE usage_logs ADD COLUMN client_protocol VARCHAR(32) NULL;
