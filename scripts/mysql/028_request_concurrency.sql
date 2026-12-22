-- 仅供手工升级。0 表示本层不限制，所有启用的限制同时生效。
ALTER TABLE users ADD COLUMN max_concurrency BIGINT NOT NULL DEFAULT 0;
ALTER TABLE api_keys
    ADD COLUMN max_concurrency BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN admin_max_concurrency BIGINT NOT NULL DEFAULT 0;
