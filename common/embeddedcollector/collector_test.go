package embeddedcollector

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 写进指标来源的是采集器的库的版本，不是我们的：与用官方程序时存下的一样。
//
// 真的编一个程序出来问：go test 编的测试程序，Go 1.26 不把用到的模块写进去（go build 编的一直有），在测试里直接叫读不到
func TestLibraryVersion_InABuiltProgram(t *testing.T) {
	program := filepath.Join(t.TempDir(), "libraryversion")
	run := func(name string, args ...string) string {
		out, err := exec.Command(name, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s %q：%v\n%s", name, args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("go", "build", "-o", program, "./testdata/libraryversion")
	want := strings.TrimPrefix(run("go", "list", "-m", "-f", "{{.Version}}", collectorModule), "v")
	if got := run(program); got != want || got == "" {
		t.Errorf("程序里读到 %q，go.mod 里是 %q", got, want)
	}
}
