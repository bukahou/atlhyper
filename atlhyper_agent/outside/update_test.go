package outside

import (
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent/replace"
	"AtlHyper/common/agentrelease"
	"AtlHyper/common/buildinfo"
	"AtlHyper/model_v3/machine"
)

const newProgram = "a newer program"

var builtNow = time.Unix(1767088800, 0)

// updating 一台机器上更新的那一块，与一个带着新的一版的主控
type updating struct {
	*updates
	t      *testing.T
	master *fakeMaster
	key    ed25519.PrivateKey
	s      Settings
}

func newUpdating(t *testing.T) *updating {
	t.Helper()
	private, public, err := agentrelease.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	b := &updating{t: t, master: newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsOff})}
	if b.key, err = agentrelease.ParsePrivateKey(private); err != nil {
		t.Fatal(err)
	}
	b.s = testSettings(t, b.master)
	b.s.Updater, b.s.Programs = machine.UpdaterReady, t.TempDir()
	keys, err := agentrelease.ParseKeys("test " + public)
	if err != nil {
		t.Fatal(err)
	}
	b.start(keys)
	b.serve(b.release(), newProgram)
	return b
}

// start 这个进程起来（或重启）
func (b *updating) start(keys agentrelease.Keys) {
	b.updates = newUpdates(b.s, newMaster(b.master.URL, testToken))
	b.keys, b.built, b.version, b.again = keys, builtNow, "dev-1111111", 10*time.Millisecond
}

func (b *updating) release() agentrelease.Release {
	sum := sha256.Sum256([]byte(newProgram))
	return agentrelease.Release{Version: "dev-2222222", OS: runtime.GOOS, Arch: runtime.GOARCH, Built: builtNow.Add(time.Hour), Size: int64(len(newProgram)), SHA256: hex.EncodeToString(sum[:])}
}

func (b *updating) signed(r agentrelease.Release) agentrelease.Release {
	b.t.Helper()
	out, err := r.SignedWith(b.key)
	if err != nil {
		b.t.Fatal(err)
	}
	return out
}

func (b *updating) serve(r agentrelease.Release, program string) {
	if r.Version == b.release().Version && !r.Signed() {
		r = b.signed(r)
	}
	b.serveRaw(r.Encode(), zipped(program))
}

func (b *updating) serveRaw(release, program []byte) {
	b.master.with(func(m *fakeMaster) {
		m.files = map[string][]byte{machine.ReleaseFile(runtime.GOARCH): release, machine.ProgramFile(runtime.GOARCH): program}
	})
}

func zipped(content string) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write([]byte(content))
	_ = w.Close()
	return out.Bytes()
}

// until 一遍遍看，直到这一次到了 phase
func (b *updating) until(id string, phase machine.UpdatePhase, reason machine.UpdateReason) {
	b.t.Helper()
	eventually(b.t, 5*time.Second, func() error {
		got := b.look(b.t.Context(), id)
		b.handOver(b.t.Context(), true)
		if want := (machine.UpdateReport{ID: id, Phase: phase, Reason: reason}); got != want {
			return fmt.Errorf("现在 %+v", got)
		}
		return nil
	})
}

func exists(file string) bool {
	_, err := os.Lstat(file)
	return err == nil
}

func (b *updating) answer(result replace.Result, reason machine.UpdateReason) {
	b.t.Helper()
	text := fmt.Sprintf("result=%s\nreason=%s\nversion=dev-2222222\nfrom=dev-1111111\nat=%d\n", result, reason, time.Now().UnixNano())
	if err := os.WriteFile(b.places.Outcome(), []byte(text), 0o644); err != nil {
		b.t.Fatal(err)
	}
}

func (b *updating) requested() error {
	if !exists(b.places.Request()) {
		return errors.New("还没有写请求")
	}
	return nil
}

func TestUpdates_DownloadsAsksAndReports(t *testing.T) {
	b := newUpdating(t)
	b.answer(replace.ResultKept, machine.ReasonExited) // 上一次的结果还在：不能当成这一次的
	b.until("a1", machine.UpdateReplacing, "")
	eventually(t, time.Second, b.requested)
	if program, _ := os.ReadFile(b.places.DownloadedProgram()); string(program) != newProgram {
		t.Errorf("放好的是 %q", program)
	}
	content, _ := os.ReadFile(b.places.DownloadedRelease())
	if r, err := agentrelease.Parse(content); err != nil || b.keys.Verify(r) != nil {
		t.Errorf("放好的说明 %v", err)
	}
	if got := b.look(t.Context(), "a1"); got.Phase != machine.UpdateReplacing {
		t.Fatalf("还没有结果，就说 %+v", got)
	}
	b.start(b.keys) // 换上以后起来的是新的那一版：接着看
	b.answer(replace.ResultOK, "")
	b.until("a1", machine.UpdateDone, "")
	for _, file := range []string{b.places.Request(), b.places.DownloadedProgram(), b.places.DownloadedRelease()} {
		if exists(file) {
			t.Errorf("还留着 %s", filepath.Base(file))
		}
	}
	b.start(b.keys)
	b.until("a1", machine.UpdateDone, "") // 主控没有收到的话还要再报；⛔ 不从头再来一次
	if exists(b.places.Request()) || b.look(t.Context(), "") != (machine.UpdateReport{ID: "a1", Phase: machine.UpdateDone}) {
		t.Error("做完了又做一次，或忘了")
	}
}

