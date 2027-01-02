package databasetest

import "testing"

// 说写不成的那一种写不成，别的照写；解除之后都写得成
func TestRefuseWrites(t *testing.T) {
	for _, c := range []struct{ name, event, when, refused, allowed string }{
		{"加一行，总是", "INSERT", "", `INSERT INTO machine_auto_update (cluster_id) VALUES ('west')`, `UPDATE machine_auto_update SET cluster_id = 'south'`},
		{"加一行，写明是哪样的", "INSERT", "NEW.cluster_id = 'west'", `INSERT INTO machine_auto_update (cluster_id) VALUES ('west')`, `INSERT INTO machine_auto_update (cluster_id) VALUES ('north')`},
		{"改一行", "UPDATE", "NEW.cluster_id = 'west'", `UPDATE machine_auto_update SET cluster_id = 'west'`, `UPDATE machine_auto_update SET cluster_id = 'south'`},
	} {
		t.Run(c.name, func(t *testing.T) {
			db := Open(t)
			run(t, db, `INSERT INTO machine_auto_update (cluster_id) VALUES ('east')`)
			lift := RefuseWrites(t, db, c.event, "machine_auto_update", c.when)
			if _, err := db.Conn.Exec(c.refused); err == nil {
				t.Errorf("写成了：%s", c.refused)
			}
			run(t, db, c.allowed)
			lift()
			run(t, db, `DELETE FROM machine_auto_update WHERE cluster_id <> 'east'`)
			run(t, db, c.refused)
		})
	}
}

func TestAfterInsert(t *testing.T) {
	db := Open(t)
	lift := AfterInsert(t, db, "machine_auto_update", `DELETE FROM ai_provider_models;`)
	run(t, db, `INSERT INTO machine_auto_update (cluster_id) VALUES ('east')`)
	var left int
	if err := db.Conn.QueryRow(`SELECT COUNT(*) FROM ai_provider_models`).Scan(&left); err != nil || left != 0 {
		t.Errorf("没有接着做：还有 %d 行（%v）", left, err)
	}
	lift()
	run(t, db, `INSERT INTO machine_auto_update (cluster_id) VALUES ('west')`)
}
