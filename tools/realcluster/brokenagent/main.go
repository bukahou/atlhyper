// brokenagent 真机测试用的一版 Agent：说得出自己是哪一版，一跑就退出
package main

import (
	"fmt"
	"os"

	"AtlHyper/common/buildinfo"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println(buildinfo.Version())
		return
	}
	fmt.Fprintln(os.Stderr, "这一版起不来")
	os.Exit(1)
}
