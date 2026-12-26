-- 仅供未使用 GORM AutoMigrate 的部署手动升级。历史记录缺少末次有效输出时间，不回填。
ALTER TABLE usage_logs
    ADD COLUMN output_tokens_per_second DOUBLE NULL COMMENT '流式请求首末有效输出之间的平均速度（t/s）';
