package sqlite

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

// 剖析页签按环境列：只列这个环境的与不知道环境的（加环境之前抓的，阳性对照）；不带环境时都列（与以前一样）
func TestProfileSelectByService_Env(t *testing.T) {
	db := openTestDB(t)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	d := &profileDialect{}
	at := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	prod, dev := "prod", "dev"
	for i, env := range []*string{nil, &prod, &dev} {
		q, args := d.Insert(&database.Profile{ID: []string{"p-old", "p-prod", "p-dev"}[i], ClusterID: "c1", Namespace: "shop", Service: "checkout", Env: env,
			Pod: "checkout-0", Kind: "cpu", Seconds: 10, RequestedBy: "user:1", CapturedAt: at.Add(time.Duration(i) * time.Minute), TopJSON: "[]", TreeGz: []byte{}})
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(env *string) []string {
		q, args := d.SelectByService("c1", "shop", "checkout", env, 50)
		rows, err := db.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			p, err := d.ScanSummary(rows)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, p.ID)
		}
		return out
	}
	if got := ids(&prod); len(got) != 2 || got[0] != "p-prod" || got[1] != "p-old" {
		t.Errorf("按 prod 列：%v（要 prod 的与不知道环境的）", got)
	}
	unlabeled := ""
	if got := ids(&unlabeled); len(got) != 1 || got[0] != "p-old" {
		t.Errorf("按未标环境列：%v（只有不知道环境的）", got)
	}
	if got := ids(nil); len(got) != 3 {
		t.Errorf("不带环境：都列：%v", got)
	}
}
