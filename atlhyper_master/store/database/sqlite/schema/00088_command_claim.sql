-- 指令交给 Agent 之前先在历史里记为执行中（running），「等待中」（pending）从此只表示还没被取走，能撤回。
-- 之前交出去时历史仍写着等待中：升级时留在等待中的分不清交没交出去，一律按已取走算（之后没有结果的记结果未知，不当成没执行）。
-- 按指令号找方案（撤回、交给 Agent 之前核对）用的索引一并加上。

-- +goose Up
UPDATE command_history SET status = 'running' WHERE status = 'pending';
CREATE INDEX idx_action_plan_steps_command ON action_plan_steps(command_id);

-- +goose Down
DROP INDEX idx_action_plan_steps_command;