func TestUpdates_SaysWhyItWasPutBack(t *testing.T) {
	b := newUpdating(t)
	b.until("a1", machine.UpdateReplacing, "")
	eventually(t, time.Second, b.requested)
	b.start(b.keys)
	b.answer(replace.ResultKept, machine.ReasonNotReaching)
	b.until("a1", machine.UpdateFailed, machine.ReasonNotReaching)
	b.until("a2", machine.UpdateReplacing, "") // 再要一次，从头来
}

// 下载之前就看得出不能换的：不下载、不请求
func TestUpdates_DoesNotAskForWhatCannotReplace(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(b *updating) agentrelease.Release
		reason machine.UpdateReason
	}{
		"更旧的": {func(b *updating) agentrelease.Release {
			r := b.release()
			r.Built = builtNow.Add(-time.Hour)
			return b.signed(r)
		}, machine.ReasonOlder},
		"别的架构的": {func(b *updating) agentrelease.Release {
			r := b.release()
			r.Arch = "riscv64"
			return b.signed(r)
		}, machine.ReasonPlatform},
		"没有签名的": {func(b *updating) agentrelease.Release { return b.release() }, machine.ReasonUnsigned},
	} {
		t.Run(name, func(t *testing.T) {
			b := newUpdating(t)
			b.serveRaw(tc.change(b).Encode(), zipped(newProgram))
			b.until("a1", machine.UpdateFailed, tc.reason)
			b.master.with(func(m *fakeMaster) {
				if slices.Contains(m.downloads, machine.ProgramFile(runtime.GOARCH)) {
					t.Error("还是下载了")
				}
			})
			if exists(b.places.Request()) {
				t.Error("还是请求了")
			}
		})
	}
}

// 下来的对不上的再试；一直不对就说清楚。压缩炸弹只展开到说明里写的那么大
func TestUpdates_ChecksWhatItDownloaded(t *testing.T) {
	for name, program := range map[string][]byte{"改过的": zipped("a worse program"), "不是压缩过的": []byte(newProgram), "展开成很大一片": zipped(strings.Repeat("0", 50<<20))} {
		t.Run(name, func(t *testing.T) {
			b := newUpdating(t)
			b.serveRaw(b.signed(b.release()).Encode(), program)
			largest := int64(0)
			eventually(t, 10*time.Second, func() error {
				got := b.look(t.Context(), "a1")
				if info, err := os.Stat(b.places.DownloadedProgram()); err == nil {
					largest = max(largest, info.Size())
				}
				if got.Phase != machine.UpdateFailed || got.Reason != machine.ReasonDamaged {
					return fmt.Errorf("现在 %+v", got)
				}
				return nil
			})
			if largest > int64(len(newProgram))+1 {
				t.Errorf("在盘上展开到 %d 字节", largest)
			}
			b.master.with(func(m *fakeMaster) {
				if len(m.downloads) != 2*downloadTries {
					t.Errorf("下载了 %v", m.downloads)
				}
			})
		})
	}
	b := newUpdating(t)
	b.serveRaw(b.signed(b.release()).Encode(), zipped("a worse program"))
	b.again = 300 * time.Millisecond
	b.look(t.Context(), "a1")
	b.look(t.Context(), "a1")
	time.Sleep(100 * time.Millisecond)
	b.serve(b.release(), newProgram) // 主控换好了版
	b.until("a1", machine.UpdateReplacing, "")
}

func TestUpdates_NoSpace(t *testing.T) {
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("这种系统上没有 /dev/full")
	}
	b := newUpdating(t)
	if err := os.Symlink("/dev/full", b.places.DownloadedProgram()); err != nil {
		t.Fatal(err)
	}
	b.until("a1", machine.UpdateFailed, machine.ReasonNoSpace)
}

func TestUpdates_MasterGone(t *testing.T) {
	b := newUpdating(t)
	b.serveRaw(nil, nil)
	b.master.with(func(m *fakeMaster) { m.files = nil })
	b.until("a1", machine.UpdateFailed, machine.ReasonDownload)
}

// 主控不知道、Station 不在收时先不请求：换上了也证明不了自己，只会白换回来一次
func TestUpdates_WaitsUntilItCanBeProven(t *testing.T) {
	b := newUpdating(t)
	b.master.with(func(m *fakeMaster) { m.stationAway = true })
	b.until("a1", machine.UpdateReplacing, "")
	b.handOver(t.Context(), true)
	if exists(b.places.Request()) {
		t.Fatal("Station 不在也请求了")
	}
	b.master.with(func(m *fakeMaster) { m.stationAway = false })
	if b.handOver(t.Context(), false); exists(b.places.Request()) {
		t.Fatal("主控还不知道就请求了")
	}
	if b.handOver(t.Context(), true); !exists(b.places.Request()) {
		t.Fatal("都好了也不请求")
	}
}

