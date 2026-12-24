-- Apply once after 029, before starting the new gateway on manually managed schemas.
ALTER TABLE usage_logs
    MODIFY COLUMN request_id VARCHAR(128) NULL,
    ADD COLUMN execution_id VARCHAR(36) NULL,
    ADD COLUMN upstream_request_id VARCHAR(128) NULL,
    ADD INDEX idx_usage_logs_request_id (request_id),
    ADD INDEX idx_usage_logs_execution_id (execution_id),
    ADD INDEX idx_usage_logs_upstream_request_id (upstream_request_id);
ALTER TABLE billing_tasks
    MODIFY COLUMN request_id VARCHAR(128) NULL,
    ADD COLUMN execution_id VARCHAR(36) NULL;
ALTER TABLE response_refs
    MODIFY COLUMN request_id VARCHAR(128) NULL,
    ADD COLUMN execution_id VARCHAR(36) NULL,
    ADD COLUMN upstream_request_id VARCHAR(128) NULL;
