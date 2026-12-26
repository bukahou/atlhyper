package apm

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestCallMinutes_FromSums(t *testing.T) {
	key := ClientCallKey{Namespace: "shop", Service: "orders", DBSystem: "mysql", DBName: "orders"}
	got, err := CallMinutesFromSums(key, []uint64{100, 101, 104}, []uint64{5, 6, 7}, []uint64{0, 2, 0}, []uint64{5_000_000, 6_000_000, 7_000_000})
	if err != nil {
		t.Fatal(err)
	}
	got.Addresses = []string{"db.data.svc"}
	raw, _ := json.Marshal(got)
	var back CallMinutes
	if err := json.Unmarshal(raw, &back); err != nil || !reflect.DeepEqual(got, back) {
		t.Errorf("上报再读回不同：%s", raw)
	}
	want := []CallMinute{{6000, 5, 0, 5}, {6060, 6, 2, 6}, {6240, 7, 0, 7}}
	if list := back.List(); !reflect.DeepEqual(list, want) {
		t.Errorf("得 %+v", list)
	}
	for _, bad := range [][4][]uint64{{nil, nil, nil, nil}, {{1}, {1, 2}, {0}, {0}}, {{5, 1}, {1, 1}, {0, 0}, {0, 0}}} {
		if _, err := CallMinutesFromSums(key, bad[0], bad[1], bad[2], bad[3]); err == nil {
			t.Errorf("%v 该报错", bad)
		}
	}
}

func TestClientCallKey_Outside(t *testing.T) {
	for host, want := range map[string]bool{"db.example.com": true, "203.0.113.7": true, "orders": false, "orders.shop.svc": false, "orders.shop.svc.cluster.local.": false, "": false} {
		if k := (ClientCallKey{PeerHost: host}); k.Outside() != want {
			t.Errorf("%q 算成 %v", host, !want)
		}
	}
	if k := (ClientCallKey{DBSystem: "redis"}); !k.Outside() {
		t.Error("数据库都要")
	}
}
