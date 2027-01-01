package diskhealth

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	fakeSerial = "ZZ00FAKE12345678"
	fakeWWN    = "naa.5000c500a1b2c3d4"
)

// machine 一台造出来的机器的 /sys/block
type machine struct {
	t   *testing.T
	sys string
}

func (m machine) put(path, content string) {
	m.t.Helper()
	file := filepath.Join(m.sys, path)
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(content+"\n"), 0o644)); err != nil {
		m.t.Fatal(err)
	}
}

func (m machine) link(from, to string) {
	m.t.Helper()
	file := filepath.Join(m.sys, from)
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.Symlink(filepath.Join(m.sys, to), file)); err != nil {
		m.t.Fatal(err)
	}
}

func (m machine) block(name, dir, vendor, model, rotational string) {
	m.link("block/"+name, dir+"/block/"+name)
	at := dir + "/block/" + name
	m.put(at+"/size", "2097152")
	m.put(at+"/queue/rotational", rotational)
	m.stat(at, 10)
	m.link(at+"/device", dir)
	m.put(dir+"/vendor", vendor)
	m.put(dir+"/model", model)
	m.put(dir+"/serial", fakeSerial)
	m.put(dir+"/wwid", fakeWWN)
	m.put(dir+"/vpd_pg80", fakeSerial)
	m.put(dir+"/power/runtime_status", "active")
}

func (m machine) stat(at string, reads int) {
	m.put(at+"/stat", strings.Repeat(" ", 3)+string(rune('0'+reads%10))+" 0 80 5 4 0 32 7 0 12 12 0 0 0 0 0 0")
}

func newMachine(t *testing.T) (machine, Places) {
	m := machine{t, t.TempDir()}
	m.block("sda", "devices/pci0/ata1/host0/target0/0:0:0:0", "ATA     ", "EXAMPLE SSD", "0")
	m.block("sdb", "devices/pci0/ata2/host1/target1/1:0:0:0", "ATA     ", "EXAMPLE HDD", "1")
	m.block("sdc", "devices/pci0/usb1/1-2/host2/target2/2:0:0:0", "EXAMPLE ", "Portable", "1")
	m.block("sdd", "devices/pci0/host3/target3/3:0:0:0", "QEMU    ", "HARDDISK", "1")
	m.block("vda", "devices/pci0/virtio1", "0x1af4", "", "1")
	m.block("dm-0", "devices/virtual", "", "", "0")
	m.block("rbd0", "devices/rbd/0", "", "", "0")
	m.block("nbd0", "devices/virtual", "", "", "0") // 内核建 nbd、drbd 时不挂在哪个设备下面，都落在 virtual 里
	m.block("drbd0", "devices/virtual", "", "", "0")
	m.put("devices/pci1/nvme/nvme0/transport", "pcie")
	m.block("nvme0n1", "devices/pci1/nvme/nvme0", "", "EXAMPLE NVMe", "0")
	return m, Places{Dev: "/dev", Sys: m.sys, Report: filepath.Join(t.TempDir(), "health.json")}
}

// fakeDisks 记着问了谁什么
type fakeDisks struct {
	asleep, unsure, hang map[string]bool

	mu    sync.Mutex // 不答的那一块一直占着一路，别的盘在另外几路上问
	asked []string
}

func (f *fakeDisks) note(what string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, what)
}

func (f *fakeDisks) awake(path string) (bool, error) {
	f.note("睡没睡 " + path)
	if f.unsure[path] {
		return false, errors.New("说不清")
	}
	return !f.asleep[path], nil
}

func (f *fakeDisks) ata(d drive) (*Health, string, Reason) {
	f.note("读 " + d.path)
	if f.hang[d.path] {
		select {}
	}
	hours := uint64(100)
	return &Health{PowerOnHours: &hours}, d.Model + " 1TB", ""
}

func (f *fakeDisks) nvme(d drive) (*Health, Reason) {
	f.note("读 " + d.path)
	return &Health{}, ""
}