// 负责换的那个服务没有起来：说得出来，请求收回
func TestUpdates_UpdaterSilent(t *testing.T) {
	b := newUpdating(t)
	b.until("a1", machine.UpdateReplacing, "")
	eventually(t, time.Second, b.requested)
	b.silent = 30 * time.Millisecond
	if err := os.WriteFile(b.places.Trying(), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if got := b.look(t.Context(), "a1"); got.Phase != machine.UpdateReplacing {
		t.Errorf("正在换，就说 %+v", got)
	}
	_ = os.Remove(b.places.Trying())
	b.until("a1", machine.UpdateFailed, machine.ReasonUpdaterSilent)
	if exists(b.places.Request()) {
		t.Error("请求还留着")
	}
}

// 主控改了主意：没有请求过的收拾掉；请求过的等它做完
func TestUpdates_MasterChangesItsMind(t *testing.T) {
	b := newUpdating(t)
	b.master.with(func(m *fakeMaster) { m.stationAway = true })
	b.until("a1", machine.UpdateReplacing, "")
	if got := b.look(t.Context(), ""); got.ID != "" || exists(b.places.DownloadedProgram()) {
		t.Errorf("还说 %+v，或下载的没有删", got)
	}
	b.master.with(func(m *fakeMaster) { m.stationAway = false })
	b.until("a2", machine.UpdateReplacing, "")
	eventually(t, time.Second, b.requested)
	if got := b.look(t.Context(), "a3"); got.ID != "a2" {
		t.Errorf("请求过了还换成 %+v", got)
	}
}

func TestUpdates_OnlyWhenInstalledWithIt(t *testing.T) {
	for _, mode := range []machine.Updater{machine.UpdaterOff, "", "yes"} {
		b := newUpdating(t)
		b.s.Updater = mode
		b.start(b.keys)
		if got := b.look(t.Context(), "a1"); got.ID != "" || b.mode == machine.UpdaterReady {
			t.Errorf("%q：%+v %s", mode, got, b.mode)
		}
	}
}

// 说自己成了：正在换的就是这一版，读到过指标，起来以后主控又收下了一批
func TestUpdates_Prove(t *testing.T) {
	b := newUpdating(t)
	trying := func(version string) {
		if err := os.WriteFile(b.places.Trying(), []byte("result=trying\nreason=\nversion="+version+"\nfrom=x\nat=1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	receive := func() {
		b.master.with(func(m *fakeMaster) { m.metrics["node_load1"] = append(m.metrics["node_load1"], time.Now()) })
	}
	step := func(reading bool) bool {
		b.prove(t.Context(), reading)
		return exists(b.places.Healthy())
	}
	trying("dev-9999999")
	step(true)
	receive()
	if step(true) {
		t.Fatal("正在换的不是这一版")
	}
	trying("dev-1111111")
	if step(false) || step(true) || step(true) {
		t.Fatal("起来以后主控还没有收到过")
	}
	receive()
	if step(false) {
		t.Fatal("还没有读到过")
	}
	if !step(true) {
		t.Fatal("都有了，还不说成了")
	}
	if said, _ := os.ReadFile(b.places.Healthy()); string(said) != "dev-1111111\n" {
		t.Errorf("写的是 %q", said)
	}
}

// 整个程序跑起来：报得出能不能从网页更新、那一次怎样了；正在换的就是自己时，指标真的送到了才说成了
func TestRun_ReportsUpdatesAndProvesItself(t *testing.T) {
	m := newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsOff, Update: "ab12"})
	s := testSettings(t, m)
	s.Updater, s.Programs = machine.UpdaterReady, t.TempDir()
	places := replace.Places{Programs: s.Programs, Runtime: s.RuntimeDir}
	release := agentrelease.Release{Version: "dev-2222222", OS: runtime.GOOS, Arch: runtime.GOARCH, Built: builtNow, Size: 1, SHA256: strings.Repeat("ab", 32)}
	m.with(func(m *fakeMaster) {
		m.files = map[string][]byte{machine.ReleaseFile(runtime.GOARCH): release.Encode()}
	})
	if err := os.WriteFile(places.Trying(), []byte("result=trying\nreason=\nversion="+buildinfo.Version()+"\nfrom=x\nat=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	start(t, s)
	m.reported(t, "updater=ready", "update=ab12 failed unsigned")
	eventually(t, 40*time.Second, func() error {
		if !exists(places.Healthy()) {
			return errors.New("还没有说成了")
		}
		return nil
	})
	if len(m.got("node_load1")) < 2 {
		t.Error("指标还没有送到就说成了")
	}
}
