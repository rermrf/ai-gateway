-- 未启用 AutoMigrate 的旧库手动升级。NULL 和空数组均表示不限制。
ALTER TABLE api_keys
    ADD COLUMN allowed_ips JSON NULL,
    ADD COLUMN allowed_models JSON NULL;
