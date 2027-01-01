-- 记来源之前的变更（origin 为空串）按记下时就有的依据补上来源，与列表的显示、按来源筛选用同一个取值：
-- HPA 调的扩缩容 → hpa；定时任务起 Job → schedule；Job 跑完 → none（不写来源）；其余 → unknown。
-- 之后写入的变更都带来源，空串不再出现。数据修正，只执行一次

-- +goose Up
UPDATE change_events SET origin = CASE
	WHEN kind = 'scale' AND CASE WHEN json_valid(detail) THEN json_extract(detail, '$.scaledBy') END = 'hpa' THEN 'hpa'
	WHEN kind = 'cronjob_started' THEN 'schedule'
	WHEN kind = 'job_finished' THEN 'none'
	ELSE 'unknown'
END
WHERE origin = '';

-- +goose Down
-- 补上的来源与之后正常记下的分不开，不回退
SELECT 1;
