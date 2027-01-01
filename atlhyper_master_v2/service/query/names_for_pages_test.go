package query

import (
	"testing"

	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
)

// 库里记成编号的换成邮箱；后来填了名字的写名字；别的写法、查不到的人照原样
func TestNameForPages(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	nameless := membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "lin", Role: 2})
	named := membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "kim", Name: "Kim", Role: 2})
	q := NewUserQuery(db.User, db.UserIdentity, nil)
	label := func(id int64) string {
		u, err := db.User.GetByID(t.Context(), id)
		if err != nil || u == nil {
			t.Fatal(u, err)
		}
		return u.Label()
	}
	for recorded, want := range map[string]string{label(nameless): "lin@example.com (google)", label(named): "Kim (google)", "#" + "99999": "#99999", "atlhyper": "atlhyper", "": ""} {
		if got := q.NameForPages(t.Context(), recorded); got != want {
			t.Errorf("%q 写成 %q，应为 %q", recorded, got, want)
		}
	}
}
