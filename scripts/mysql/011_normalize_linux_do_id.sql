-- 旧版全字段更新可能将未绑定用户的 LinuxDo ID 从 NULL 写为 0。
-- 保留唯一索引和所有非零绑定；可重复执行。
UPDATE users SET linux_do_id = NULL WHERE linux_do_id = 0;
