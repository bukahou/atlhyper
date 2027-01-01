package updates

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/machine"
)

// Load 主控起来时读回来：换到一半的接着等，在等的接着排
func (b *Book) Load(ctx context.Context) error {
	rows, err := b.repo.ListLive(ctx)
	if err != nil {
		return fmt.Errorf("读机器的更新: %w", err)
	}
	clusters, err := b.repo.ListAuto(ctx)
	if err != nil {
		return fmt.Errorf("读哪几个集群自动更新: %w", err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, r := range rows {
		b.latest[r.MachineID] = Update{ID: r.ID, Version: r.Version, From: r.From, By: r.AskedBy, AskedAt: r.AskedAt, Phase: Phase(r.Phase), PhaseAt: r.PhaseAt, Reason: machine.UpdateReason(r.Reason)}
	}
	for _, id := range clusters {
		b.auto[id] = true
	}
	return nil
}

func (b *Book) save(ctx context.Context, changes map[string]Update, remove ...string) error {
	if len(changes) == 0 && len(remove) == 0 {
		return nil
	}
	rows := make([]*database.MachineUpdate, 0, len(changes))
	for id, u := range changes {
		rows = append(rows, &database.MachineUpdate{MachineID: id, ID: u.ID, Version: u.Version, From: u.From, AskedBy: u.By, AskedAt: u.AskedAt, Phase: string(u.Phase), PhaseAt: u.PhaseAt, Reason: string(u.Reason)})
	}
	if err := b.repo.Save(ctx, rows, remove); err != nil {
		return err
	}
	for id, u := range changes {
		b.latest[id] = u
	}
	for _, id := range remove {
		delete(b.latest, id)
	}
	return nil
}

func (b *Book) stamp() time.Time { return b.now().UTC().Truncate(time.Second) }

func newUpdateID() (string, error) {
	id := make([]byte, 8)
	if _, err := rand.Read(id); err != nil {
		return "", err
	}
	return hex.EncodeToString(id), nil
}
