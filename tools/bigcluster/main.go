// bigcluster 看 Agent 与主控撑得住多大的集群：本机起一个假的 K8s 列表接口，真的 Agent 从它采集、推给真的主控，
// 量两边的耗时、内存、CPU 与流量。不连任何真的集群。
//
//	go build -o /tmp/bigcluster ./tools/bigcluster
//	/tmp/bigcluster run -nodes 100 -pods-per-node 30 -traced 200
//
//	/tmp/bigcluster environment -flavor k3s-nginx
//
// environment 造一种环境（k3s 加 nginx、没有入口……），给出主控对它的环境体检。
// run 与 environment 会把自己再起两份（agent、master），环境变量只给要用的那几个。
package main

import (
	"fmt"
	"os"
)

func main() {
	mode := ""
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	var err error
	switch mode {
	case "run":
		err = run(os.Args[2:])
	case "environment":
		err = runEnvironment(os.Args[2:])
	case "agent":
		err = runAgent()
	case "master":
		err = runMaster()
	default:
		err = fmt.Errorf("用法：bigcluster run [选项]，或 bigcluster environment -flavor <哪一种>（-h 看选项）")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