// 一遍，回报写下的与这一遍问了谁
func (f *fakeDisks) read(t *testing.T, r *round, at time.Time) (map[string]Disk, []string) {
	t.Helper()
	f.mu.Lock()
	f.asked = nil
	f.mu.Unlock()
	if err := r.once(at); err != nil {
		t.Fatal(err)
	}
	report, err := ReadReport(r.places.Report)
	if err != nil || !report.At.Equal(at) {
		t.Fatalf("写下的 %v：%v", report.At, err)
	}
	disks := map[string]Disk{}
	for _, disk := range report.Disks {
		disks[disk.Device] = disk
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return disks, slices.Clone(f.asked)
}

func TestRound_ASleepingDiskIsNotWoken(t *testing.T) {
	m, places := newMachine(t)
	hdd := "devices/pci0/ata2/host1/target1/1:0:0:0"
	ask := &fakeDisks{asleep: map[string]bool{}, unsure: map[string]bool{}}
	r := newRound(places, ask)
	first := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	hour := func(n int) time.Time { return first.Add(time.Duration(n) * time.Hour) }
	const check, read = "睡没睡 /dev/sdb", "读 /dev/sdb"

	disks, asked := ask.read(t, r, first)
	if at := slices.Index(asked, read); at < 1 || asked[at-1] != check {
		t.Fatalf("读之前没有先问睡没睡：%v", asked)
	}
	if got := disks["sdb"]; got.Health == nil || got.Model != "EXAMPLE HDD 1TB" || !got.ReadAt.Equal(first) || got.Asleep {
		t.Errorf("第一遍 = %+v", got)
	}

	disks, asked = ask.read(t, r, hour(1)) // 没有人用过
	if slices.Contains(asked, check) || slices.Contains(asked, read) {
		t.Errorf("没有人用过的机械盘还去问了：%v", asked)
	}
	if got := disks["sdb"]; got.Health == nil || !got.Asleep || !got.ReadAt.Equal(first) {
		t.Errorf("没有沿用上一次的：%+v", got)
	}

	m.stat(hdd+"/block/sdb", 11) // 有人用过，又睡下了
	ask.asleep["/dev/sdb"] = true
	if disks, asked = ask.read(t, r, hour(2)); !slices.Contains(asked, check) || slices.Contains(asked, read) {
		t.Errorf("在睡的读了：%v", asked)
	}
	if got := disks["sdb"]; got.Health == nil || !got.Asleep || !got.ReadAt.Equal(first) {
		t.Errorf("在睡的没有沿用上一次的：%+v", got)
	}

	ask.asleep["/dev/sdb"] = false
	if disks, _ = ask.read(t, r, hour(3)); !disks["sdb"].ReadAt.Equal(hour(3)) || disks["sdb"].Asleep {
		t.Errorf("醒了没有读：%+v", disks["sdb"])
	}

	m.stat(hdd+"/block/sdb", 12)
	ask.unsure["/dev/sdb"], ask.unsure["/dev/sda"] = true, true // 说不清：机械盘不读，固态盘没有要转起来的，照读
	disks, asked = ask.read(t, r, hour(4))
	if slices.Contains(asked, read) || disks["sdb"].Unread != Unsure || !slices.Contains(asked, "读 /dev/sda") {
		t.Errorf("说不清睡没睡时：%v，%+v", asked, disks["sdb"])
	}

	m.put(hdd+"/power/runtime_status", "suspended") // 内核让它睡下的：连设备文件都不打开
	if _, asked = ask.read(t, r, hour(5)); slices.ContainsFunc(asked, func(a string) bool { return strings.HasSuffix(a, "/dev/sdb") }) {
		t.Errorf("内核说它睡下了还去问：%v", asked)
	}
}

func TestRound_WhatIsNotAsked(t *testing.T) {
	_, places := newMachine(t)
	ask := &fakeDisks{asleep: map[string]bool{"/dev/sdb": true}}
	disks, asked := ask.read(t, newRound(places, ask), time.Now().UTC().Truncate(time.Second))
	if want := []string{"读 /dev/nvme0", "睡没睡 /dev/sda", "读 /dev/sda", "睡没睡 /dev/sdb"}; !slices.Equal(asked, want) {
		t.Errorf("问了 %v，应为 %v", asked, want)
	}
	for device, reason := range map[string]Reason{"nvme0n1": "", "sda": "", "sdb": NeverAwake, "sdc": OverUSB, "sdd": NotSupported, "vda": NotSupported} {
		if got, ok := disks[device]; !ok || got.Unread != reason || got.Bytes != 1<<30 {
			t.Errorf("%s = %+v，读不到的原因应为 %q", device, got, reason)
		}
	}
	if len(disks) != 6 {
		t.Errorf("列出了 %d 块：%v", len(disks), disks)
	}
}

func TestRound_NoAnswer(t *testing.T) {
	_, places := newMachine(t)
	ask := &fakeDisks{hang: map[string]bool{"/dev/sda": true}}
	r := newRound(places, ask)
	r.within = 100 * time.Millisecond
	for range 2 {
		disks, asked := ask.read(t, r, time.Now().UTC().Truncate(time.Second))
		if disks["sda"].Unread != NoAnswer || disks["sdb"].Health == nil {
			t.Errorf("一块不答，别的也没有了：%+v", disks)
		}
		if r.stuck["sda"] == nil || len(asked) == 0 {
			t.Error("卡住的没有记下")
		}
	}
}

func TestReport_HasNoSerial(t *testing.T) {
	_, places := newMachine(t)
	if err := newRound(places, &fakeDisks{}).once(time.Now()); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(places.Report)
	if !strings.Contains(string(content), "EXAMPLE NVMe") {
		t.Fatalf("没有型号：%s", content)
	}
	for _, secret := range []string{fakeSerial, fakeWWN, "5000c500a1b2c3d4"} {
		if strings.Contains(string(content), secret) {
			t.Errorf("写下了 %s：%s", secret, content)
		}
	}
	if info, _ := os.Stat(places.Report); info.Mode().Perm() != 0o644 {
		t.Errorf("文件的权限 = %v，平时的 Agent 读不了", info.Mode())
	}
}
