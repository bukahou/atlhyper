package diskhealth

import (
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/anatol/smart.go"
)

// 库里各种命令的名字：ATA、SCSI、NVMe 的操作码，SMART 的读法，NVMe 的哪一页
var commandName = regexp.MustCompile(`^(_ATA_[A-Z_]+|_SMART_[A-Z_]+|_SCSI_(INQUIRY|MODE_SENSE_6|READ_CAPACITY_10|ATA_PASSTHRU_16)|nvmeAdmin[A-Z]\w+|nvmeLog[A-Z]\w+)$`)

// checked 带着类型读一个包：同名的方法（盘的 Identify、别的设备的 Identify）分得开
type checked struct {
	files []*ast.File
	info  *types.Info
}

func check(t *testing.T, path, dir string, set *token.FileSet, from types.Importer) checked {
	t.Helper()
	found, err := build.ImportDir(dir, 0) // 只要在这个系统上编译的那几个文件
	if err != nil {
		t.Fatal(err)
	}
	out := checked{info: &types.Info{Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}}}
	for _, name := range found.GoFiles {
		file, err := parser.ParseFile(set, filepath.Join(dir, name), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		out.files = append(out.files, file)
	}
	if _, err := (&types.Config{Importer: from}).Check(path, set, out.files, out.info); err != nil {
		t.Fatal(err)
	}
	return out
}

const libraryPath = "github.com/anatol/smart.go"

// key 函数写成「类型.名字」，常量写名字
func key(o types.Object) string {
	if f, ok := o.(*types.Func); ok { // 字段、常量只有名字
		return strings.TrimPrefix(strings.NewReplacer("(", "", ")", "", "*", "").Replace(f.FullName()), libraryPath+".")
	}
	return o.Name()
}

// uses 一段代码用到了库里的哪些名字
func (c checked) uses(node ast.Node) map[string]bool {
	out := map[string]bool{}
	ast.Inspect(node, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if o := c.info.Uses[id]; o != nil && o.Pkg() != nil && o.Pkg().Path() == libraryPath {
				out[key(o)] = true
			}
		}
		return true
	})
	return out
}

// libraryFunctions 库里每个函数用到了库里的哪些名字
func libraryFunctions(t *testing.T, set *token.FileSet, from types.Importer) map[string]map[string]bool {
	t.Helper()
	pointer := runtime.FuncForPC(funcPC(smart.OpenSata))
	file, _ := pointer.FileLine(pointer.Entry())
	library := check(t, libraryPath, filepath.Dir(file), set, from)
	out := map[string]map[string]bool{}
	for _, file := range library.files {
		for _, one := range file.Decls {
			if f, ok := one.(*ast.FuncDecl); ok && f.Body != nil {
				out[key(library.info.Defs[f.Name])] = library.uses(f.Body)
			}
		}
	}
	return out
}

// commandsFrom 从这几个名字出发，一路会用到哪些命令
func commandsFrom(uses map[string]map[string]bool, names map[string]bool) []string {
	seen, found := map[string]bool{}, map[string]bool{}
	var follow func(map[string]bool)
	follow = func(names map[string]bool) {
		for name := range names {
			if commandName.MatchString(name) {
				found[name] = true
			}
			if !seen[name] {
				seen[name] = true
				follow(uses[name])
			}
		}
	}
	follow(names)
	return slices.Sorted(maps.Keys(found))
}

// 库换了版本、代码多用了库里一个函数，会发的命令就可能变：与名单不一样就不过
func TestAllowedCommands_AreExactlyWhatTheLibrarySends(t *testing.T) {
	set := token.NewFileSet()
	from := importer.ForCompiler(set, "source", nil)
	uses := libraryFunctions(t, set, from)
	here, _ := os.Getwd()
	own, used := check(t, "AtlHyper/atlhyper_agent/diskhealth", here, set, from), map[string]bool{}
	for _, file := range own.files {
		maps.Copy(used, own.uses(file))
	}
	if got, want := commandsFrom(uses, used), slices.Sorted(maps.Keys(allowedCommands)); !slices.Equal(got, want) {
		t.Errorf("会发的命令 = %v\n名单 = %v", got, want)
	}
	for name := range used { // 库顺手读得到序列号，我们一次都不取
		if strings.Contains(name, "Serial") || strings.Contains(name, "WWN") || strings.Contains(name, "SubNQN") {
			t.Errorf("取了认得出是谁的盘的东西：%s", name)
		}
	}
	for _, changes := range []string{"SataDevice.Standby", "SataDevice.SetAPMLevel", "SataDevice.Sleep", "SataDevice.SetIdleTimer"} { // 找得出会改设置的，上面那句才算数
		found := commandsFrom(uses, map[string]bool{changes: true})
		if !slices.ContainsFunc(found, func(name string) bool { return allowedCommands[name] == "" }) {
			t.Errorf("用了 %s 也没有找出名单以外的命令：%v", changes, found)
		}
	}
}

// 自己发的只有一条：不带数据，问的是电源状态
func TestPowerModeCommand(t *testing.T) {
	want := [16]byte{0x85, 0x06, 0x20, 14: 0xe5}
	if got := powerModeCommand(); got != want {
		t.Errorf("命令 = % x，应为 % x", got, want)
	}
	files, _ := filepath.Glob("*.go")
	for _, name := range files {
		source, _ := os.ReadFile(name)
		if !strings.HasSuffix(name, "_test.go") && name != "power_linux.go" && regexp.MustCompile(`unix\.|syscall\.|O_WRONLY|O_RDWR`).Match(source) {
			t.Errorf("%s 自己碰了设备，只有 power_linux.go 可以", name)
		}
	}
}

func TestAwakeBy(t *testing.T) {
	descriptor := func(mode, status byte) []byte {
		return append([]byte{0x72, 1, 0, 0x1d, 0, 0, 0, 14}, 0x09, 12, 0, 0, 0, mode, 0, 0, 0, 0, 0, 0, 0, status)
	}
	fixed := func(mode byte) []byte {
		return []byte{0xf0, 0, 1, 0, 0x50, 0, mode, 10, 0, 0, 0, 0, 0, 0x1d, 0, 0, 0, 0}
	}
	for name, c := range map[string]struct {
		sense         []byte
		awake, unsure bool
	}{
		"在转":          {sense: descriptor(0xff, 0x50), awake: true},
		"闲着还在转":       {sense: descriptor(0x81, 0x50), awake: true},
		"停转了":         {sense: descriptor(0x00, 0x50)},
		"停转了，另一种睡法":   {sense: descriptor(0x01, 0x50)},
		"老的写法，停转了":    {sense: fixed(0x00)},
		"老的写法，在转":     {sense: fixed(0xff), awake: true},
		"盘不认得":        {sense: descriptor(0xff, 0x51), unsure: true},
		"没有见过的状态":     {sense: descriptor(0x33, 0x50), unsure: true},
		"盒子不认得这条命令":   {sense: []byte{0x70, 0, 5, 0, 0, 0, 0, 10, 0, 0, 0, 0, 0x20, 0, 0, 0, 0, 0}, unsure: true},
		"答了，里面没有寄存器":  {sense: []byte{0x72, 1, 0, 0x1d, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, unsure: true},
		"一片零（没有写回东西）": {sense: make([]byte, 64), unsure: true},
		"什么都没有":       {unsure: true},
	} {
		if awake, err := awakeBy(c.sense); awake != c.awake || (err != nil) != c.unsure {
			t.Errorf("%s：醒着 = %v、%v", name, awake, err)
		}
	}
}
