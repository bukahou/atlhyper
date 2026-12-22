package convert

import "testing"

func TestBytesText_BinaryUnits(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0 B"}, {512, "512 B"}, {1536, "1.5 KiB"}, {16 << 20, "16 MiB"}, {3 << 29, "1.5 GiB"}, {454 << 30, "454 GiB"},
	}
	for _, c := range cases {
		if got := BytesText(c.in); got != c.want {
			t.Errorf("BytesText(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestMemoryUsageText_FromK8sQuantity(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""}, {"262144Ki", "256 MiB"}, {"2097152Ki", "2 GiB"}, {"128Mi", "128 MiB"}, {"1Gi", "1 GiB"}, {"65536", "64 KiB"}, {"abc", "abc"},
		{"65536k", "62.5 MiB"}, {"1Pi", "1 PiB"}, {"64GB", "64GB"},
	}
	for _, c := range cases {
		if got := MemoryUsageText(c.in); got != c.want {
			t.Errorf("MemoryUsageText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCPUUsageText(t *testing.T) {
	cases := []struct{ in, want string }{{"", ""}, {"100m", "100m"}, {"1500m", "1.50"}, {"123456789n", "123m"}, {"250000u", "250m"}, {"2", "2.00"}, {"half", "half"}}
	for _, c := range cases {
		if got := CPUUsageText(c.in); got != c.want {
			t.Errorf("CPUUsageText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
