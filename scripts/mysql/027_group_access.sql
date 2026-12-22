-- 手工升级时在 026 之后执行一次，暂停旧版本写入。自动迁移的实例无需运行本脚本。
ALTER TABLE provider_groups ADD COLUMN access_mode VARCHAR(16) NOT NULL DEFAULT 'exclusive';
ALTER TABLE users ADD COLUMN restrict_public_groups BOOLEAN NOT NULL DEFAULT FALSE;

START TRANSACTION;
INSERT INTO bootstrap_steps(name,created_at) VALUES ('provider_group_access_v1',NOW(3));
SET @public_default = (SELECT id FROM provider_groups WHERE is_default=TRUE AND enabled=TRUE);
-- 旧版未被授予默认组的用户仍仅可访问原有白名单。其余旧分组保留专属授权。
UPDATE users u LEFT JOIN user_provider_groups a ON a.user_id=u.id AND a.group_id=@public_default
    SET u.restrict_public_groups=TRUE WHERE a.user_id IS NULL;
UPDATE provider_groups SET access_mode='public' WHERE id=@public_default;
DELETE FROM user_provider_groups WHERE group_id=@public_default;
COMMIT;
