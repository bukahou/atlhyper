-- 复盘草稿依据什么起草的：draft_evidence_at 按几点的情况（开始取材料的时刻），draft_report_id 依据哪一份调查报告（没有为 0）；
-- edited 现在的正文有没有人写过或改过（重新起草要先确认才换掉）。
-- 改版前的稿不知道依据（两列为空 / 0，按起草完的时刻算）；人写的、起草之后又保存过的按改过算。

-- +goose Up
ALTER TABLE incident_postmortems ADD COLUMN draft_evidence_at TEXT NOT NULL DEFAULT '';
ALTER TABLE incident_postmortems ADD COLUMN draft_report_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE incident_postmortems ADD COLUMN edited INTEGER NOT NULL DEFAULT 0;
UPDATE incident_postmortems SET edited = 1 WHERE status = 'draft' AND (drafted_at = '' OR updated_at > drafted_at);

-- +goose Down
ALTER TABLE incident_postmortems DROP COLUMN edited;
ALTER TABLE incident_postmortems DROP COLUMN draft_report_id;
ALTER TABLE incident_postmortems DROP COLUMN draft_evidence_at;
