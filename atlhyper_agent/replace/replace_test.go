package replace

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"AtlHyper/common/agentrelease"
	"AtlHyper/model_v3/machine"
)

const (
	oldProgram = "the program that is installed"
	newProgram = "a newer program"
	newVersion = "dev-2222222"
)

var builtNow = time.Unix(1767088800, 0)

// bench 一台「机器」：几个目录、一把钥匙、一个假的服务
type bench struct {
	*replacer
	t        *testing.T
	sign     ed25519.PrivateKey
	restarts int
	// started 每次重启以后，用着的程序起来做什么
	started func(program string)
	exited  bool
}

func (b *bench) Restart(context.Context) error {
	b.restarts++
	b.exited = false
	_ = os.Remove(b.places.Healthy()) // 服务停下时 systemd 把这个目录删掉
	if b.started != nil {
		b.started(b.read(b.places.Program()))
	}
	return nil
}

func (b *bench) Exited(context.Context) (bool, error) { return b.exited, nil }

func newBench(t *testing.T) *bench {
	t.Helper()
	private, public, err := agentrelease.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	b := &bench{t: t}
	keys, err := agentrelease.ParseKeys("test " + public)
	if err != nil {
		t.Fatal(err)
	}
	if b.sign, err = agentrelease.ParsePrivateKey(private); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	places := Places{Programs: filepath.Join(root, "opt"), State: filepath.Join(root, "state"), Runtime: filepath.Join(root, "run")}
	for _, dir := range []string{places.Programs + "/bin", places.State, places.Runtime} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	b.replacer = &replacer{places: places, keys: keys, service: b, within: 300 * time.Millisecond, every: 5 * time.Millisecond,
		installed: installed{version: "dev-1111111", built: builtNow, os: "linux", arch: "amd64"}}
	b.write(places.Program(), oldProgram, 0o755)
	b.write(places.scriptNote(), "atlhyper-agent dev-1111111", 0o644)
	b.started = b.healthyWhenNew
	return b
}

// healthyWhenNew 新的起来就说自己成了
func (b *bench) healthyWhenNew(program string) {
	if program == newProgram {
		b.write(b.places.Healthy(), newVersion+"\n", 0o644)
	}
}

func (b *bench) write(file, content string, mode os.FileMode) {
	b.t.Helper()
	if err := os.WriteFile(file, []byte(content), mode); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) read(file string) string {
	content, err := os.ReadFile(file)
	if err != nil {
		return "没有：" + err.Error()
	}
	return string(content)
}

func (b *bench) release(program string) agentrelease.Release {
	sum := sha256.Sum256([]byte(program))
	return agentrelease.Release{Version: newVersion, OS: "linux", Arch: "amd64", Built: builtNow.Add(time.Hour), Size: int64(len(program)), SHA256: hex.EncodeToString(sum[:])}
}

func (b *bench) signed(r agentrelease.Release) agentrelease.Release {
	b.t.Helper()
	out, err := r.SignedWith(b.sign)
	if err != nil {
		b.t.Fatal(err)
	}
	return out
}

// handOver 没有特权的那一边放好一份、写下请求
func (b *bench) handOver(r agentrelease.Release, program string) {
	b.write(b.places.DownloadedRelease(), string(r.Encode()), 0o600)
	b.write(b.places.DownloadedProgram(), program, 0o600)
	b.write(b.places.Request(), "", 0o644)
}

// ended 做完以后：用着的是哪一份、记下的怎样、没有留下别的
func (b *bench) ended(program string, result Result, reason machine.UpdateReason) {
	b.t.Helper()
	if got := b.read(b.places.Program()); got != program {
		b.t.Errorf("用着的是 %q", got)
	}
	if info, err := os.Stat(b.places.Program()); err != nil || info.Mode().Perm() != 0o755 {
		b.t.Errorf("用着的跑不了：%v %v", info, err)
	}
	outcome, err := ReadRecord(b.places.Outcome())
	if err != nil || outcome.Result != result || outcome.Reason != reason {
		b.t.Errorf("记下的是 %+v（%v），应当是 %s %s", outcome, err, result, reason)
	}
	b.nothingLeft()
}

func (b *bench) nothingLeft() {
	b.t.Helper()
	for _, file := range []string{b.places.next(), b.places.previous(), b.places.Trying(), b.places.Request()} {
		if _, err := os.Lstat(file); err == nil {
			b.t.Errorf("还留着 %s", filepath.Base(file))
		}
	}
}

