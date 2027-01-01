package tools

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

func sickHost() model.HostHealth {
	at := time.Date(2026, 12, 31, 3, 0, 0, 0, time.UTC)
	growing := model.HealthFinding{Code: model.HealthSectorsGrowing, Tone: model.ToneCrit, Value: new(12.0), From: new(3.0)}
	return model.HostHealth{Reader: model.HealthReader{State: model.HealthReaderOK}, Tone: model.ToneCrit,
		Worst: &model.HealthNote{Part: model.HealthPartDisk, Name: "sda", Model: "Example HDD 8T", Finding: growing},
		Disks: []model.DiskHealth{
			{Device: "sda", Model: "Example HDD 8T", Kind: "hdd", Tone: model.ToneCrit, Findings: []model.HealthFinding{growing}, ReadAt: &at, Wear: model.DiskWear{State: model.WearNone}, Pending: new(int64(12)), Mounts: []string{"/data"}},
			{Device: "nvme0n1", Model: "Example NVMe 1T", Kind: "nvme", Tone: model.ToneOK, ReadAt: &at, Wear: model.DiskWear{State: model.WearRough, UsedPct: new(23.0), Days: new(1200.0)}, WrittenDayBytes: new(85e9)},
			{Device: "sdb", Tone: model.ToneUnknown, Unread: "usb", Wear: model.DiskWear{State: model.WearNotGiven}},
		},
		Pools: []model.PoolHealth{{StoragePool: metrics.StoragePool{Name: "tank", State: "degraded"}, Tone: model.ToneCrit}}}
}

// 「哪块盘要坏了」：一次给全部节点时每块盘只带好不好与寿命，点名看一台时带读到的数；读不到的写为什么
func TestQueryNodes_Health(t *testing.T) {
	f := newQuestionFixture()
	f.nodes[0].Health = sickHost()
	f.nodes[1].Health = model.HostHealth{Reader: model.HealthReader{State: model.HealthReaderSilent, Fix: model.HealthFixEnableChart}, Tone: model.ToneUnknown}
	got := askTool(t, f, "query_nodes", `{}`, allowAll)
	health := pathOf(got, "nodes", 0, "health")
	if pathOf(health, "worst", "name") != "sda" || pathOf(health, "worst", "finding", "code") != "sectors_growing" || pathOf(health, "disks", 0, "device") != "sda" || pathOf(health, "zfsPools", 0, "state") != "degraded" {
		t.Errorf("要坏了的：%v", health)
	}
	if pathOf(health, "disks", 0, "pendingSectors") != nil || pathOf(health, "disks", 0, "wear") != nil || pathOf(health, "disks", 1, "wear", "daysLeft") != 1200.0 || pathOf(health, "disks", 1, "wear", "state") != "rough" {
		t.Errorf("全部节点一起给时：%v", pathOf(health, "disks"))
	}
	if why, _ := pathOf(health, "disks", 2, "whyNone").(string); !strings.Contains(why, "USB") || pathOf(health, "disks", 2, "wear") != nil || pathOf(health, "disks", 2, "tone") != "unknown" {
		t.Errorf("读不到的盘：%v", pathOf(health, "disks", 2))
	}
	if why, _ := pathOf(got, "nodes", 1, "health", "whyNone").(string); !strings.Contains(why, "没有打开") || !strings.Contains(why, "agent.diskHealth.enabled") || pathOf(got, "nodes", 1, "health", "tone") != "unknown" {
		t.Errorf("没有打开的：%v", pathOf(got, "nodes", 1, "health"))
	}
	one := askTool(t, f, "query_nodes", `{"name":"`+f.nodes[0].NodeName+`"}`, allowAll)
	if disk := pathOf(one, "nodes", 0, "health", "disks", 0); pathOf(disk, "pendingSectors") != 12.0 || pathOf(disk, "mounts", 0) != "/data" || pathOf(disk, "readAt") == nil {
		t.Errorf("点名看一台：%v", disk)
	}
}

type sickMachine struct{ fakeMachineReader }

func (f sickMachine) GetMachine(ctx context.Context, id string) (*model.MachineDetail, error) {
	out, err := f.fakeMachineReader.GetMachine(ctx, id)
	out.Node.Health = sickHost()
	return out, err
}

func TestQueryMachines_Health(t *testing.T) {
	out, err := queryMachines(context.Background(), sickMachine{}, "c1", "backup-01")
	if err != nil || !strings.Contains(out, `"pendingSectors":12`) || !strings.Contains(out, `"code":"sectors_growing"`) || !strings.Contains(out, `"writtenLastDayBytes":85000000000`) {
		t.Errorf("%v %s", err, out)
	}
}

// 没有数的每一种都说得出为什么
func TestHostHealth_EveryReasonHasWords(t *testing.T) {
	for _, state := range model.HealthReaderStates() {
		if got := hostHealthOf(&model.HostHealth{Reader: model.HealthReader{State: state}}, false); got.WhyNone == "" {
			t.Errorf("读盘的 %s 没有写为什么没有数", state)
		}
	}
	for _, fix := range model.HealthFixes() {
		if howToRead[fix] == "" && fix != "" {
			t.Errorf("%s 没有写怎么才有", fix)
		}
	}
	for _, why := range model.DiskUnreads() {
		if whyDiskUnread[why] == "" && why != "" {
			t.Errorf("盘读不到 %s 没有写为什么", why)
		}
	}
	if got := hostHealthOf(&model.HostHealth{Disks: []model.DiskHealth{{Device: "sda", Unread: "something_new"}}}, false); got.Disks[0].WhyNone == "" {
		t.Error("不认得的原因也要说没有读到")
	}
	if got := hostHealthOf(new(sickHost()), false); got.WhyNone != "" {
		t.Errorf("读到了的不写为什么没有：%s", got.WhyNone)
	}
}
