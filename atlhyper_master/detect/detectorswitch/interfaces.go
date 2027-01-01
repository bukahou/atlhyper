// Package detectorswitch 系统自带检测的开关：哪几项能关、此刻开没开、怎么判（参数只读下发）。
//
// 检测方（AIOps 引擎、通知模块的心跳来源）只认 Gate；网关经 Switches 读写。
// 关掉 = 不再因此开事件 / 发告警；已经开着的照常走完。
package detectorswitch

import (
	"context"
	"errors"

	"AtlHyper/atlhyper_master/shared/model"
)

// ErrUnknownDetector 没有这一项自带检测
var ErrUnknownDetector = errors.New("没有这一项自带检测")

// Gate 某项检测此刻是否开着
type Gate interface {
	Enabled(key model.DetectorKey) bool
}

// Switches 设置页读写开关
type Switches interface {
	Gate
	List() model.DetectorList
	Set(ctx context.Context, key model.DetectorKey, enabled bool) (model.Detector, error)
}
