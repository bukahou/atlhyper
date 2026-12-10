// apireconcile 对账：Master 网关的路由表、接口规格（api/openapi.yaml）、前端实际调用的接口，三份清单算差集。
//
// 用法（在仓库根目录）：
//
//	go run ./tools/apireconcile [-web atlhyper_web] [-json 结果.json] [-calls 前端调用.json] [-check]
//
// 摘要打到标准输出；-json 另把完整结果写成 JSON。
// -check（CI 用）：路由表与前端调用之间的差集要么在 pending.go（待定，只减不增、每条写原因）里，要么不通过（退出码 1）；
// 规格与路由表之间的差集由网关的规格测试守（go test），不在这里查。
// 前端调用默认现跑 atlhyper_web/scripts/api-calls.mjs（要 node，且前端目录已 npm ci）；
// -calls 改读事先生成好的清单（node atlhyper_web/scripts/api-calls.mjs > 文件）。
//
// 三份清单的出处：
//   - 路由表：gateway.Router 注册时登记的声明（与 ServeMux 实际注册的一一对应），可选模块全部打开
//   - 规格：内嵌的 openapi.yaml（api/contract 解析）
//   - 前端：TypeScript 语法树 + 类型检查器解析出的请求地址，见 api-calls.mjs 的说明（含认不出的写法）
//
// 差集：后端有、前端没调用 · 规格有、后端没注册 · 后端有、规格没写 · 前端调用了、后端没有。
// 不需要界面的路由列在 no_ui.go，单独成一类。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
)

func main() {
	webDir := flag.String("web", "atlhyper_web", "前端目录")
	jsonOut := flag.String("json", "", "完整结果写成 JSON 的文件（不写则只打摘要）")
	callsFile := flag.String("calls", "", "事先生成好的前端调用清单（不写则现跑 api-calls.mjs）")
	check := flag.Bool("check", false, "差集不在 pending.go 里、或名单有错时退出码 1（CI 用）")
	flag.Parse()

	if err := run(*webDir, *jsonOut, *callsFile, *check); err != nil {
		fmt.Fprintln(os.Stderr, "apireconcile:", err)
		os.Exit(1)
	}
}

func run(webDir, jsonOut, callsFile string, check bool) error {
	spec, err := specOperations()
	if err != nil {
		return err
	}
	var web WebCalls
	if callsFile != "" {
		web, err = webCallsFromFile(callsFile)
	} else {
		web, err = webCallsFromNode(webDir)
	}
	if err != nil {
		return err
	}

	res := Reconcile(registeredRoutes(), spec, web, noUIRoutes)
	if jsonOut != "" {
		raw, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(jsonOut, append(raw, '\n'), 0o644); err != nil {
			return err
		}
	}
	writeSummary(os.Stdout, res)
	if !check {
		return nil
	}
	problems := Check(res, pendingGaps)
	fmt.Fprintf(os.Stdout, "\n## 对账检查（待定名单：tools/apireconcile/pending.go）：%d 条不通过\n", len(problems))
	for _, p := range problems {
		fmt.Fprintf(os.Stdout, "  %s\n", p)
	}
	if len(problems) > 0 {
		return fmt.Errorf("对账检查不通过：%d 条（见上）", len(problems))
	}
	return nil
}
