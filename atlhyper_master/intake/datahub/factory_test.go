package datahub

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/datahub/memory"
)

func TestNewStore_DefaultMemory(t *testing.T) {
	store := NewStore(Config{
		HeartbeatExpire:   30 * time.Second,
		SnapshotRetention: 1 * time.Minute,
	})

	if store == nil {
		t.Fatal("NewStore returned nil")
	}

	if _, ok := store.(*memory.MemoryStore); !ok {
		t.Fatalf("NewStore(empty Type) returned %T, want *memory.MemoryStore", store)
	}
}
