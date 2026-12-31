// 给测试用：说出编进来的采集器的库是哪一版
package main

import (
	"fmt"

	"AtlHyper/common/embeddedcollector"
)

func main() { fmt.Print(embeddedcollector.LibraryVersion()) }
