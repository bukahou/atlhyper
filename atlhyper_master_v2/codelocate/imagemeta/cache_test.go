package imagemeta

import (
	"context"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type memStore struct {
	mu   sync.Mutex
	rows map[key]database.ImageMeta
}

func (s *memStore) ListImageMeta(context.Context) ([]database.ImageMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []database.ImageMeta
	for _, r := range s.rows {
		out = append(out, r)
	}
	return out, nil
}

func (s *memStore) UpsertImageMeta(_ context.Context, m database.ImageMeta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[key{m.Digest, m.Platform}] = m
	return nil
}

// fakeFetcher 按摘要给结果，记下每个摘要读了几次
type fakeFetcher struct {
	mu     sync.Mutex
	status map[string]string
	index  map[string]bool // 是多架构索引的摘要
	calls  map[string]int
	now    func() time.Time
}

func (f *fakeFetcher) FetchImageMeta(_ context.Context, repository, digest string, p Platform) Meta {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[digest]++
	m := Meta{Digest: digest, Repository: repository, Status: f.status[digest], FetchedAt: f.now()}
	if m.Status == StatusOK {
		m.Source, m.Revision = "https://github.com/example-org/example-repo", "0123456"
	}
	if f.index[digest] {
		m.Platform = p.IndexKey()
	}
	return m
}

func newTestCache(t *testing.T, at *time.Time) (*Cache, *fakeFetcher, *memStore) {
	t.Helper()
	f := &fakeFetcher{status: map[string]string{}, index: map[string]bool{}, calls: map[string]int{}, now: func() time.Time { return *at }}
	s := &memStore{rows: map[key]database.ImageMeta{}}
	c := NewImageMetaCache(f, s, Limits{PerRound: 2, Concurrency: 2, CallTimeout: time.Second, MaxWanted: 10})
	c.now = func() time.Time { return *at }
	return c, f, s
}

var arm = Platform{Architecture: "arm64"}

// 每个摘要只读一次：读到了（含没有标注）就不再读；请求里只查缓存；重启后从库里读回，也不再读
func TestCache_ReadOncePerDigest(t *testing.T) {
	at := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	c, f, s := newTestCache(t, &at)
	f.status["sha256:a"], f.status["sha256:b"] = StatusOK, StatusNoAnnotation
	if _, ok := c.Lookup("sha256:a", arm); ok {
		t.Fatal("没读过时查不到")
	}
	for i := 0; i < 3; i++ {
		c.Want("ghcr.io/example-org/checkout", "sha256:a", arm)
		c.Want("ghcr.io/example-org/checkout", "sha256:b", arm)
		c.ReadDue(context.Background())
		at = at.Add(time.Hour)
	}
	if f.calls["sha256:a"] != 1 || f.calls["sha256:b"] != 1 {
		t.Errorf("每个摘要只读一次：%v", f.calls)
	}
	if m, ok := c.Lookup("sha256:a", arm); !ok || m.Revision != "0123456" {
		t.Errorf("查得到读到的：%+v", m)
	}
	restarted := NewImageMetaCache(f, s, c.limits)
	restarted.now = c.now
	if err := restarted.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	restarted.Want("ghcr.io/example-org/checkout", "sha256:a", arm)
	if n := restarted.ReadDue(context.Background()); n != 0 || f.calls["sha256:a"] != 1 {
		t.Errorf("重启后从库里读回，不再读：%d %v", n, f.calls)
	}
}

// 多架构索引按平台各存一份；单架构的结果各平台共用
func TestCache_IndexPerPlatform(t *testing.T) {
	at := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	c, f, _ := newTestCache(t, &at)
	f.status["sha256:idx"], f.index["sha256:idx"] = StatusOK, true
	f.status["sha256:one"] = StatusOK
	for _, p := range []Platform{arm, {Architecture: "amd64"}} {
		c.Want("ghcr.io/example-org/checkout", "sha256:idx", p)
		c.Want("ghcr.io/example-org/checkout", "sha256:one", p)
	}
	c.ReadDue(context.Background())
	c.ReadDue(context.Background())
	if f.calls["sha256:idx"] != 2 || f.calls["sha256:one"] > 2 {
		t.Errorf("索引两个平台各读一次：%v", f.calls)
	}
	c.Want("ghcr.io/example-org/checkout", "sha256:one", Platform{Architecture: "riscv64"})
	c.ReadDue(context.Background())
	if _, ok := c.Lookup("sha256:one", Platform{Architecture: "riscv64"}); !ok || f.calls["sha256:one"] > 2 {
		t.Errorf("单架构的结果各平台共用、不再读：%v", f.calls)
	}
}

// 读失败按次数退避：5 分钟、10 分钟……；要凭据的一天后再试；每轮最多读 PerRound 个
func TestCache_BackoffAndRoundLimit(t *testing.T) {
	at := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	c, f, _ := newTestCache(t, &at)
	f.status["sha256:f"] = StatusFailed
	f.status["sha256:u"] = StatusUnauthorized
	want := func() {
		c.Want("example.com/x", "sha256:f", arm)
		c.Want("example.com/x", "sha256:u", arm)
	}
	want()
	c.ReadDue(context.Background())
	at = at.Add(4 * time.Minute)
	want()
	c.ReadDue(context.Background())
	if f.calls["sha256:f"] != 1 {
		t.Fatalf("5 分钟内不重读：%v", f.calls)
	}
	at = at.Add(time.Minute)
	want()
	c.ReadDue(context.Background())
	if f.calls["sha256:f"] != 2 || f.calls["sha256:u"] != 1 {
		t.Fatalf("5 分钟后重读失败的；要凭据的不重读：%v", f.calls)
	}
	if m, _ := c.Lookup("sha256:f", arm); m.Attempts != 2 {
		t.Errorf("失败次数累加：%+v", m)
	}
	at = at.Add(9 * time.Minute)
	want()
	c.ReadDue(context.Background())
	if f.calls["sha256:f"] != 2 {
		t.Errorf("第二次失败后等 10 分钟：%v", f.calls)
	}
	at = at.Add(24 * time.Hour)
	want()
	c.ReadDue(context.Background())
	if f.calls["sha256:u"] != 2 {
		t.Errorf("要凭据的一天后再试：%v", f.calls)
	}

	for _, d := range []string{"sha256:1", "sha256:2", "sha256:3"} {
		f.status[d] = StatusOK
		c.Want("example.com/x", d, arm)
	}
	if n := c.ReadDue(context.Background()); n != 2 {
		t.Errorf("每轮最多读 2 个：%d", n)
	}
	if n := c.ReadDue(context.Background()); n != 1 {
		t.Errorf("剩下的下一轮读：%d", n)
	}
	if st := c.Stats(); st.Reads < 7 || st.ByStatus[StatusOK] != 3 {
		t.Errorf("计数：%+v", st)
	}
}
