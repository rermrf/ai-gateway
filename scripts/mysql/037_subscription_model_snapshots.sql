-- 仅保存经过筛选的模型能力、观测时间和错误分类。scope_key 为订阅与上游配置的摘要。
CREATE TABLE IF NOT EXISTS subscription_model_snapshots (
    scope_key CHAR(64) NOT NULL PRIMARY KEY,
    payload JSON NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
