package capacity

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// storedMachine 主控存着的一台机器：从 from 起每天一格，内存最高 60、根分区最高 40
type storedMachine struct {
	from  time.Time
	err   error
	asked *[]string
}

func (m storedMachine) MachineHistory(_ context.Context, clusterID, node string, from, to time.Time) (*model.NodeMetricsHistoryResponse, error) {
	*m.asked = append(*m.asked, clusterID+" "+node)
	if m.err != nil {
		return nil, m.err
	}
	point := func(at time.Time, high float64) model.TimeSeriesPoint {
		return model.TimeSeriesPoint{Timestamp: at.Format(time.RFC3339), Value: high / 2, Max: &high}
	}
	out := &model.NodeMetricsHistoryResponse{Data: map[string][]model.TimeSeriesPoint{}, Mounts: []model.MountHistory{{Mount: "/"}, {Mount: "/boot"}}, HistorySpan: model.HistorySpan{DataFrom: &m.from}}
	for at := from.Truncate(24 * time.Hour); at.Before(to); at = at.Add(24 * time.Hour) {
		if at.Before(m.from) {
			continue
		}
		out.Data["memory"] = append(out.Data["memory"], point(at, 60.04))
		out.Mounts[0].Used = append(out.Mounts[0].Used, point(at, 40))
		out.Mounts[1].Used = append(out.Mounts[1].Used, point(at, 10))
	}
	return out, nil
}

func detailOf(t *testing.T, item model.CapacityForecast, src storedMachine) (*model.CapacityForecastDetail, string) {
	t.Helper()
	s, repo := newTestService(&fakeAgent{}, nil)
	s.SetEarlierDays(src)
	today := s.today()
	d := model.CapacityForecastDetail{Item: item}
	for i := 29; i >= 0; i-- {
		d.History = append(d.History, model.CapacityPoint{Day: today.AddDate(0, 0, -i).Format(dayLayout), Value: 50})
	}
	if err := s.saveForecast(context.Background(), "c1", item.Key, s.now(), d); err != nil {
		t.Fatal(err)
	}
	got, err := s.ForecastDetail(context.Background(), "c1", item.Key)
	if err != nil {
		t.Fatal(err)
	}
	var row *database.CapacityResult
	if row, err = repo.Get(context.Background(), "c1", kindForecast, item.Key); err != nil || row == nil {
		t.Fatal(err)
	}
	return got, row.ResultJSON
}

// 看得更远：30 天以前的由存着的接在前面，不与预测用的那几天重叠；预测本身一个字不变
func TestForecastDetail_Earlier(t *testing.T) {
	asked := &[]string{}
	from := today.AddDate(0, 0, -100)
	for _, c := range []struct {
		item model.CapacityForecast
		node string
		want float64
	}{
		{model.CapacityForecast{Key: "node_memory:node-1", Kind: model.CapacityKindNodeMemory, Subject: model.CapacitySubject{Name: "node-1"}}, "node-1", 60},
		{model.CapacityForecast{Key: "machine_disk:nas", Kind: model.CapacityKindMachineDisk, Subject: model.CapacitySubject{Name: "nas"}, Mount: "/"}, "machine/nas", 40},
	} {
		*asked = nil
		got, _ := detailOf(t, c.item, storedMachine{from: from, asked: asked})
		if got.Earlier == nil || got.Earlier.Unread || len(got.Earlier.Points) != 71 || got.Earlier.DataFrom == nil || !got.Earlier.DataFrom.Equal(from) {
			t.Fatalf("%s：%+v", c.item.Key, got.Earlier)
		}
		if last := got.Earlier.Points[70]; last.Day >= got.History[0].Day || last.Value != c.want || (*asked)[0] != "c1 "+c.node {
			t.Errorf("%s：接在 %s 前面的是 %+v，问的 %v", c.item.Key, got.History[0].Day, last, *asked)
		}
		if len(got.History) != 30 || got.Item.Days != 30 {
			t.Errorf("%s：预测用的天数变了：%d %d", c.item.Key, len(got.History), got.Item.Days)
		}
	}
}

// 存储卷与申请量没有更早的；机器上已经没有这个分区时也没有；读不出来要写明，预测照给；都不存进库里
func TestForecastDetail_NoEarlier(t *testing.T) {
	asked := &[]string{}
	from := today.AddDate(0, 0, -100)
	volume := model.CapacityForecast{Key: "volume:shop:data", Kind: model.CapacityKindVolume, Subject: model.CapacitySubject{Namespace: "shop", Name: "data"}}
	if got, _ := detailOf(t, volume, storedMachine{from: from, asked: asked}); got.Earlier != nil || len(*asked) != 0 {
		t.Errorf("存储卷：%+v %v", got.Earlier, *asked)
	}
	gone := model.CapacityForecast{Key: "node_disk:node-1:/data", Kind: model.CapacityKindNodeDisk, Subject: model.CapacitySubject{Name: "node-1"}, Mount: "/data"}
	if got, _ := detailOf(t, gone, storedMachine{from: from, asked: asked}); got.Earlier == nil || len(got.Earlier.Points) != 0 {
		t.Errorf("没有这个分区的历史：%+v", got.Earlier)
	}
	memory := model.CapacityForecast{Key: "node_memory:node-1", Kind: model.CapacityKindNodeMemory, Subject: model.CapacitySubject{Name: "node-1"}}
	got, stored := detailOf(t, memory, storedMachine{from: from, err: errors.New("库坏了"), asked: asked})
	if got.Earlier == nil || !got.Earlier.Unread || len(got.History) != 30 {
		t.Errorf("读不出来：%+v", got.Earlier)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(stored), &raw); err != nil || raw["earlier"] != nil {
		t.Errorf("更早的不该存进预测里：%.200s", stored)
	}
}
