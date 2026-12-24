-- 手工管理表结构时在 030 后执行一次。旧的待轮询任务允许没有追踪上下文。
ALTER TABLE response_refs ADD COLUMN trace_parent VARCHAR(55) NULL;
