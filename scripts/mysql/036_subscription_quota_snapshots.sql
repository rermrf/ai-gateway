-- 仅保存订阅归属摘要及各窗口最后一次有效观测。时间为 Unix 纳秒，reset_ns = 0 表示未知。
CREATE TABLE IF NOT EXISTS subscription_quota_snapshots (
    subscription_key CHAR(64) NOT NULL,
    window_type VARCHAR(8) NOT NULL,
    observed_ns BIGINT NOT NULL,
    reset_ns BIGINT NOT NULL,
    used_percent DOUBLE NOT NULL,
    source VARCHAR(16) NOT NULL,
    PRIMARY KEY (subscription_key, window_type)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
