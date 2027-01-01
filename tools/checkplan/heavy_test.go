package main

import (
	"go/ast"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// 登记的都读得到，而且真有这个测试、它自己也去问登记处（不问的话 -short 时不会跳过，轻的那一套就慢下来）
func TestRegisteredHeavy(t *testing.T) {
	all, err := registeredHeavy(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []heavyTest{ // 阳性对照：三个包里各认得一个
		{"./atlhyper_master/scenarios", "TestDetectionScenarios"}, {"./atlhyper_master/detect/aiops/sustained", "TestUsualShapesStayQuiet"}, {"./atlhyper_master/store/database/sqlite", "TestMigrate_EveryVersionWithData"},
	} {
		if !slices.Contains(all, want) {
			t.Errorf("没读到 %v", want)
		}
	}
	asks := map[heavyTest]bool{}
	err = walkTestFiles(repoRoot, func(pkg string, file *ast.File) error {
		for _, d := range file.Decls {
			f, ok := d.(*ast.FuncDecl)
			if !ok || f.Recv != nil {
				continue
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok && isCallOf(call, "withoutRace", "Rerun") && len(call.Args) == 2 {
					if name, ok := call.Args[1].(*ast.BasicLit); ok && name.Value == `"`+f.Name.Name+`"` {
						asks[heavyTest{pkg, f.Name.Name}] = true
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range all {
		if !asks[h] {
			t.Errorf("%s 登记了 %s，但没有这个测试，或者它没有调 withoutRace.Rerun(t, %q)", h.pkg, h.name, h.name)
		}
	}
	for name := range slowSeconds {
		if !slices.ContainsFunc(all, func(h heavyTest) bool { return h.name == name }) {
			t.Errorf("slowSeconds 里的 %s 没有登记", name)
		}
	}
}

// 只有登记处能让测试在 -short 时跳过：别处自己看 testing.Short()，那个测试就不在重的名单里，哪边都不跑
func TestOnlyRegisteredTestsAreSkipped(t *testing.T) {
	var asking []string
	err := walkTestFiles(repoRoot, func(pkg string, file *ast.File) error {
		ast.Inspect(file, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && isCallOf(call, "testing", "Short") {
				asking = append(asking, pkg)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"./common/norace"}; !slices.Equal(slices.Compact(asking), want) { // 登记处自己的测试是阳性对照
		t.Errorf("看 testing.Short() 的包 = %v，应只有 %v；重的测试请登记到 norace.Register", asking, want)
	}
}

// 分成几份，每个都正好在一份里，而且分得差不多匀
func TestSplitShards(t *testing.T) {
	all, err := registeredHeavy(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	for of := 1; of <= 4; of++ {
		var together []heavyTest
		for i, shard := range splitShards(all, of) {
			if len(shard) == 0 {
				t.Errorf("分成 %d 份时第 %d 份是空的", of, i+1)
			}
			together = append(together, shard...)
		}
		less := func(a, b heavyTest) int { return strings.Compare(a.pkg+a.name, b.pkg+b.name) }
		if !slices.Equal(slices.SortedFunc(slices.Values(together), less), slices.SortedFunc(slices.Values(all), less)) {
			t.Errorf("分成 %d 份合起来不是正好每个一次", of)
		}
	}
}

func TestOnlyPackages(t *testing.T) {
	all := []heavyTest{{"./a", "TestA"}, {"./b", "TestB"}}
	if got, err := onlyPackages(all, []string{"./b"}); err != nil || !slices.Equal(got, all[1:]) {
		t.Errorf("得到 %v %v", got, err)
	}
	if _, err := onlyPackages(all, []string{"./c"}); err == nil {
		t.Error("没有登记过的包该失败，不能当成没有要跑的")
	}
}

const sampleTests = `package sample

import "testing"

func TestGood(t *testing.T)  { t.Run("里面", func(t *testing.T) {}) }
func TestBad(t *testing.T)   { t.Run("里面", func(t *testing.T) { t.Error("算出来是 3，应为 2") }) }
func TestAway(t *testing.T)  { t.Skip("没有环境") }
func TestCrash(t *testing.T) { panic("炸了") }
`

// 登记的有一个没过、被跳过、没跑到，都算失败，说得出是哪个；没过的打出最后几行
func TestRunHeavy_EveryOneMustPass(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"go.mod": "module sample\n\ngo 1.26\n", "sample_test.go": sampleTests, "broken/broken_test.go": "package broken\n\nfunc TestX(\n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		tests []heavyTest
		wrong string // 空 = 该过
		shown string
	}{
		"都过":     {[]heavyTest{{".", "TestGood"}}, "", "1/1  pass  TestGood"},
		"有一个没过":  {[]heavyTest{{".", "TestGood"}, {".", "TestBad"}}, ". 的 TestBad 没过", "算出来是 3，应为 2"},
		"被跳过":    {[]heavyTest{{".", "TestGood"}, {".", "TestAway"}}, ". 的 TestAway 被跳过了", "没有环境"},
		"没有这个测试": {[]heavyTest{{".", "TestGood"}, {".", "TestGone"}}, ". 的 TestGone 没有跑完", "TestGood"},
		"崩了":     {[]heavyTest{{".", "TestCrash"}}, ". 的 TestCrash 没过", "炸了"},
		"编译不过":   {[]heavyTest{{".", "TestGood"}, {"./broken", "TestX"}}, "./broken 的 TestX 没有跑完", "broken_test.go"},
	} {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			err := runHeavy(dir, c.tests, time.Minute, &out)
			if c.wrong == "" && err != nil || c.wrong != "" && (err == nil || !strings.Contains(err.Error(), c.wrong)) {
				t.Errorf("得到 %v，应说「%s」", err, c.wrong)
			}
			if !strings.Contains(out.String(), c.shown) {
				t.Errorf("该打出「%s」：\n%s", c.shown, out.String())
			}
		})
	}
}
