package admin

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"AtlHyper/atlhyper_master_v2/database"
)

// 用户名不存在与密码错：都核对一次口令哈希（从耗时看不出账号在不在），回答一字不差
func TestLogin_UnknownUserComparesOnce(t *testing.T) {
	h, db, _ := userHandlerOnRealDB(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("placeholder-right-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.User.Create(context.Background(), &database.User{Username: "alice", PasswordHash: string(hash), Role: 1, Status: 1}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	compare := h.comparePassword
	h.comparePassword = func(hash, password []byte) error {
		calls++
		return compare(hash, password)
	}

	var bodies [][]byte
	// alice 是阳性对照：账号存在、密码错，现在就核对一次
	for _, name := range []string{"alice", "nobody"} {
		calls = 0
		rec := post(h.Login, fmt.Sprintf(`{"username":%q,"password":"placeholder-wrong"}`, name))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if calls != 1 {
			t.Errorf("%s：核对口令 %d 次，want 1", name, calls)
		}
		bodies = append(bodies, rec.Body.Bytes())
	}
	if !bytes.Equal(bodies[0], bodies[1]) {
		t.Errorf("两种失败的回答不同：%s / %s", bodies[0], bodies[1])
	}

	// 不存在的账号碰巧用了假哈希对应的口令，也不放行
	h.comparePassword = func([]byte, []byte) error { return nil }
	if rec := post(h.Login, `{"username":"ghost","password":"placeholder-any"}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("不存在的账号核对通过时也应 401：%d %s", rec.Code, rec.Body)
	}
}

// 假哈希与建号、种子管理员用同一个代价（不同代价耗时不同，等于没补）
func TestMissingUserPasswordHash_SameCostAsRealHashes(t *testing.T) {
	cost, err := bcrypt.Cost(missingUserPasswordHash)
	if err != nil {
		t.Fatal(err)
	}
	if cost != bcrypt.DefaultCost {
		t.Errorf("假哈希的代价 %d，want %d", cost, bcrypt.DefaultCost)
	}
}
