package repo_test

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
)

// 通知规则的「哪几个集群」「哪几种」「发给谁」读不出来时，这条规则标成读不出来：空的意思是全部集群，不能当成空。
// 别的规则照常；重新保存一次就好了
func TestNotifyRule_UnreadableColumns(t *testing.T) {
	db := openNotifyTestDB(t)
	ctx := context.Background()
	for _, column := range []string{"cluster_ids", "sources", "receiver_ids"} {
		t.Run(column, func(t *testing.T) {
			rule := &database.NotifyRule{Name: "生产 " + column, Enabled: true, ClusterIDs: []string{"prod"}, Sources: []string{"incident"}, MinSeverity: "low", ReceiverIDs: []int64{1}}
			other := &database.NotifyRule{Name: "别的 " + column, Enabled: true, MinSeverity: "low", ReceiverIDs: []int64{1}}
			for _, r := range []*database.NotifyRule{rule, other} {
				if err := db.NotifyRule.Create(ctx, r); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.Conn.Exec("UPDATE notify_rules SET "+column+" = ? WHERE id = ?", `["pro`, rule.ID); err != nil {
				t.Fatal(err)
			}
			unreadable := func() map[int64]bool {
				list, err := db.NotifyRule.List(ctx)
				if err != nil {
					t.Fatalf("一条读不出来不该让整个清单读不到：%v", err)
				}
				out := map[int64]bool{}
				for _, r := range list {
					out[r.ID] = r.Unreadable
				}
				return out
			}
			if got := unreadable(); !got[rule.ID] || got[other.ID] {
				t.Errorf("只有坏的那条标成读不出来：%v", got)
			}
			if err := db.NotifyRule.Update(ctx, rule); err != nil {
				t.Fatal(err)
			}
			if got := unreadable(); got[rule.ID] {
				t.Error("重新保存之后应当读得出来")
			}
		})
	}
}