func TestReplace_NewOneWorks(t *testing.T) {
	b := newBench(t)
	b.handOver(b.signed(b.release(newProgram)), newProgram)
	if err := b.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	b.ended(newProgram, ResultOK, "")
	if b.restarts != 1 {
		t.Errorf("重启了 %d 次", b.restarts)
	}
	if outcome, _ := ReadRecord(b.places.Outcome()); outcome.Version != newVersion || outcome.From != "dev-1111111" {
		t.Errorf("记下的是 %+v", outcome)
	}
	if _, err := os.Stat(b.places.scriptNote()); err == nil {
		t.Error("安装脚本记着的还是换之前的那一份")
	}
}

// 新的不成：起来就退出的当场换回来；起得来但指标送不到的，时限到了换回来
func TestReplace_PutsTheOldOneBack(t *testing.T) {
	for name, tc := range map[string]struct {
		started func(b *bench)
		reason  machine.UpdateReason
	}{
		"起来就退出":     {func(b *bench) { b.exited = true }, machine.ReasonExited},
		"指标送不到":     {func(*bench) {}, machine.ReasonNotReaching},
		"说成了的是别的版本": {func(b *bench) { b.write(b.places.Healthy(), "dev-1111111\n", 0o644) }, machine.ReasonNotReaching},
		"说成了的是软链接": {func(b *bench) {
			b.write(b.places.State+"/x", newVersion, 0o644)
			_ = os.Symlink(b.places.State+"/x", b.places.Healthy())
		}, machine.ReasonNotReaching},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.started = func(program string) {
				if program == newProgram {
					tc.started(b)
				}
			}
			if tc.reason == machine.ReasonExited {
				b.within = time.Hour // 不等到时限
			}
			b.handOver(b.signed(b.release(newProgram)), newProgram)
			if err := b.run(t.Context()); err != nil {
				t.Fatal(err)
			}
			b.ended(oldProgram, ResultKept, tc.reason)
			if b.restarts != 2 {
				t.Errorf("要重启两次：换上、换回来；重启了 %d 次", b.restarts)
			}
		})
	}
}

