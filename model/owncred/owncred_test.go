package owncred

import "testing"

func TestIsValue(t *testing.T) {
	for _, c := range []struct {
		name, value string
		want        bool
	}{
		{"MASTER_ENCRYPTION_KEY", "k", true},
		{"MASTER_DB_DSN", "tester:test-only-password@tcp(127.0.0.1:3306)/atlhyper", true},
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

// 名字很常见的几个只在自己的 Pod 上算：别的应用写着的照给
func TestIsValueInOwnPod(t *testing.T) {
	for _, name := range []string{"CLICKHOUSE_PASSWORD", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		if IsValue(name, "placeholder") || !IsValueInOwnPod(name, "placeholder") || IsValueInOwnPod(name, "") {
			t.Errorf("%s：别处 = %v，自己的 Pod 上 = %v", name, IsValue(name, "placeholder"), IsValueInOwnPod(name, "placeholder"))
		}
	}
	if !IsValueInOwnPod("AGENT_MASTER_TOKEN", "placeholder") || IsValueInOwnPod("MASTER_TIMEZONE", "UTC") {
		t.Error("其余与 IsValue 相同")
	}
}
