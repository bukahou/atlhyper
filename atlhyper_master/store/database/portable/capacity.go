package portable

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type CapacityResultDialect struct{}

func (d *CapacityResultDialect) ScanRow(row interface{ Scan(...any) error }) (*database.CapacityResult, error) {
	r := &database.CapacityResult{}
	var at string
	if err := row.Scan(&r.ClusterID, &r.Kind, &r.Key, &at, &r.ResultJSON); err != nil {
		return nil, err
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return nil, fmt.Errorf("capacity_results 的 computed_at %q: %w", at, err)
	}
	r.ComputedAt = t
	return r, nil
}
