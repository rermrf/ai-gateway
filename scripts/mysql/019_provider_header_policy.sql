-- 未启用 AutoMigrate 时执行。已有渠道保留 NULL，沿用最小透传策略。
ALTER TABLE providers ADD COLUMN header_policy JSON NULL;
