package machine

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// 外面的服务的命名空间，K8s 里建不出来；拆得回应用自己写的
func TestOutsideNamespace(t *testing.T) {
	k8s := regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	for declared, back := range map[string]string{"": "", "  ": "", "shop": "shop", "a/b": "a_b", "default": "default", strings.Repeat("命", 40): strings.Repeat("命", 21), "x\xff": "x_"} {
		ns := OutsideNamespaceOf(declared)
		if k8s.MatchString(ns) || !IsOutside(ns) || strings.Contains(ns, "/") || !utf8.ValidString(ns) {
			t.Errorf("%q → %q：K8s 里可能有、认不回，或拆不开实体键", declared, ns)
		}
		if got := DeclaredNamespace(ns); got != back {
			t.Errorf("%q 拆回 %q，要 %q", declared, got, back)
		}
	}
	for _, ns := range []string{"", "shop", "outside", "_outsider", "_none"} {
		if IsOutside(ns) || DeclaredNamespace(ns) != ns {
			t.Errorf("%q 不是外面的", ns)
		}
	}
}
