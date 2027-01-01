// Package wiring 启动时把主控各组接起来的装配函数里，检测情形的测试也要用的那几样。
//
// 正式启动（上一层的 NewMaster）与测试里的模拟主控都从这里取：接法只有一份，改了这里两边一起变。
// 它可以用下面所有的组；只有最外面的 atlhyper_master 用它。
package wiring

import "AtlHyper/common/logger"

var log = logger.Module("Master")
