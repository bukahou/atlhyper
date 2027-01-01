package handler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// 回 500 一律留下原因：用 WriteInternalError / WriteInternalErrorNoCause，或同一段里先记一条日志。
// 只回一句「查询失败」、日志里什么都没有的，出了事查不出是哪一步
func TestInternalErrors_LeaveCause(t *testing.T) {
	seen := 0
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			for i, stmt := range statementsOf(n) {
				if !writes500(stmt) {
					continue
				}
				seen++
				if !anyLogged(statementsOf(n)[:i]) {
					t.Errorf("%s：回 500 没有留下原因，改用 WriteInternalError", fset.Position(stmt.Pos()))
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen < 5 {
		t.Errorf("只找到 %d 处，扫描没有起作用", seen)
	}
}

func statementsOf(n ast.Node) []ast.Stmt {
	switch s := n.(type) {
	case *ast.BlockStmt:
		return s.List
	case *ast.CaseClause:
		return s.Body
	}
	return nil
}

// writes500 这一句直接写了 500（状态写成常量的）
func writes500(stmt ast.Stmt) bool {
	e, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := e.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	for _, arg := range call.Args {
		if sel, ok := arg.(*ast.SelectorExpr); ok && sel.Sel.Name == "StatusInternalServerError" {
			return true
		}
	}
	return false
}

// anyLogged 前面有没有用日志器记过 WARN / ERROR
func anyLogged(before []ast.Stmt) (logged bool) {
	for _, stmt := range before {
		ast.Inspect(stmt, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
					by, _ := sel.X.(*ast.Ident)
					level := strings.TrimSuffix(sel.Sel.Name, "Context")
					logged = logged || by != nil && strings.HasSuffix(strings.ToLower(by.Name), "log") && (level == "Warn" || level == "Error")
				}
			}
			return !logged
		})
	}
	return logged
}
