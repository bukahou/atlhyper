package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type errorGroupRepo struct {
	db      *sql.DB
	dialect database.ErrorGroupDialect
}

func newErrorGroupRepo(db *sql.DB, dialect database.ErrorGroupDialect) *errorGroupRepo {
	return &errorGroupRepo{db: db, dialect: dialect}
}

func (r *errorGroupRepo) UpsertGroup(ctx context.Context, g *database.ErrorGroup) error {
	q, args := r.dialect.UpsertGroup(g)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *errorGroupRepo) ListGroups(ctx context.Context, clusterID string, limit int) ([]*database.ErrorGroup, error) {
	q, args := r.dialect.SelectGroups(clusterID, limit)
	return r.queryGroups(ctx, q, args)
}

func (r *errorGroupRepo) ListSuccessors(ctx context.Context, clusterID, legacyFingerprint string, limit int) ([]*database.ErrorGroup, error) {
	q, args := r.dialect.SelectSuccessors(clusterID, legacyFingerprint, limit)
	return r.queryGroups(ctx, q, args)
}

func (r *errorGroupRepo) ListSplitFrom(ctx context.Context, clusterID, splitFrom string, limit int) ([]*database.ErrorGroup, error) {
	q, args := r.dialect.SelectSplitFrom(clusterID, splitFrom, limit)
	return r.queryGroups(ctx, q, args)
}

func (r *errorGroupRepo) queryGroups(ctx context.Context, q string, args []any) ([]*database.ErrorGroup, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*database.ErrorGroup{}
	for rows.Next() {
		g, err := r.dialect.ScanGroup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (r *errorGroupRepo) GetGroup(ctx context.Context, clusterID, fingerprint string) (*database.ErrorGroup, bool, error) {
	q, args := r.dialect.SelectGroup(clusterID, fingerprint)
	g, err := r.dialect.ScanGroup(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return g, true, nil
}

func (r *errorGroupRepo) SetKnown(ctx context.Context, clusterID, fingerprint, by string, at time.Time) (bool, error) {
	q, args := r.dialect.SetKnown(clusterID, fingerprint, by, at)
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (r *errorGroupRepo) RefreshedUntil(ctx context.Context, clusterID string) (time.Time, bool, error) {
	q, args := r.dialect.SelectRefreshedUntil(clusterID)
	var raw string
	err := r.db.QueryRowContext(ctx, q, args...).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("解析已刷新到的时刻 %q: %w", raw, err)
	}
	return at, true, nil
}

func (r *errorGroupRepo) SetRefreshedUntil(ctx context.Context, clusterID string, at time.Time) error {
	q, args := r.dialect.UpsertRefreshedUntil(clusterID, at)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *errorGroupRepo) OpenEpisode(ctx context.Context, clusterID, fingerprint string) (*database.ErrorGroupEpisode, bool, error) {
	q, args := r.dialect.SelectOpenEpisode(clusterID, fingerprint)
	e, err := r.dialect.ScanEpisode(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return e, true, nil
}

func (r *errorGroupRepo) InsertEpisode(ctx context.Context, e *database.ErrorGroupEpisode) error {
	q, args := r.dialect.InsertEpisode(e)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *errorGroupRepo) FillEpisodeIncident(ctx context.Context, clusterID, fingerprint string, startedAt time.Time, incidentID string) (bool, error) {
	q, args := r.dialect.FillEpisodeIncident(clusterID, fingerprint, startedAt, incidentID)
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (r *errorGroupRepo) AddToEpisode(ctx context.Context, clusterID, fingerprint string, startedAt time.Time, n int64) error {
	q, args := r.dialect.AddToEpisode(clusterID, fingerprint, startedAt, n)
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if affected, err := res.RowsAffected(); err != nil || affected == 0 {
		if err == nil {
			err = errors.New("没有这一回")
		}
		return err
	}
	return nil
}

func (r *errorGroupRepo) CloseQuietEpisodes(ctx context.Context, clusterID string, quietSince time.Time) (int64, error) {
	q, args := r.dialect.CloseQuietEpisodes(clusterID, quietSince)
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *errorGroupRepo) ListEpisodes(ctx context.Context, clusterID, fingerprint string, limit int) ([]*database.ErrorGroupEpisode, error) {
	q, args := r.dialect.SelectEpisodes(clusterID, fingerprint, limit)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*database.ErrorGroupEpisode{}
	for rows.Next() {
		e, err := r.dialect.ScanEpisode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *errorGroupRepo) EpisodeSummaries(ctx context.Context, clusterID string) ([]*database.ErrorEpisodeSummary, error) {
	q, args := r.dialect.SelectEpisodeSummaries(clusterID)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*database.ErrorEpisodeSummary{}
	for rows.Next() {
		s, err := r.dialect.ScanEpisodeSummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *errorGroupRepo) IncidentFingerprints(ctx context.Context, clusterID, incidentID string) ([]string, error) {
	q, args := r.dialect.SelectIncidentFingerprints(clusterID, incidentID)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var fp string
		if err := rows.Scan(&fp); err != nil {
			return nil, err
		}
		out = append(out, fp)
	}
	return out, rows.Err()
}

// DeleteBefore 几条删除放在同一个事务里（先删回合再删种类）
func (r *errorGroupRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }() // 提交后再回滚是空操作
	var total int64
	for _, q := range r.dialect.DeleteBefore() {
		res, err := tx.ExecContext(ctx, q, database.Stamp(before))
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, tx.Commit()
}

var _ database.ErrorGroupRepository = (*errorGroupRepo)(nil)
