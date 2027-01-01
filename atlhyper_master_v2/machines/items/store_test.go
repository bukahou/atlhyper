package items_test

import (
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/machines/items"
	"AtlHyper/atlhyper_master_v2/machines/items/itemstest"
)

type counter struct {
	N int `json:"n"`
}

func add(s *items.Store[counter], ref items.Ref) {
	s.Update(ref, func(e *items.Entry[counter]) bool { e.State.N, e.SeenAt = e.State.N+1, time.Unix(1, 0); return true })
}

func ref(machine, kind, name string) items.Ref {
	return items.Ref{MachineID: machine, Kind: kind, Name: name}
}

// 重启之后接着；写不进去的下一次再写；别的种类不归它
func TestStore_SurvivesRestart(t *testing.T) {
	repo, ctx := &itemstest.Memory{}, t.Context()
	a, b := ref("m1", "timer", "a"), ref("m1", "timer", "b")
	s := items.NewStore[counter](repo, "timer")
	add(s, a)
	add(s, a)
	repo.Fail = errors.New("库写不进去")
	s.Save(ctx)
	repo.Fail = nil
	s.Save(ctx)
	add(s, b)
	if err := s.SetQuiet(ctx, b, true); err != nil { // 还没写过库的也能设
		t.Fatal(err)
	}
	if err := s.SetQuiet(ctx, ref("m1", "timer", "c"), true); !errors.Is(err, database.ErrMachineItemNotFound) {
		t.Errorf("没有的那一样：%v", err)
	}
	_ = repo.Save(ctx, []*database.MachineItem{{MachineItemRef: ref("m1", "container", "x"), State: "{}"}, {MachineItemRef: ref("m1", "timer", "broken"), State: "{"}})

	again := items.NewStore[counter](repo, "timer")
	if err := again.Load(ctx); err != nil {
		t.Fatal(err)
	}
	got := again.Of("m1")
	if len(got) != 3 || got[0].Name != "a" || got[0].State.N != 2 || got[0].Quiet || got[1].State.N != 1 || !got[1].Quiet || got[2].State.N != 0 {
		t.Errorf("读回 %+v", got)
	}
}

// 一台机器送来再多名字也有上限，不占别的机器的；吊销、太久没有的拿掉之后腾得出地方
func TestStore_Bounded(t *testing.T) {
	repo, ctx := &itemstest.Memory{}, t.Context()
	s := items.NewStore[counter](repo, "timer")
	for i := range 1000 {
		add(s, ref("m1", "timer", time.Duration(i).String()))
	}
	add(s, ref("m2", "timer", "a"))
	if n := len(s.Of("m1")); n != 400 || len(s.Of("m2")) != 1 {
		t.Errorf("记了 %d 样、%d 样", n, len(s.Of("m2")))
	}
	s.Save(ctx)
	s.Sweep(ctx, func(e items.Entry[counter]) bool { return e.MachineID == "m1" && e.Name != "0s" })
	add(s, ref("m1", "timer", "new"))
	if got := s.Of("m1"); len(got) != 2 {
		t.Errorf("拿掉之后 %d 样", len(got))
	}
	s.ForgetMachine("m1")
	s.Save(ctx)
	if got := s.Of("m1"); len(got) != 0 {
		t.Errorf("吊销之后还有 %d 样", len(got))
	}
}
