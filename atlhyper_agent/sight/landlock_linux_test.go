package sight

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// 关上以后开不回来，所以每次都另起一个进程（就是这个测试程序），⛔ 不把测试自己关进去
const childEnv = "ATLHYPER_TEST_SIGHT_CHILD"

// child 另起的那个进程要做的
type child struct {
	Dir     string
	ABI     int
	List    []Place
	Refuse  int // 先让 seccomp 拦下 Landlock，回这个错
	Parent  int
	Long    bool // 给的地方多到带不过去：关好了，换不成自己
	Replace bool // 关好之后去换掉几样，再问 Stale
}

func TestMain(m *testing.M) {
	if text := os.Getenv(childEnv); text != "" {
		var c child
		if err := json.Unmarshal([]byte(text), &c); err != nil {
			panic(err)
		}
		c.run()
		return
	}
	os.Exit(m.Run())
}

func (c child) run() {
	if _, again := os.LookupEnv(handedOn); c.Refuse != 0 && !again {
		refuseLandlock(c.Refuse)
	}
	newestABI = c.ABI
	list := slices.Clone(c.List)
	for i := range 45 {
		if c.Long { // 内核给一个环境变量的上限是 128 KiB
			list = append(list, Place{Path: fmt.Sprintf("/%d/%s", i, strings.Repeat("no/", 1200)), Access: Read})
		}
	}
	view := Narrow(list)
	at := func(name string) string { return filepath.Join(c.Dir, name) }
	did := map[string]string{"closed": fmt.Sprint(view.Closed)}
	note := func(what string, err error) {
		did[what] = "ok"
		if errors.Is(err, fs.ErrPermission) || errors.Is(err, unix.EXDEV) {
			did[what] = "no"
		} else if err != nil {
			did[what] = err.Error()
		}
	}
	read := func(name string) error { _, err := os.ReadFile(at(name)); return err }
	note("read given", read("given/deep/a"))
	note("read other", read("other/a"))
	note("read other through a link", read("given/link"))
	_, err := os.Stat(at("other/a"))
	note("stat other", err)
	note("write given", os.WriteFile(at("given/new"), nil, 0o600))
	note("read listed", read("listed/a"))
	_, err = os.ReadDir(at("listed"))
	note("list listed", err)
	_, err = os.ReadDir(at("other"))
	note("list other", err)
	note("write own", errors.Join(os.WriteFile(at("own/x"), []byte("1"), 0o600), os.WriteFile(at("own/x"), []byte("2"), 0o600), os.Mkdir(at("own/d"), 0o700),
		os.Symlink("x", at("own/l")), os.Rename(at("own/x"), at("own/y")), os.Remove(at("own/y")), os.Remove(at("own/l")), os.Remove(at("own/d"))))
	note("signal outside", unix.Kill(c.Parent, 0))
	out, err := exec.Command("cat", at("other/a")).CombinedOutput()
	if strings.Contains(string(out), "Permission denied") || strings.Contains(string(out), "权限不够") {
		err = fs.ErrPermission
	}
	note("a program it starts", err)
	failed := make(chan error, 30) // 每个线程都试一次，不只是换过来的那一个
	for range cap(failed) {
		go func() { runtime.LockOSThread(); failed <- read("other/a") }()
	}
	refused := 0
	for range cap(failed) {
		if errors.Is(<-failed, fs.ErrPermission) {
			refused++
		}
	}
	did["threads refused"] = fmt.Sprint(refused)
	if c.Replace {
		did["stale before"] = view.Stale(c.List)
		if err := errors.Join(os.Rename(at("own/kept.next"), at("own/kept")), os.WriteFile(at("own/swap please"), nil, 0o600)); err != nil {
			did["replace"] = err.Error()
		}
		for range 500 { // 自己换不了，等外面换好
			if _, err := os.Stat(at("swap/next")); err != nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		did["stale replaced"] = view.Stale(c.List)
		did["stale inside"] = view.Stale(places(Read, at("own/kept")))
		did["stale once"], did["stale none"] = view.Stale(once(Read, at("other/a"))), view.Stale(places(Read, at("other/none")))
		did["stale new"] = view.Stale(places(Read, at("given"), at("other/a")))
	}
	_ = json.NewEncoder(os.Stdout).Encode(did)
}

// refuseLandlock 这个进程以后叫 Landlock 都回 code：容器的 seccomp 不认得它时就是这样
func refuseLandlock(code int) {
	filter := []unix.SockFilter{
		{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: 0}, // 是哪一个系统调用
		{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, K: unix.SYS_LANDLOCK_CREATE_RULESET, Jf: 1},
		{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_ERRNO | uint32(code)},
		{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_ALLOW},
	}
	program := unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	runtime.LockOSThread()
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		panic(err)
	}
	if _, _, code := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, unix.SECCOMP_FILTER_FLAG_TSYNC, uintptr(unsafe.Pointer(&program))); code != 0 {
		panic(code)
	}
	runtime.UnlockOSThread()
}