// 没有特权的那一边给的，哪里不对都不换，也不重启
func TestReplace_Refuses(t *testing.T) {
	otherKey := func(b *bench) ed25519.PrivateKey { return newBench(b.t).sign }
	for name, tc := range map[string]struct {
		handOver func(b *bench)
		reason   machine.UpdateReason
	}{
		"没有签名": {func(b *bench) { b.handOver(b.release(newProgram), newProgram) }, machine.ReasonUnsigned},
		"别的钥匙签的": {func(b *bench) {
			r, _ := b.release(newProgram).SignedWith(otherKey(b))
			b.handOver(r, newProgram)
		}, machine.ReasonSignature},
		"一把信得过的都没有": {func(b *bench) {
			b.handOver(b.signed(b.release(newProgram)), newProgram)
			b.keys = nil
		}, machine.ReasonSignature},
		"签过之后改了说明": {func(b *bench) {
			b.handOver(b.signed(b.release(newProgram)), newProgram)
			text := b.read(b.places.DownloadedRelease())
			b.write(b.places.DownloadedRelease(), strings.Replace(text, newVersion, "dev-3333333", 1), 0o600)
		}, machine.ReasonSignature},
		"改过的程序，一样长": {func(b *bench) {
			b.handOver(b.signed(b.release(newProgram)), strings.Replace(newProgram, "newer", "worse", 1))
		}, machine.ReasonDamaged},
		"后面多了几个字": {func(b *bench) { b.handOver(b.signed(b.release(newProgram)), newProgram+"more") }, machine.ReasonDamaged},
		"只有一半":    {func(b *bench) { b.handOver(b.signed(b.release(newProgram)), newProgram[:5]) }, machine.ReasonDamaged},
		"更旧的": {func(b *bench) {
			r := b.release(newProgram)
			r.Built = builtNow.Add(-time.Second)
			b.handOver(b.signed(r), newProgram)
		}, machine.ReasonOlder},
		"一样新的": {func(b *bench) {
			r := b.release(newProgram)
			r.Built = builtNow
			b.handOver(b.signed(r), newProgram)
		}, machine.ReasonOlder},
		"说不出装着的是什么时候的": {func(b *bench) {
			b.handOver(b.signed(b.release(newProgram)), newProgram)
			b.installed.built = time.Time{}
		}, machine.ReasonUnproven},
		"别的架构的": {func(b *bench) {
			r := b.release(newProgram)
			r.Arch = "arm64"
			b.handOver(b.signed(r), newProgram)
		}, machine.ReasonPlatform},
		"别的系统的": {func(b *bench) {
			r := b.release(newProgram)
			r.OS = "darwin"
			b.handOver(b.signed(r), newProgram)
		}, machine.ReasonPlatform},
		"什么都没有放": {func(b *bench) { b.write(b.places.Request(), "", 0o644) }, machine.ReasonDamaged},
		"说明是软链接": {func(b *bench) {
			b.handOver(b.signed(b.release(newProgram)), newProgram)
			b.replaceWithLink(b.places.DownloadedRelease())
		}, machine.ReasonDamaged},
		"程序是软链接": {func(b *bench) {
			b.handOver(b.signed(b.release(newProgram)), newProgram)
			b.replaceWithLink(b.places.DownloadedProgram())
		}, machine.ReasonDamaged},
		"程序是一根管道": {func(b *bench) {
			b.handOver(b.signed(b.release(newProgram)), newProgram)
			_ = os.Remove(b.places.DownloadedProgram())
			if err := syscall.Mkfifo(b.places.DownloadedProgram(), 0o600); err != nil {
				b.t.Fatal(err)
			}
		}, machine.ReasonDamaged},
		"程序是一个目录": {func(b *bench) {
			b.handOver(b.signed(b.release(newProgram)), newProgram)
			_ = os.Remove(b.places.DownloadedProgram())
			_ = os.Mkdir(b.places.DownloadedProgram(), 0o755)
		}, machine.ReasonDamaged},
		"说明很大": {func(b *bench) {
			b.handOver(b.signed(b.release(newProgram)), newProgram)
			if err := os.Truncate(b.places.DownloadedRelease(), 1<<20); err != nil {
				b.t.Fatal(err)
			}
		}, machine.ReasonDamaged},
		"核对完说明，程序让人换了": {func(b *bench) {
			b.handOver(b.signed(b.release(newProgram)), newProgram)
			b.reached = func(point string) {
				if point == "核对完说明" {
					b.write(b.places.DownloadedProgram(), strings.Replace(newProgram, "newer", "worse", 1), 0o600)
				}
			}
		}, machine.ReasonDamaged},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			tc.handOver(b)
			if err := b.run(t.Context()); err != nil {
				t.Fatal(err)
			}
			b.ended(oldProgram, ResultKept, tc.reason)
			if b.restarts != 0 {
				t.Errorf("没有换也重启了 %d 次", b.restarts)
			}
		})
	}
}

func (b *bench) replaceWithLink(file string) {
	if err := errors.Join(os.Rename(file, file+".real"), os.Symlink(file+".real", file)); err != nil {
		b.t.Fatal(err)
	}
}

// 换上的就是核对过的那一份：拷完之后再改下载来的，没有用
func TestReplace_InstallsWhatItChecked(t *testing.T) {
	b := newBench(t)
	b.handOver(b.signed(b.release(newProgram)), newProgram)
	b.reached = func(point string) {
		if point == "拷完" {
			b.write(b.places.DownloadedProgram(), "something else", 0o600)
			if info, err := os.Stat(b.places.next()); err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("核对完之前别人不能读、不能跑：%v %v", info, err)
			}
		}
	}
	if err := b.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	b.ended(newProgram, ResultOK, "")
}

// 给一个很大的文件，最多只拷签名里写的那么多。文件不能真的太大：哪天没有挡住，这里会把它整个拷出来
func TestReplace_CopiesNoMoreThanSigned(t *testing.T) {
	b := newBench(t)
	b.handOver(b.signed(b.release(newProgram)), newProgram)
	if err := os.Truncate(b.places.DownloadedProgram(), 64<<20); err != nil {
		t.Fatal(err)
	}
	copied := int64(-1)
	b.reached = func(point string) {
		if info, err := os.Stat(b.places.next()); point == "拷完" && err == nil {
			copied = info.Size()
		}
	}
	if err := b.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if copied != int64(len(newProgram))+1 {
		t.Errorf("拷了 %d 字节", copied)
	}
	b.ended(oldProgram, ResultKept, machine.ReasonDamaged)
}

