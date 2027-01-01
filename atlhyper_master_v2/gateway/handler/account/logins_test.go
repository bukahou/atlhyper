package account

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/auth/session"
)

type fakeLogins struct {
	err  error
	done []string
}

func (f *fakeLogins) EndOtherLogins(_ context.Context, userID int64, keep string) (*model.EndedLogins, error) {
	f.done = append(f.done, fmt.Sprintf("退出 %d 除 %s 之外的", userID, keep))
	return &model.EndedLogins{Sessions: 2, ProgramsKept: true}, f.err
}

// 回答与规格一致；没退出成是 503 sessions_kept。读完正文之后再认一次人：那时登录已经不算数的，什么都不做
func TestEndOthers(t *testing.T) {
	const path = "/api/v2/auth/account/end-other-logins"
	f := &fakeLogins{}
	h := NewLoginsHandler(f, &logins{results: []error{nil}})
	if status, code := press(t, h.EndOthers, path, "{}"); status != 200 || code != "" || fmt.Sprint(f.done) != "[退出 7 除 s-1 之外的]" {
		t.Errorf("%d %s %v", status, code, f.done)
	}
	f.err = &model.SessionsKept{Err: errors.New("database is locked")}
	if status, code := press(t, h.EndOthers, path, "{}"); status != 503 || code != "sessions_kept" {
		t.Errorf("没退出成：%d %s", status, code)
	}
	f.done = nil
	gone := NewLoginsHandler(f, &logins{results: []error{session.ErrSessionEnded}})
	if status, _ := press(t, gone.EndOthers, path, "{}"); status != 401 || len(f.done) != 0 {
		t.Errorf("登录在这期间失效了：%d %v", status, f.done)
	}
}
