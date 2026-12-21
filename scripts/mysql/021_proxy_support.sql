-- 支持全局代理持久化配置与单渠道独立代理
ALTER TABLE `providers`
  ADD COLUMN `proxy_mode` VARCHAR(16) NOT NULL DEFAULT 'global' AFTER `base_url`,
  ADD COLUMN `proxy_url` VARCHAR(512) NOT NULL DEFAULT '' AFTER `proxy_mode`;

CREATE TABLE IF NOT EXISTS `system_settings` (
  `setting_key` VARCHAR(64) NOT NULL,
  `setting_value` TEXT NOT NULL,
  `updated_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`setting_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
