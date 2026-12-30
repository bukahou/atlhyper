package machine

import (
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/util/validation"
)

func TestValidateName(t *testing.T) {
	for name, want := range map[string]bool{
		"backup-01": true, "a": true, "db.example": true, "10-0-0-5": true, strings.Repeat("a", 63): true,
		"": false, "Backup": false, "-a": false, "a-": false, "a_b": false, "a/b": false, "a b": false, "机器": false, "a\n": false, strings.Repeat("a", 64): false,
	} {
		if got := ValidateName(name) == nil; got != want {
			t.Errorf("%q 收不收 = %v，要 %v", name, got, want)
		}
	}
}

// 主机标识不可能是一台节点的名字：K8s 自己就不收
func TestHostID_NeverANodeName(t *testing.T) {
	id := HostID("backup-01")
	if len(validation.IsDNS1123Subdomain(id)) == 0 {
		t.Errorf("%q 可以当节点名", id)
	}
	if name, ok := NameOfHost(id); !ok || name != "backup-01" {
		t.Errorf("%q 取回的名字 %q %v", id, name, ok)
	}
	if name, ok := NameOfHost("node-1"); ok {
		t.Errorf("节点被当成机器 %q", name)
	}
}
