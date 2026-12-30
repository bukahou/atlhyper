package nodemetrics

import (
	"os"
	"path/filepath"
	"testing"

	"AtlHyper/model_v3/metrics"
)

// 根分区真的设备名：从挂载表里的编号认，后挂的盖住先挂的；认不出的照原样
func TestRootDevice(t *testing.T) {
	paths := Paths{Proc: t.TempDir(), Sys: t.TempDir()}
	write := func(table string) {
		if err := os.MkdirAll(filepath.Join(paths.Proc, "self"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(paths.Proc, "self", "mountinfo"), []byte(table), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(paths.Sys, "dev", "block"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../devices/pci0000:00/block/sda/sda1", filepath.Join(paths.Sys, "dev", "block", "8:1")); err != nil {
		t.Fatal(err)
	}
	if got := rootDevice(paths); got != "/dev/root" {
		t.Errorf("没有挂载表：%s", got)
	}
	for table, want := range map[string]string{
		"1 0 0:35 / / rw - tmpfs none rw\n21 1 8:1 / / rw,relatime shared:1 - ext4 /dev/root rw\n22 21 8:15 / /boot rw - vfat /dev/sda15 rw\n": "/dev/sda1",
		"21 1 0:35 / / rw - btrfs /dev/sda1 rw\n": "/dev/root",
		"短的\n": "/dev/root",
	} {
		write(table)
		if got := rootDevice(paths); got != want {
			t.Errorf("%q：%s，要 %s", table, got, want)
		}
	}
}

// 库给的「哪一项读成了没有」：systemd 那一项说的就是定时器读不读得了
func TestTimers(t *testing.T) {
	for value, want := range map[string]TimersRead{"1": TimersReadOK, "0": TimersUnreadable} {
		noteTimers(parsed(t, "# TYPE node_scrape_collector_success gauge\nnode_scrape_collector_success{collector=\"systemd\"} "+value+"\nnode_scrape_collector_success{collector=\"textfile\"} 1\n"))
		if got := Timers(); got != want {
			t.Errorf("%s：%v", value, got)
		}
	}
}

// 外面的机器用到的每个指标都有打开的一项给它
func TestMachineCollectors_CoverWhatWeUse(t *testing.T) {
	c := Config{Read: "machine"}
	names := map[string]bool{}
	for _, name := range c.names("linux") {
		names[name] = true
	}
	if !names["os"] || len(names) != len(collectorNames)+1 {
		t.Errorf("比集群里的节点只多 os（%s 由它给）：%v", metrics.MetricOSInfo, names)
	}
}
