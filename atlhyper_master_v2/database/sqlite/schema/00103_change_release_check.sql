-- 一次发布之后有没有变差：后台算好的前后对比（model.ReleaseCheck 的 JSON），跟着那条发布存。'{}' = 记下了、还没算；空串 = 以前的发布、别的种类，没有这一项

-- +goose Up
ALTER TABLE change_events ADD COLUMN release_check TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE change_events DROP COLUMN release_check;
