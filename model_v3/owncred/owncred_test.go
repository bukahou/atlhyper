package owncred

import "testing"

func TestIsValue(t *testing.T) {
	for _, c := range []struct {
		name, value string
		want        bool
	}{
		{"MASTER_ENCRYPTION_KEY", "k", true},
		{"MASTER_ENCRYPTION_PREVIOUS_KEYS", "", false},
		{"AGENT_MASTER_TOKEN", "t", true},
		{"MASTER_TIMEZONE", "Asia/Tokyo", false},
		{"DB_PASSWORD", "x", false}, // 别的应用的
		{"AGENT_CLICKHOUSE_ENDPOINT", "clickhouse://127.0.0.1:9000", false},
		{"AGENT_CLICKHOUSE_ENDPOINT", "clickhouse://reader@db:9000", false},
		{"AGENT_CLICKHOUSE_ENDPOINT", "clickhouse://reader:$(CLICKHOUSE_PASSWORD)@db:9000", false},
		{"AGENT_CLICKHOUSE_ENDPOINT", "clickhouse://reader:placeholder@db:9000/x", true},
		{"AGENT_CLICKHOUSE_ENDPOINT", "clickhouse://db:9000/x?password=placeholder", true},
		{"AGENT_CLICKHOUSE_ENDPOINT", "db:9000", false},
		{"UPSTREAM", "http://u:placeholder@db", false}, // 别的应用的地址不归这里管
	} {
		if got := IsValue(c.name, c.value); got != c.want {
			t.Errorf("IsValue(%s, %q) = %v, want %v", c.name, c.value, got, c.want)
		}
	}
}
