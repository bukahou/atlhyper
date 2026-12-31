package namedfiles

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"AtlHyper/model_v3/machine"
)

// tree 一个临时目录，路径里没有软链接
func tree(t *testing.T, files ...string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		write(t, filepath.Join(root, file), file)
	}
	return root
}

func write(t *testing.T, file, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, to, at string) {
	t.Helper()
	_ = os.Remove(at)
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(to, at); err != nil {
		t.Fatal(err)
	}
}

// readNow 主控现在要这几条，刚点名的马上开始读
func readNow(g *Gate, patterns []string) []machine.FileState {
	states, _ := g.Want(patterns)
	g.Begin(1000, func([]Existing) error { return nil })
	return states
}

func gateFor(t *testing.T, allowed []Allowed) *Gate {
	t.Helper()
	g, err := NewGate(filepath.Join(t.TempDir(), "named"), filepath.Join(t.TempDir(), "reading"), allowed)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// fromStart 与接收器一样：打开之后自己指到要读的地方。Mac 上几次打开的是同一个，读到哪了是共用的
func fromStart(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	content, err := io.ReadAll(f)
	return string(content), err
}

// given 接收器在它的目录里看得到什么：原来的路径 → 内容
func given(t *testing.T, g *Gate) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(g.dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		out[strings.TrimPrefix(path, g.dir)], err = fromStart(path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func states(list []machine.FileState) (out []string) {
	for _, one := range list {
		out = append(out, string(one.State))
	}
	return out
}

// 名单外的不读、说没有准许；名单里的照收；主控给的变少，马上不给接收器了
func TestGate_OnlyWhatIsOnTheList(t *testing.T) {
	root := tree(t, "app/a.log", "app/b.log", "secret/passwords", "more/c.log")
	app, secret, more := root+"/app/*.log", root+"/secret/passwords", root+"/more/c.log"
	g := gateFor(t, Draw([]string{app, more}))
	if got := states(readNow(g, []string{app, secret, more})); !slices.Equal(got, []string{"ok", "not_allowed", "ok"}) {
		t.Errorf("各条 %q", got)
	}
	if got, want := given(t, g), map[string]string{root + "/app/a.log": "app/a.log", root + "/app/b.log": "app/b.log", root + "/more/c.log": "more/c.log"}; !reflect.DeepEqual(got, want) {
		t.Errorf("接收器看得到 %v", got)
	}
	readNow(g, []string{more})
	if got := given(t, g); len(got) != 1 || got[root+"/more/c.log"] == "" {
		t.Errorf("少收之后还看得到 %v", got)
	}
	// 写法不同就不是名单上的那一条
	if got := states(readNow(g, []string{root + "/app/*", root + "/app/a.log", root + "/app//*.log"})); !slices.Equal(got, []string{"not_allowed", "not_allowed", "not_allowed"}) {
		t.Errorf("写法不同的 %q", got)
	}
}

// 没有名单的一个都不读
func TestGate_WithoutAList(t *testing.T) {
	root := tree(t, "a.log")
	allowed, err := ReadList(filepath.Join(root, "files"))
	if err != nil || allowed != nil {
		t.Fatalf("没有名单：%v %v", allowed, err)
	}
	g := gateFor(t, allowed)
	if got := states(readNow(g, []string{root + "/a.log"})); !slices.Equal(got, []string{"not_allowed"}) || len(given(t, g)) != 0 {
		t.Errorf("%q，看得到 %v", got, given(t, g))
	}
}

// 点名的目录里有人放了指到别处的软链接：不读。指着同一批里另一个的照读
func TestGate_LinksThatLeadElsewhere(t *testing.T) {
	root := tree(t, "app/a.log", "secret/passwords", "tenants/one/app.log", "tenants/two/keys")
	pattern, tenants := root+"/app/*.log", root+"/tenants/*/app.log"
	link(t, root+"/secret/passwords", root+"/app/x.log")
	link(t, "a.log", root+"/app/current.log")
	link(t, root+"/tenants/two/keys", root+"/tenants/two/app.log")
	link(t, "/dev/zero", root+"/app/zero.log")
	link(t, root+"/nowhere", root+"/app/gone.log")
	link(t, root+"/secret/passwords", root+"/app/*.log") // 名字就叫 *.log 的
	if err := unix.Mkfifo(root+"/app/pipe.log", 0o644); err != nil {
		t.Fatal(err)
	}
	allowed := Draw([]string{pattern, tenants})
	if len(allowed[0].Links)+len(allowed[1].Links) != 0 {
		t.Errorf("带 * 的不该记下指到哪：%+v", allowed)
	}
	g := gateFor(t, allowed)
	readNow(g, []string{pattern, tenants})
	if got, want := given(t, g), map[string]string{root + "/app/a.log": "app/a.log", root + "/app/current.log": "app/a.log", root + "/tenants/one/app.log": "tenants/one/app.log"}; !reflect.DeepEqual(got, want) {
		t.Errorf("接收器看得到 %v", got)
	}
}

// 点名的那一个本来就是软链接：装的时候指到的那个目录里的都行，之后换到别处就不读，说要再跑一次
func TestGate_NamedFileIsALink(t *testing.T) {
	root := tree(t, "app/days/1.log", "app/days/2.log", "data/1.log", "data/2.log", "secret/passwords")
	for name, c := range map[string]struct{ first, later string }{
		"指着下面的": {"days/1.log", "days/2.log"},
		"指着别处的": {root + "/data/1.log", root + "/data/2.log"},
	} {
		named := root + "/app/current.log"
		link(t, c.first, named)
		g := gateFor(t, Draw([]string{named}))
		for _, to := range []string{c.first, c.later} {
			link(t, to, named)
			g.look()
			if got := states(readNow(g, []string{named})); !slices.Equal(got, []string{"ok"}) || !strings.HasSuffix(to, given(t, g)[named][len(given(t, g)[named])-5:]) {
				t.Errorf("%s，指着 %s：%q %v", name, to, got, given(t, g))
			}
		}
		link(t, root+"/secret/passwords", named)
		g.look()
		if got := states(readNow(g, []string{named})); !slices.Equal(got, []string{"not_allowed"}) || len(given(t, g)) != 0 {
			t.Errorf("%s，换到别处之后：%q %v", name, got, given(t, g))
		}
	}
}

// 点名的目录自己是软链接：装的时候解析好，之后换了指向的不认
func TestGate_NamedDirectoryIsALink(t *testing.T) {
	root := tree(t, "data/a.log", "secret/a.log")
	link(t, root+"/data", root+"/logs")
	pattern := root + "/logs/*.log"
	g := gateFor(t, Draw([]string{pattern}))
	readNow(g, []string{pattern})
	if got := given(t, g); got[root+"/logs/a.log"] != "data/a.log" {
		t.Errorf("%v", got)
	}
	link(t, root+"/secret", root+"/logs")
	g.look()
	if got := given(t, g); len(got) != 0 {
		t.Errorf("换了指向之后还读：%v", got)
	}
}

// 来回地换：打开之后再按路径去看的话，看到的不是打开的那一个。交给接收器的始终是核对过的那一个
func TestGate_SwappedWhileLooking(t *testing.T) {
	root := tree(t, "app/a.log", "secret/passwords")
	named := root + "/app/x.log"
	pattern := root + "/app/*.log"
	link(t, "a.log", named)
	g := gateFor(t, Draw([]string{pattern}))
	g.begun.patterns = []string{pattern}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			to := []string{"a.log", "../secret/passwords"}[i%2]
			_ = os.Symlink(to, root+"/app/next")
			_ = os.Rename(root+"/app/next", named)
		}
	}()
	defer func() { close(stop); <-done }()
	seen := 0
	for until := time.Now().Add(2 * time.Second); time.Now().Before(until); {
		g.mu.Lock()
		g.wanted = []string{pattern}
		g.look()
		g.mu.Unlock()
		content, err := fromStart(filepath.Join(g.dir, named))
		if err != nil {
			continue
		}
		seen++
		if content != "app/a.log" {
			t.Fatalf("交出了 %q", content)
		}
	}
	if seen == 0 {
		t.Fatal("一次都没有交出来过，等于没有试")
	}
}

// 轮转：同一个名字换了一个文件就换成新的，挪走的照名单上有没有另算；不要的过一会儿才关
func TestGate_Rotation(t *testing.T) {
	root := tree(t, "app/a.log")
	pattern := root + "/app/a.log*"
	g := gateFor(t, Draw([]string{pattern}))
	readNow(g, []string{pattern})
	before := g.held[root+"/app/a.log"]
	g.look()
	if g.held[root+"/app/a.log"] != before {
		t.Error("没有换过，又开了一次")
	}
	if err := os.Rename(root+"/app/a.log", root+"/app/a.log.1"); err != nil {
		t.Fatal(err)
	}
	write(t, root+"/app/a.log", "新的一天")
	g.look()
	if got, want := given(t, g), map[string]string{root + "/app/a.log": "新的一天", root + "/app/a.log.1": "app/a.log"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
	if len(g.closed) != 1 || before.file.Fd() == ^uintptr(0) {
		t.Fatalf("换下来的马上关了：%v", g.closed)
	}
	g.closed[0].at = time.Now().Add(-closeAfter)
	g.look()
	if len(g.closed) != 0 {
		t.Error("换下来的一直没有关")
	}
}

// 重新起来时，上一次留下的号码现在是别的文件：先清掉
func TestNewGate_ForgetsTheLastRun(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "named")
	link(t, "/proc/self/fd/0", dir+"/var/log/old.log")
	if _, err := NewGate(dir, dir+"-reading", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dir + "/var"); err == nil {
		t.Error("上一次的还在")
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("%v %v", info, err)
	}
}

// 没有、读得了、不让看分得开；目录进不去的也说不让看，不说没有
func TestGate_States(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root 什么都读得到")
	}
	root := tree(t, "open.log", "secret.log", "mixed/a.log", "mixed/b c.log", "spaces in/x.log", "locked/x.log", "apps/one/logs/a.log", "apps/two/logs/a.log")
	for path, mode := range map[string]os.FileMode{"secret.log": 0, "mixed/b c.log": 0, "locked": 0} {
		if err := os.Chmod(filepath.Join(root, path), mode); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { _ = os.Chmod(filepath.Join(root, "locked"), 0o755) }()
	for pattern, want := range map[string]machine.ReadState{
		"open.log": machine.ReadOK, "secret.log": machine.ReadDenied, "mixed/*.log": machine.ReadDenied, "mixed/a*": machine.ReadOK, "spaces in/*.log": machine.ReadOK, "apps/*/logs/*.log": machine.ReadOK,
		"later/*.log": machine.ReadMissing, "none.log": machine.ReadMissing, "mixed": machine.ReadMissing, "locked/x.log": machine.ReadDenied, "locked/*.log": machine.ReadDenied, "*/x.log": machine.ReadDenied,
	} {
		pattern = root + "/" + pattern
		if got := readNow(gateFor(t, Draw([]string{pattern})), []string{pattern})[0].State; got != want {
			t.Errorf("%s：%s，要 %s", pattern, got, want)
		}
	}
}

func TestList_ReadsBackWhatWasWritten(t *testing.T) {
	list := []Allowed{{Pattern: "/var/log/a b/*.log", Real: `/data/a \[b/*.log`}, {Pattern: "/srv/x.log", Real: "/srv/x.log", Links: []string{"/data/x", "/data/y"}}}
	got, err := ParseList(EncodeList(list))
	if err != nil || !reflect.DeepEqual(got, list) {
		t.Errorf("%+v %v", got, err)
	}
	if text := EncodeList([]Allowed{{Pattern: "/a", Real: "/a\nfile=/etc/shadow"}, {Pattern: "/b", Real: "/b", Links: []string{"/x\nlink=/etc"}}}); text != "file=/b\nreal=/b\n" {
		t.Errorf("名字里带换行的多写出了东西：%q", text)
	}
	for _, text := range []string{"real=/a\n", "file=/a\nreal=a\n", "file=/a\n何处=/b\n", "/var/log/a.log\n"} {
		if list, err := ParseList(text); err == nil || list != nil {
			t.Errorf("%q 读成了 %+v", text, list)
		}
	}
}

func TestDraw_SpecialCharactersInRealDirectory(t *testing.T) {
	root := tree(t, "data [1]*/a.log", "data 1x/a.log")
	link(t, root+"/data [1]*", root+"/logs")
	a := Draw([]string{root + "/logs/*.log"})[0]
	if !a.permits(root+"/data [1]*/a.log") || a.permits(root+"/data 1x/a.log") {
		t.Errorf("%+v", a)
	}
}
