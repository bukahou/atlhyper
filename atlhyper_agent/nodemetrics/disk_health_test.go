package nodemetrics

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/pmetric"

	"AtlHyper/atlhyper_agent/diskhealth"
	"AtlHyper/atlhyper_agent/nodemetrics/readset"
	"AtlHyper/model_v3/metrics"
)

// 外面的机器送来的，主控只收名单里的：漏了一个，那一样就没有了
func TestDiskHealth_EveryNameIsTakenIn(t *testing.T) {
	number, ratio := uint64(1), 0.5
	disk := diskhealth.Disk{Device: "sda", Kind: diskhealth.SSD, Unread: diskhealth.Refused, Health: &diskhealth.Health{EnduranceUsed: &ratio, BytesWritten: &number, BytesRead: &number,
		PowerOnHours: &number, Celsius: &ratio, SpareLeft: &ratio, SpareLimit: &ratio, Reallocated: &number, Pending: &number, Uncorrectable: &number}}
	out := writer{}.writeDisks(diskhealth.Report{Disks: []diskhealth.Disk{disk}}, metrics.DiskReaderStopped, time.Now())
	sent := map[string]bool{}
	for _, line := range diskLines(out) {
		name, _, _ := strings.Cut(line, " ")
		sent[name] = true
		if !slices.Contains(metrics.MachineMetrics(), name) {
			t.Errorf("%s 送得出去，主控不收", name)
		}
	}
	for _, name := range metrics.DiskHealthMetrics() {
		if !sent[name] {
			t.Errorf("名单里的 %s 没有送", name)
		}
	}
}

func diskLines(out pmetric.Metrics) (lines []string) {
	for _, r := range out.ResourceMetrics().All() {
		for _, s := range r.ScopeMetrics().All() {
			for _, m := range s.Metrics().All() {
				point := m.Gauge().DataPoints().At(0)
				attrs := point.Attributes()
				text := fmt.Sprintf("%s %.4g", m.Name(), point.DoubleValue())
				for _, name := range []string{"hw.id", "hw.state", "hw.physical_disk.smart_attribute", "atlhyper.disk.unread_reason", "atlhyper.disk.reader_missing_reason"} {
					if v, ok := attrs.Get(name); ok {
						text += " " + v.Str()
					}
				}
				lines = append(lines, text)
			}
		}
	}
	return lines
}

func TestDiskHealth(t *testing.T) {
	file := filepath.Join(t.TempDir(), "health.json")
	c := &Config{Job: "node-exporter", Read: readset.Machine, Disks: file}
	h := newDiskHealth(c, c.writer("test"), slog.New(slog.DiscardHandler))
	began := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	read := func(after time.Duration) []string {
		t.Helper()
		out, err := h.at(began.Add(after))
		if err != nil {
			t.Fatal(err)
		}
		return diskLines(out)
	}
	if got := read(0); !slices.Equal(got, []string{"atlhyper.disk.reader_missing 1 not_installed"}) {
		t.Errorf("没有装小程序时 = %q", got)
	}
	content := `{"at":"2027-01-01T00:00:00Z","disks":[
		{"device":"nvme0n1","model":"EXAMPLE","kind":"nvme","bytes":1000,"readAt":"2027-01-01T00:00:00Z","health":{"failing":["spare_low"],"enduranceUsed":1.3,"spareLeft":0.04,"spareLimit":0.1,"uncorrectable":12}},
		{"device":"sda","kind":"ssd","bytes":1000,"readAt":"2027-01-01T00:00:00Z","health":{}},
		{"device":"sdb","kind":"hdd","bytes":1000,"unread":"usb"}]}`
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	want := []string{"hw.physical_disk.size 1000 nvme0n1", "atlhyper.disk.health_read_at 1.799e+09 nvme0n1", "hw.status 1 nvme0n1 predicted_failure",
		"hw.physical_disk.endurance_utilization -0.3 nvme0n1", "hw.physical_disk.smart 12 nvme0n1 Media_Errors", "hw.physical_disk.smart 0.04 nvme0n1 Available_Spare",
		"hw.physical_disk.smart 0.1 nvme0n1 Available_Spare_Threshold", "hw.physical_disk.size 1000 sda", "atlhyper.disk.health_read_at 1.799e+09 sda", "hw.status 1 sda ok",
		"hw.physical_disk.size 1000 sdb", "atlhyper.disk.health_unread 1 sdb usb"}
	if got := read(15 * time.Second); !slices.Equal(got, want) { // sda 的寿命不知道，没有这一行
		t.Errorf("得到\n%s\n应为\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := read(time.Minute); len(got) != 0 {
		t.Errorf("没有变还是送了 %d 行", len(got))
	}
	if got := read(11 * time.Minute); len(got) != len(want) {
		t.Errorf("隔了十分钟没有再送一次：%d 行", len(got))
	}
	if got := read(4 * time.Hour); len(got) != len(want)+1 || got[0] != "atlhyper.disk.reader_missing 1 stopped" {
		t.Errorf("很久没有写了 = %q", got)
	}
}
