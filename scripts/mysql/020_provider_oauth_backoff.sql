-- 为 OAuth 凭据刷新增加临时失败指数退避字段（retry_count 与 next_refresh_after）
ALTER TABLE `provider_oauth_credentials`
  ADD COLUMN `retry_count` INT NOT NULL DEFAULT 0 AFTER `last_error`,
  ADD COLUMN `next_refresh_after` DATETIME(3) NULL AFTER `retry_count`;