// newTree 几个目录，各放一个文件
func newTree(t *testing.T) (dir string, list []Place) {
	t.Helper()
	dir = t.TempDir()
	for _, name := range []string{"given/deep/a", "other/a", "listed/a", "own/kept", "own/kept.next", "swap/file", "swap/next"} {
		if err := errors.Join(os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o700), os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../other/a", filepath.Join(dir, "given/link")); err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(dir, name) }
	return dir, slices.Concat(places(Read, at("given"), at("not there")), places(List, at("listed")), places(Read, at("own/kept"), at("swap/file")), places(Write, at("own")),
		places(Run, "/usr/bin", "/bin", "/lib", "/lib64", "/usr/lib"), places(Read, "/proc", "/sys"), places(Write, os.DevNull))
}

func (c child) start(t *testing.T) map[string]string {
	t.Helper()
	c.Parent = os.Getpid()
	text, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), childEnv+"="+string(text), "LC_ALL=C")
	var said strings.Builder
	cmd.Stderr = &said
	out, err := cmd.Output()
	did := map[string]string{}
	if err := errors.Join(err, json.Unmarshal(out[strings.LastIndex(strings.TrimSpace(string(out)), "\n")+1:], &did)); err != nil {
		t.Fatalf("%v\n%s\n%s", err, out, said.String())
	}
	did["said"] = said.String() + string(out)
	return did
}

func expect(t *testing.T, did, want map[string]string) {
	t.Helper()
	for _, what := range slices.Sorted(maps.Keys(want)) {
		if did[what] != want[what] {
			t.Errorf("%s：%q，应当是 %q", what, did[what], want[what])
		}
	}
}

// kernelABI 这台的内核是第几版；没有的跳过
func kernelABI(t *testing.T) int {
	t.Helper()
	version, _, code := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if code != 0 {
		t.Skipf("这台的内核没有 Landlock（%v），试不了真的关上", code)
	}
	t.Logf("这台的内核是 Landlock 第 %d 版", version)
	return int(version)
}

// 各版内核上都一样：给了的照给的用，没有给的读不到，每个线程、它起的程序都是
func TestNarrow_OnlyWhatWasGiven(t *testing.T) {
	kernel := kernelABI(t)
	for _, abi := range []int{1, 2, 3, 5, 8} {
		if abi > kernel {
			continue
		}
		dir, list := newTree(t)
		did := child{Dir: dir, ABI: abi, List: list}.start(t)
		want := map[string]string{
			"closed": "true", "read given": "ok", "read other": "no", "read other through a link": "no", "stat other": "ok", "write given": "no",
			"read listed": "no", "list listed": "ok", "list other": "no", "write own": "ok", "a program it starts": "no", "threads refused": "30", "signal outside": "ok",
		}
		if abi >= 6 {
			want["signal outside"] = "no"
		}
		t.Run(fmt.Sprintf("第 %d 版", abi), func(t *testing.T) { expect(t, did, want) })
	}
}

// 关不上的照旧跑，什么都读得到，日志里说得出为什么：没有这一层的内核、seccomp 拦下的、关到一半没有成的
func TestNarrow_GoesOnWithout(t *testing.T) {
	everything := map[string]string{"closed": "false", "read given": "ok", "read other": "ok", "list other": "ok", "write given": "ok", "a program it starts": "ok", "threads refused": "0"}
	for name, code := range map[string]unix.Errno{"内核没有": unix.ENOSYS, "seccomp 不让": unix.EPERM} {
		t.Run(name, func(t *testing.T) {
			dir, list := newTree(t)
			did := child{Dir: dir, ABI: 8, List: list, Refuse: int(code)}.start(t)
			expect(t, did, everything)
			if !strings.Contains(did["said"], code.Error()) {
				t.Errorf("没有说为什么：%s", did["said"])
			}
		})
	}
	t.Run("关好了，换不成自己", func(t *testing.T) {
		kernelABI(t)
		dir, list := newTree(t)
		expect(t, child{Dir: dir, ABI: 8, List: list, Long: true}.start(t), everything)
	})
}

// 换成了另一个、后来才有的看得出来；换了但照样看得到的、只读一次的、还没有的不算
func TestStale(t *testing.T) {
	kernelABI(t)
	dir, list := newTree(t)
	go func() {
		for t.Context().Err() == nil {
			if _, err := os.Stat(filepath.Join(dir, "own/swap please")); err == nil {
				_ = os.Rename(filepath.Join(dir, "swap/next"), filepath.Join(dir, "swap/file"))
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	did := child{Dir: dir, ABI: 8, List: list, Replace: true}.start(t)
	expect(t, did, map[string]string{"closed": "true", "replace": "", "stale before": "", "stale inside": "", "stale once": "", "stale none": "",
		"stale new": filepath.Join(dir, "other/a"), "stale replaced": filepath.Join(dir, "swap/file")})
}
