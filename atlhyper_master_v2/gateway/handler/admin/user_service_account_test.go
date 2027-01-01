package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
)

// 用户管理只管人：对服务账号的 id 做什么都按「用户不存在」处理，什么都不改
func TestUserHandler_ServiceAccountsAreNotUsers(t *testing.T) {
	r := newMemberRig(t)
	for name, call := range map[string]struct {
		handle http.HandlerFunc
		body   string
	}{
		"改角色":  {r.UpdateRole, `{"userId":%d,"role":3}`},
		"停用":   {r.UpdateStatus, `{"userId":%d,"status":0}`},
		"删除":   {r.Delete, `{"userId":%d}`},
		"解锁":   {r.Unlock, `{"userId":%d}`},
		"改邮箱":  {r.ChangeEmail, `{"userId":%d,"email":"bot@example.com"}`},
		"发设定码": {r.IssueSetupCode, `{"userId":%d}`},
	} {
		if rec := r.post(call.handle, fmt.Sprintf(call.body, r.chatbot)); rec.Code != http.StatusNotFound {
			t.Errorf("%s服务账号：status = %d, want 404", name, rec.Code)
		}
	}
	if account, _ := r.db.ServiceAccount.GetByID(context.Background(), r.chatbot); account == nil || account.Role != 1 || account.Status != 1 {
		t.Errorf("服务账号不应被用户管理接口改动：%+v", account)
	}
}

// 服务账号不能密码登录：与不存在的名字同一个回答，连占位的那一列的内容本身也登不进去
func TestPasswordLoginRejectsServiceAccount(t *testing.T) {
	r := newMemberRig(t)
	for _, password := range []string{database.ServiceAccountPasswordHash, "placeholder-not-a-real-password"} {
		if _, err := r.accounts.SignIn(context.Background(), "chatbot", password, localaccounts.Client{}); !errors.Is(err, localaccount.CodeInvalidCredentials) {
			t.Errorf("服务账号登录：%v", err)
		}
	}
}
