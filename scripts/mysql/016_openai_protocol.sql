-- 未使用 AutoMigrate 时手动执行。已有渠道保留 Chat Completions 行为。
ALTER TABLE providers ADD COLUMN openai_protocol VARCHAR(24) NOT NULL DEFAULT 'auto';
