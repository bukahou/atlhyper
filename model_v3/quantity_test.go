package model_v3

import "testing"

// K8s 认的写法都认：二进制与十进制单位（含小写 k 与 P / E）、毫、微、纳、指数；认不出的不当 0
func TestParseMemory(t *testing.T) {
	for in, want := range map[string]int64{
		"": 0, "0": 0, "1073741824": 1 << 30, "512Ki": 512 << 10, "512Mi": 512 << 20, "1.5Gi": 3 << 29, "2Ti": 2 << 40, "1Pi": 1 << 50, "1Ei": 1 << 60,
		"65536k": 65_536_000, "129M": 129_000_000, "2G": 2_000_000_000, "1T": 1e12, "1P": 1e15, "1E": 1e18,
		"129e6": 129_000_000, "1e9": 1_000_000_000, "128974848000m": 128_974_848, " 1Gi ": 1 << 30,
	} {
		if got, ok := ParseMemory(in); !ok || got != want {
			t.Errorf("ParseMemory(%q) = %d、%v，应为 %d", in, got, ok, want)
		}
	}
}

func TestParseCPU(t *testing.T) {
	for in, want := range map[string]int64{
		"": 0, "0": 0, "2": 2000, "1.5": 1500, "0.29": 290, "100m": 100, "250000u": 250, "123456789n": 123, "999999n": 0, "1k": 1_000_000, "2e3": 2_000_000,
	} {
		if got, ok := ParseCPU(in); !ok || got != want {
			t.Errorf("ParseCPU(%q) = %d、%v，应为 %d", in, got, ok, want)
		}
	}
}

func TestParseQuantity_UnknownIsNotZero(t *testing.T) {
	for _, in := range []string{"abc", "12 Gi", "64GB", "1K", "2e3m", "1.2.3"} {
		if v, ok := ParseMemory(in); ok || v != 0 {
			t.Errorf("ParseMemory(%q) = %d、%v，应认不出", in, v, ok)
		}
		if v, ok := ParseCPU(in); ok || v != 0 {
			t.Errorf("ParseCPU(%q) = %d、%v，应认不出", in, v, ok)
		}
	}
}

func TestSameQuantity(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"1Gi", "1024Mi", true},
		{"65536k", "65536000", true},
		{"64M", "64000k", true},
		{"1", "1000m", true},
		{"1500u", "2m", true}, // K8s 存的时候向上取到毫
		{"1Gi", "1G", false},
		{"1P", "65536k", false},
		{"250m", "1k", false},
		{"64GB", "64GB", true},
		{"64GB", "32GB", false}, // 两个都认不出：写法不同就不算相同
		{"64GB", "64G", false},
		{"", "", true},
		{"", "0", false}, // 没写与写了 0 不是一回事
	} {
		if got := SameQuantity(tc.a, tc.b); got != tc.want {
			t.Errorf("SameQuantity(%q, %q) = %v，应为 %v", tc.a, tc.b, got, tc.want)
		}
	}
}