// 没有请求、没有换到一半的：什么也不做
func TestReplace_NothingAsked(t *testing.T) {
	b := newBench(t)
	b.handOver(b.signed(b.release(newProgram)), newProgram)
	_ = os.Remove(b.places.Request())
	if err := b.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if b.read(b.places.Program()) != oldProgram || b.restarts != 0 {
		t.Error("没有请求也换了")
	}
}

type powerCut struct{}

// 换的过程里哪一刻断电，那一刻用着的都是完整的一份；起来以后：说成了的留着新的，别的都换回原来的
func TestReplace_PowerCutAnywhere(t *testing.T) {
	for name, works := range map[string]bool{"新的成": true, "新的不成": false} {
		points := []string{}
		cutAt := func(t *testing.T, n int) (b *bench, cut bool) {
			b = newBench(t)
			if !works {
				b.started = func(program string) { b.exited = program == newProgram }
			}
			b.handOver(b.signed(b.release(newProgram)), newProgram)
			seen := 0
			b.reached = func(point string) {
				if n < 0 {
					points = append(points, point)
				}
				if seen++; seen == n+1 {
					panic(powerCut{})
				}
			}
			defer func() {
				if e := recover(); e != nil {
					if _, ok := e.(powerCut); !ok {
						panic(e)
					}
					cut = true
				}
			}()
			if err := b.run(t.Context()); err != nil {
				t.Fatal(err)
			}
			return b, false
		}
		cutAt(t, -1)
		if len(points) < 8 {
			t.Fatalf("%s：只经过 %v", name, points)
		}
		for n, point := range points {
			t.Run(name+"，断在「"+point+"」", func(t *testing.T) {
				b, cut := cutAt(t, n)
				if !cut {
					t.Fatal("没有断")
				}
				got := b.read(b.places.Program())
				if got != oldProgram && got != newProgram {
					t.Fatalf("断电那一刻用着的是 %q", got)
				}
				if _, err := os.Stat(b.places.scriptNote()); got == newProgram && err == nil {
					t.Error("已经换上了，安装脚本还会以为是原来的那一份")
				}
				decided := false
				if record, err := ReadRecord(b.places.Trying()); err == nil {
					decided = record.Result == ResultOK
				}
				// 机器起来：运行时的目录是空的，systemd 看到有 Trying 就起这一段
				b.reached = nil
				_ = os.Remove(b.places.Healthy())
				_, tryingErr := os.Lstat(b.places.Trying())
				if err := os.Remove(b.places.Request()); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				if err := b.run(t.Context()); err != nil {
					t.Fatal(err)
				}
				want := oldProgram
				if decided {
					want = newProgram
				}
				if got := b.read(b.places.Program()); got != want {
					t.Errorf("起来以后用着的是 %q", got)
				}
				if tryingErr == nil {
					b.nothingLeft()
					if outcome, err := ReadRecord(b.places.Outcome()); err != nil || (outcome.Result == ResultOK) != decided {
						t.Errorf("记下的是 %+v %v", outcome, err)
					}
				}
			})
		}
	}
}

// 记录里不带着没有核对过的东西；那一边写坏了的也不影响
func TestReplace_DoesNotRepeatWhatItWasGiven(t *testing.T) {
	b := newBench(t)
	b.handOver(b.release(newProgram), newProgram)
	b.write(b.places.DownloadedRelease(), "root:$6$secret:19000::::::\n", 0o600)
	if err := b.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if text := b.read(b.places.Outcome()); strings.Contains(text, "secret") || strings.Contains(text, newVersion) {
		t.Errorf("记录里有没有核对过的东西：%s", text)
	}
}

func TestHasExited(t *testing.T) {
	for state, want := range map[string]bool{"running": false, "start-pre": false, "auto-restart": true, "auto-restart-queued": true, "failed": true, "dead": true} {
		if hasExited(state) != want {
			t.Errorf("%s：%v", state, !want)
		}
	}
}

// 这一段不收参数、不读环境变量、不连网络
func TestReplace_TakesNoInstructions(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, no := range []string{"os.Args", "Getenv", "LookupEnv", "Environ()", `"net`, "caarlos0/env"} {
			if strings.Contains(string(content), no) {
				t.Errorf("%s 里有 %s", file, no)
			}
		}
	}
}
