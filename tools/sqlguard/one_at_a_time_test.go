package sqlguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// 一条写里又读正在写的那张表的（数过没到上限才写、还没有才写、接着最大的往后排），两个人同时来会各看各的、都写进去：
// 仓库层里用到它的那个函数要先排队（repo.oneAtATime 一类）。方言里看得出来的是写法，所以从 MySQL 的那一份里找，
// 再看仓库层里用它的函数排了没有：先找同名的文件，那里没有用到的找全部

// needNoTurn 不用排的，写明为什么；键是「仓库层的文件:函数」
var needNoTurn = map[string]string{
	"action_plan.go:transitionIn":                 "在别人的事务里做，开事务的都排过了",
	"incident_owner.go:change":                    "在别人的事务里做，开事务的都排过了",
	"aiops_incident_k8s_events.go:UpsertK8sEvent": "一个集群的事件只有它的检测引擎在写，一条一条来",
	"aiops_incident_link.go:UpsertImpact":         "一个集群的事件只有它的检测引擎在写，一条一条来",
}

var queues = regexp.MustCompile(`^(oneAtATime|oneAtATimeWith|execOneAtATime|takeTurn)$`)

// readsWhatItWrites 一个文件里，哪些函数的语句写一张表、又在同一条里读它
func readsWhatItWrites(file *ast.File, set *token.FileSet) (methods []string) {
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		part := &ast.File{Name: file.Name, Decls: []ast.Decl{fn}}
		for _, l := range literals(part, set) {
			m := changedTable.FindStringSubmatchIndex(l.what)
			if m != nil && regexp.MustCompile(`\b(FROM|JOIN)\s+`+l.what[m[2]:m[3]]+`\b`).MatchString(l.what[m[1]:]) {
				methods = append(methods, fn.Name.Name)
				break
			}
		}
	}
	return methods
}

// callers 一个文件里用到 method 的函数，排了队没有
func callers(file *ast.File, method string) map[string]bool {
	out := map[string]bool{}
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		uses, queued := false, false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				uses = uses || n.Sel.Name == method
			case *ast.Ident:
				queued = queued || queues.MatchString(n.Name)
			}
			return true
		})
		if uses {
			out[fn.Name.Name] = queued
		}
	}
	return out
}

func parseDir(t *testing.T, dir string, set *token.FileSet) map[string]*ast.File {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(repoRoot, dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]*ast.File{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(path)] = file
	}
	return files
}

func TestCheckThenWrite_TakesTurns(t *testing.T) {
	set := token.NewFileSet()
	repo := parseDir(t, storeDir+"repo", set)
	found, needed := 0, map[string]bool{}
	for name, dialect := range parseDir(t, mysqlDir, set) {
		for _, method := range readsWhatItWrites(dialect, set) {
			found++
			used := map[string]bool{}
			if same := repo[name]; same != nil {
				for caller, queued := range callers(same, method) {
					used[name+":"+caller] = queued
				}
			}
			elsewhere := len(used) == 0
			for other, file := range repo {
				if elsewhere && name != other {
					for caller, queued := range callers(file, method) {
						used[other+":"+caller] = queued
					}
				}
			}
			if len(used) == 0 {
				t.Errorf("mysql/%s 的 %s 先看再写，仓库层里没有找到谁在用", name, method)
			}
			for caller, queued := range used {
				if needed[caller] = needed[caller] || !queued; !queued && needNoTurn[caller] == "" {
					t.Errorf("仓库层的 %s 用了 %s：这一条写之前要先看同一张表别的行，两个人同时来会都写进去。"+
						"放进 oneAtATime 里做；确实只有一处在写的，在 needNoTurn 里写明为什么", caller, method)
				}
			}
		}
	}
	if found < 10 {
		t.Errorf("只认出 %d 条先看再写的，这条检查多半认不出来了", found)
	}
	for key := range needNoTurn {
		if !needed[key] {
			t.Errorf("needNoTurn 里的 %s 已经用不上了，删掉", key)
		}
	}
}
