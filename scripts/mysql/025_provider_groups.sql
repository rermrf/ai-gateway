-- 在 024 之后执行一次。先停止旧版本实例写入，升级后统一启动。
CREATE TABLE IF NOT EXISTS provider_groups (
 id BIGINT AUTO_INCREMENT PRIMARY KEY,
 name VARCHAR(64) NOT NULL UNIQUE,
 description VARCHAR(255) NOT NULL DEFAULT '',
 enabled BOOLEAN NOT NULL, is_default BOOLEAN NOT NULL,
 max_concurrency BIGINT NOT NULL DEFAULT 0,
 allowed_models JSON NULL,
 created_at DATETIME(3), updated_at DATETIME(3),
 INDEX idx_provider_groups_is_default (is_default)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS provider_group_members (
 group_id BIGINT NOT NULL, provider_id BIGINT NOT NULL,
 PRIMARY KEY(group_id,provider_id), INDEX idx_provider_group_members_provider_id(provider_id)
) ENGINE=InnoDB;
CREATE TABLE IF NOT EXISTS user_provider_groups (
 group_id BIGINT NOT NULL, user_id BIGINT NOT NULL,
 PRIMARY KEY(group_id,user_id), INDEX idx_user_provider_groups_user_id(user_id)
) ENGINE=InnoDB;
CREATE TABLE IF NOT EXISTS bootstrap_steps (name VARCHAR(64) PRIMARY KEY,created_at DATETIME(3)) ENGINE=InnoDB;
ALTER TABLE api_keys ADD COLUMN provider_group_id BIGINT NOT NULL DEFAULT 0, ADD INDEX idx_api_keys_provider_group_id(provider_group_id);
ALTER TABLE routing_rules ADD COLUMN provider_group_id BIGINT NOT NULL DEFAULT 0, ADD INDEX idx_routing_rules_provider_group_id(provider_group_id);
ALTER TABLE load_balance_groups ADD COLUMN provider_group_id BIGINT NOT NULL DEFAULT 0, ADD COLUMN inherit_providers BOOLEAN NOT NULL DEFAULT FALSE, ADD INDEX idx_load_balance_groups_provider_group_id(provider_group_id);
ALTER TABLE usage_logs ADD COLUMN provider_group_id BIGINT NOT NULL DEFAULT 0, ADD COLUMN provider_group_name VARCHAR(64), ADD INDEX idx_usage_logs_provider_group_id(provider_group_id);
ALTER TABLE response_refs ADD COLUMN provider_group_id BIGINT NOT NULL DEFAULT 0, ADD COLUMN provider_group_name VARCHAR(64), ADD INDEX idx_response_refs_provider_group_id(provider_group_id);
START TRANSACTION;
INSERT INTO bootstrap_steps(name,created_at) VALUES ('provider_groups_v1',NOW(3));
INSERT INTO provider_groups(name,enabled,is_default,created_at,updated_at) VALUES ('默认分组',TRUE,TRUE,NOW(3),NOW(3));
SET @default_provider_group=LAST_INSERT_ID();
INSERT INTO provider_group_members(group_id,provider_id) SELECT @default_provider_group,id FROM providers;
INSERT INTO user_provider_groups(group_id,user_id) SELECT @default_provider_group,id FROM users;
UPDATE api_keys SET provider_group_id=@default_provider_group WHERE provider_group_id=0;
UPDATE response_refs SET provider_group_id=@default_provider_group,provider_group_name='默认分组' WHERE provider_group_id=0;
COMMIT;
