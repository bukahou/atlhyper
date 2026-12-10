package model

import (
	"errors"
	"fmt"
	"testing"
)

func TestAutonomyUpdate_OnlyAllowedChanges(t *testing.T) {
	three := AutonomyAct
	for _, c := range []string{ChangeUpdateImage, ChangeSetResources} {
		u := AutonomyUpdate{Level: &three, Allowlist: []AutonomyRule{{Change: c, TargetKinds: []string{"Deployment"}}}}
		if err := u.Validate(); !errors.Is(err, ErrAutonomyInvalid) {
			t.Errorf("%s 不能进白名单：%v", c, err)
		}
	}
	for _, c := range AutonomyChanges {
		u := AutonomyUpdate{Level: &three, Allowlist: []AutonomyRule{{Change: c, TargetKinds: []string{"Deployment"}}}}
		if err := u.Validate(); err != nil {
			t.Errorf("%s 应允许：%v", c, err)
		}
	}
}

// 白名单每种改动能选的对象类型：与方案校验同一份
func TestAutonomyTargets(t *testing.T) {
	got := map[string][]string{}
	for _, a := range AutonomyTargetsNow() {
		got[a.Change] = a.TargetKinds
	}
	if fmt.Sprint(got[ChangeScale]) != "[Deployment StatefulSet]" || fmt.Sprint(got[ChangeRestart]) != "[Deployment StatefulSet DaemonSet]" || fmt.Sprint(got[ChangeRollbackImage]) != "[Deployment]" {
		t.Errorf("各改动能选的对象类型：%v", got)
	}
	three := AutonomyAct
	bad := AutonomyUpdate{Level: &three, Allowlist: []AutonomyRule{{Change: ChangeRollbackImage, TargetKinds: []string{"StatefulSet"}}}}
	if err := bad.Validate(); err == nil {
		t.Error("StatefulSet 没有版本历史，回滚不能进白名单")
	}
}
