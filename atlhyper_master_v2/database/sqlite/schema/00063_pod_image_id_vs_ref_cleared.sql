-- 删掉把镜像 ID 与镜像引用比成不一致的就地改动记录：from 为空（与模板比出来的）、to 是镜像 ID（sha256:…）、
-- 模板是镜像引用。按现在的规则镜像 ID 只与镜像 ID 比、与引用不比，这种形状的记录不会再产生。
-- 前后都是镜像 ID 的、两边都是引用的照常保留。数据修正，只执行一次

-- +goose Up
DELETE FROM change_events
WHERE kind = 'pod_image_changed'
	AND CASE WHEN json_valid(detail) THEN
		json_type(detail, '$.from') = 'text' AND json_extract(detail, '$.from') = ''
		AND json_type(detail, '$.to') = 'text' AND substr(json_extract(detail, '$.to'), 1, 7) = 'sha256:'
		AND json_type(detail, '$.template') = 'text' AND substr(json_extract(detail, '$.template'), 1, 7) <> 'sha256:'
	ELSE 0 END;

-- +goose Down
-- 删掉的是按旧规则误记的，不回退
SELECT 1;
