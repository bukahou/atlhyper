package main

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// heavyTest 登记过的一个重的测试
type heavyTest struct{ pkg, name string }

// registeredHeavy 从源码里读出 norace.Register 登记的测试；包写成 ./ 开头、相对 root 的目录
func registeredHeavy(root string) ([]heavyTest, error) {
	var found []heavyTest
	err := walkTestFiles(root, func(pkg string, file *ast.File) error {
		var bad error
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !isCallOf(call, "norace", "Register") {
				return true
			}
			for _, arg := range call.Args {
				lit, ok := arg.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					bad = fmt.Errorf("%s 的 norace.Register 里要直接写测试的名字", pkg)
					return false
				}
				name, err := strconv.Unquote(lit.Value)
				if err != nil {
					bad = err
					return false
				}
				found = append(found, heavyTest{pkg, name})
			}
			return true
		})
		return bad
	})
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("%s 里一个登记过的重的测试都没找到", root)
	}
	slices.SortFunc(found, func(a, b heavyTest) int { return cmp.Or(cmp.Compare(a.pkg, b.pkg), cmp.Compare(a.name, b.name)) })
	return slices.Compact(found), nil
}

// aboutHeavy 文件里提到登记处或 -short
var aboutHeavy = regexp.MustCompile(`norace\.|withoutRace\.|testing\.Short`)

func isCallOf(call *ast.CallExpr, pkg, name string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == pkg
}

// walkTestFiles 走一遍仓库里全部的测试文件
func walkTestFiles(root string, visit func(pkg string, file *ast.File) error) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); path != root && (name == "node_modules" || name == "testdata" || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !aboutHeavy.Match(content) {
			return nil // 与轻重无关的不用解析
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, content, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		dir, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		return visit("./"+filepath.ToSlash(dir), file)
	})
}

// onlyPackages 只留这几个包里的；写了没有登记过的包就失败，不当成「没有要跑的」
func onlyPackages(all []heavyTest, pkgs []string) ([]heavyTest, error) {
	if len(pkgs) == 0 {
		return all, nil
	}
	for _, p := range pkgs {
		if !slices.ContainsFunc(all, func(h heavyTest) bool { return h.pkg == p }) {
			return nil, fmt.Errorf("%s 里没有登记过的重的测试", p)
		}
	}
	return slices.DeleteFunc(slices.Clone(all), func(h heavyTest) bool { return !slices.Contains(pkgs, h.pkg) }), nil
}

// slowSeconds 单独跑明显慢的，按 4 核量的秒数，分份时用来分匀；没写的按 defaultSeconds 算。只影响分得匀不匀，不影响跑不跑
var slowSeconds = map[string]int{
	"TestRandomScenarios_SameEveryTime": 30, "TestDetectionScenarios": 27, "TestMigrate_EveryVersionWithData": 24, "TestUsualShapesStayQuiet": 18,
	"TestNewUsual_StaysQuietThenWorseIsTold": 12, "TestNewUsual_BackToNormalThenWorseIsTold": 12, "TestNewUsual_MasterRestartAndUndo": 10,
	"TestOneCause": 11, "TestRandomScenarios": 11, "TestRandomScenarios_More": 11, "TestClaims": 10, "TestSchemaImage_SameAsDirectMigration": 9, "TestSnapshotFlow_SameAsRecorded": 8,
	"TestNewUsual_EntryFailsByChance": 8, "TestNewUsual_FixedErrorLine": 6, "TestNewUsual_CallersStayQuiet": 6, "TestRandomScenarios_TenSeconds": 6,
}

const defaultSeconds = 3

// splitShards 分成 of 份：慢的先分，每个放进现在最轻的一份。同一份名单分出来总是一样，每个正好在一份里
func splitShards(tests []heavyTest, of int) [][]heavyTest {
	seconds := func(h heavyTest) int { return cmp.Or(slowSeconds[h.name], defaultSeconds) }
	slowFirst := slices.SortedStableFunc(slices.Values(tests), func(a, b heavyTest) int { return cmp.Compare(seconds(b), seconds(a)) })
	shards, load := make([][]heavyTest, of), make([]int, of)
	for _, h := range slowFirst {
		lightest := slices.Index(load, slices.Min(load))
		shards[lightest] = append(shards[lightest], h)
		load[lightest] += seconds(h)
	}
	return shards
}
