package handler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// viewErrorScopes 新界面直接取数的处理函数（页面按出错响应里的 code 说原因）：这些地方非 500 的出错一律带 code
var viewErrorScopes = []string{"k8s", "observe", "slo", "aiops", "event.go", "autonomy.go"}

// exemptStatus 不必带 code 的：405（路由已按方法登记，走不到）、401（认证中间件之后一定有登录主体，走不到）
var exemptStatus = map[string]bool{"StatusMethodNotAllowed": true, "StatusUnauthorized": true, "StatusInternalServerError": true}

// 不带 code 的出错（WriteError / writeError 的非 500 调用）都要改成 WriteViewError
func TestViewErrors_NewUIHandlersCarryCode(t *testing.T) {
	var files []string
	for _, scope := range viewErrorScopes {
		if strings.HasSuffix(scope, ".go") {
			files = append(files, scope)
			continue
		}
		matches, err := filepath.Glob(filepath.Join(scope, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		if len(matches) == 0 { // 文件夹改了名或挪走了，就什么都不查了
			t.Fatalf("%s 里没有 Go 文件：viewErrorScopes 改成新位置", scope)
		}
		files = append(files, matches...)
	}
	var bad []string
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) < 2 {
				return true
			}
			name := ""
			switch fn := call.Fun.(type) {
			case *ast.Ident:
				name = fn.Name
			case *ast.SelectorExpr:
				name = fn.Sel.Name
			}
			if name != "WriteError" && name != "writeError" {
				return true
			}
			status, ok := call.Args[1].(*ast.SelectorExpr)
			if !ok || !exemptStatus[status.Sel.Name] {
				bad = append(bad, fset.Position(call.Pos()).String())
			}
			return true
		})
	}
	if len(bad) > 0 {
		t.Errorf("新界面用到的处理函数里，这些出错不带 code（改用 WriteViewError）：\n%s", strings.Join(bad, "\n"))
	}
}
