-- 作业跑完的记录不写「谁改的」：定时任务起的记 schedule，手动建的记 manual，其余记 none。
-- 这之前记下的作业跑完（认不出的 unknown，或更早没记来源的空串）一律改成 none

-- +goose Up
UPDATE change_events SET origin = 'none' WHERE kind = 'job_finished' AND origin IN ('unknown', '');

-- +goose Down
UPDATE change_events SET origin = 'unknown' WHERE kind = 'job_finished' AND origin = 'none';
