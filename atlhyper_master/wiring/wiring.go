// Package wiring 主控启动时一样模块怎么造：每个函数造一样东西，并把它的线接好。先造哪样、后造哪样由上一层的 NewMaster 定。
//
// 正式启动（上一层的 NewMaster）与测试里的模拟主控都从这里取：接法只有一份，改了这里两边一起变。
// 它可以用下面所有的组；只有最外面的 atlhyper_master 用它。
package wiring

import "AtlHyper/common/logger"

var log = logger.Module("Master")
