package aiops

import (
	"testing"
	"time"
)

// 页面写「持续多久了」从几项里最早的那一项算起；认过了的不给
func TestOfferNewUsual_Since(t *testing.T) {
	now := time.Date(2026, 1, 8, 12, 0, 0, 0, time.UTC)
	item := func(hours int) NewUsualItem {
		return NewUsualItem{Usual: WorseThanUsual{Since: now.Add(-time.Duration(hours) * time.Hour)}}
	}
	v := OfferNewUsual([]NewUsualItem{item(30), item(72), item(50)}, nil, now)
	if v.Status != NewUsualStatusAvailable || v.Since == nil || now.Sub(*v.Since) != 72*time.Hour {
		t.Errorf("得到 %+v，want 从 72 小时前起", v)
	}
	if v := ViewOfNewUsual([]NewUsual{{AcceptedAt: now}}); v.Since != nil {
		t.Errorf("认过了的不该有：%v", v.Since)
	}
}
