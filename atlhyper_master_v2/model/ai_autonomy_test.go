package model

import (
	"errors"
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
