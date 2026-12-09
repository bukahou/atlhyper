package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/auth/oidc"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway"
	"AtlHyper/atlhyper_master_v2/github"
	"AtlHyper/atlhyper_master_v2/service"
)

// Route 路由表里的一条（方法 + 规格写法的路径 + 权限）
type Route = gateway.RouteDecl

// SpecOp 规格里的一个接口
type SpecOp struct {
	Method      string `json:"method"`
	Path        string `json:"path"`
	Permission  string `json:"permission"`
	OperationID string `json:"operationId,omitempty"`
	Summary     string `json:"summary,omitempty"`
}

// WebCall 前端的一处调用（atlhyper_web/scripts/api-calls.mjs 的输出）
type WebCall struct {
	// Method 空 = 说不准（地址没落到请求调用上，或 fetch 的方法读不出）
	Method string `json:"method"`
	// Path 解析不出的一段写成 {}
	Path string `json:"path"`
	File string `json:"file"`
	Line int    `json:"line"`
	// How call = 从请求调用解析；literal = 源码里的接口路径没落到请求调用上
	How string `json:"how"`
	// Reachable 从 src/app/ 的页面沿引用走得到这处调用
	Reachable bool `json:"reachable"`
}

// WebUnresolved 认出在发请求、但地址解析不出接口路径的调用
type WebUnresolved struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// WebCalls 前端调用清单
type WebCalls struct {
	Calls      []WebCall       `json:"calls"`
	Unresolved []WebUnresolved `json:"unresolved"`
}

// 以下替身只为让路由注册走完：注册时只取处理函数，不调用任何方法
type (
	placeholderService  struct{ service.Service }
	placeholderAI       struct{ ai.AIService }
	placeholderGitHub   struct{ github.Client }
	placeholderSessions struct{ gateway.Sessions }
)

// registeredRoutes 路由表：可选模块全部打开（AI 对话、GitHub、外部身份登录这几组路由只在模块存在时才注册）。
// 路由表新增按模块条件注册的分组时，要在这里把那个模块也打开，否则那组路由不进对账
func registeredRoutes() []Route {
	r := gateway.NewRouter(placeholderService{}, &database.DB{}, placeholderAI{}, nil, placeholderGitHub{}, placeholderSessions{})
	r.SetOIDC(&oidc.Module{})
	r.Handler()
	return r.RegisteredRoutes()
}

// specOperations 规格（api/openapi.yaml）里的全部接口
func specOperations() ([]SpecOp, error) {
	doc, err := contract.Spec()
	if err != nil {
		return nil, err
	}
	var ops []SpecOp
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			perm, _ := op.Extensions["x-permission"].(string)
			ops = append(ops, SpecOp{Method: strings.ToUpper(method), Path: path, Permission: perm, OperationID: op.OperationID, Summary: op.Summary})
		}
	}
	sort.Slice(ops, func(i, j int) bool {
		return routeKey(ops[i].Method, ops[i].Path) < routeKey(ops[j].Method, ops[j].Path)
	})
	return ops, nil
}

// webCallsFromNode 跑前端目录里的 scripts/api-calls.mjs（要 node，且前端目录已装好依赖）
func webCallsFromNode(webDir string) (WebCalls, error) {
	script := filepath.Join(webDir, "scripts", "api-calls.mjs")
	cmd := exec.Command("node", script, webDir)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return WebCalls{}, fmt.Errorf("运行 %s（需要 node，且已在 %s 里 npm ci）: %w", script, webDir, err)
	}
	return decodeWebCalls(stdout.Bytes())
}

// webCallsFromFile 读事先生成好的前端调用清单（node scripts/api-calls.mjs > 文件）
func webCallsFromFile(path string) (WebCalls, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return WebCalls{}, err
	}
	return decodeWebCalls(raw)
}

func decodeWebCalls(raw []byte) (WebCalls, error) {
	var calls WebCalls
	if err := json.Unmarshal(raw, &calls); err != nil {
		return WebCalls{}, fmt.Errorf("前端调用清单不是预期的 JSON: %w", err)
	}
	return calls, nil
}
