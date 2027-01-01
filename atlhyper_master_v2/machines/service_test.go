package machines

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/machines/items/itemstest"
	"AtlHyper/atlhyper_master_v2/machines/updates/updatestest"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/machine"
)

// 有两个集群，c1 里有一台节点 node-1
type fakeClusters struct{}

func (fakeClusters) NodeNames(_ context.Context, clusterID string) ([]string, bool, error) {
	return map[string][]string{"c1": {"node-1"}, "c2": {}}[clusterID], clusterID == "c1" || clusterID == "c2", nil
}

func openMachineRepo(t *testing.T) database.MachineRepository {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return db.Machine
}

func newService(t *testing.T, repo database.MachineRepository) *Service {
	t.Helper()
	s, err := NewMachineService(t.Context(), repo, &itemstest.Memory{}, &updatestest.Memory{}, fakeClusters{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mustAdd(t *testing.T, s *Service, cluster, name string) (Machine, string) {
	t.Helper()
	m, token, err := s.Add(t.Context(), cluster, name, false, NothingMore(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	return m, token
}

// 名字：合规矩、不与别的机器和集群里的节点重名；集群要有
func TestAdd_Names(t *testing.T) {
	s := newService(t, openMachineRepo(t))
	mustAdd(t, s, "c1", "backup-01")
	mustAdd(t, s, "c2", "backup-01") // 别的集群里可以同名
	mustAdd(t, s, "c2", "node-1")
	for _, tc := range []struct {
		cluster, name string
		want          error
	}{
		{"c1", "backup-01", ErrNameTaken}, {"c1", "node-1", ErrNameTaken}, {"c1", "Backup 02", machine.ErrInvalidName}, {"c9", "backup-02", ErrNoCluster},
	} {
		if _, token, err := s.Add(t.Context(), tc.cluster, tc.name, false, NothingMore(), "alice"); !errors.Is(err, tc.want) || token != "" {
			t.Errorf("%s %s：%v，要 %v", tc.cluster, tc.name, err, tc.want)
		}
	}
	if got := s.List("c1"); len(got) != 1 || got[0].Name != "backup-01" || got[0].CreatedBy != "alice" {
		t.Errorf("列出来 %+v", got)
	}
	if got := s.List(""); len(got) != 3 {
		t.Errorf("全部 %d 台", len(got))
	}
}

// 令牌只认自己那一台；换掉、吊销的当场不认，重启之后也一样。库里没有明文
func TestTokens(t *testing.T) {
	repo := openMachineRepo(t)
	s := newService(t, repo)
	a, tokenA := mustAdd(t, s, "c1", "a")
	b, tokenB := mustAdd(t, s, "c1", "b")
	check := func(when string, s *Service, token string, want Machine, known bool) {
		t.Helper()
		got, ok := s.Identify(token)
		if ok != known || got.ID != want.ID {
			t.Errorf("%s：认成 %q %v，要 %q %v", when, got.Name, ok, want.Name, known)
		}
	}
	check("a 的", s, tokenA, a, true)
	check("b 的", s, tokenB, b, true)
	for name, wrong := range map[string]string{"空的": "", "少一个字": tokenA[:len(tokenA)-1], "没有开头": strings.TrimPrefix(tokenA, tokenPrefix), "散列": rowHash(t, repo, a.ID)} {
		check(name, s, wrong, Machine{}, false)
	}
	if hash := rowHash(t, repo, a.ID); strings.Contains(hash, tokenA) || strings.Contains(tokenA, hash) {
		t.Error("库里存了明文")
	}

	_, tokenA2, err := s.RotateToken(t.Context(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Revoke(t.Context(), b.ID); err != nil {
		t.Fatal(err)
	}
	for when, s := range map[string]*Service{"当场": s, "重启之后": newService(t, repo)} {
		check(when+"，换掉的", s, tokenA, Machine{}, false)
		check(when+"，换上的", s, tokenA2, a, true)
		check(when+"，吊销的", s, tokenB, Machine{}, false)
	}
	for what, err := range map[string]error{
		"再吊销": second(s.Revoke(t.Context(), b.ID)), "换令牌": third(s.RotateToken(t.Context(), b.ID)), "改": second(s.SetSometimesOff(t.Context(), b.ID, true)),
	} {
		if !errors.Is(err, database.ErrMachineNotFound) {
			t.Errorf("吊销之后%s：%v", what, err)
		}
	}
	mustAdd(t, s, "c1", "b") // 名字可以再用
}

func second[A any](_ A, err error) error        { return err }
func third[A, B any](_ A, _ B, err error) error { return err }

func rowHash(t *testing.T, repo database.MachineRepository, id string) string {
	t.Helper()
	rows, err := repo.ListLive(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == id {
			return row.TokenHash
		}
	}
	t.Fatalf("库里没有 %s", id)
	return ""
}

// station 一直来取，每批都照 answer 说；返回收到过的
func station(ctx context.Context, s *Service, cluster string, answer func(agentproto.MachineBatch) string) *[]agentproto.MachineBatch {
	got := &[]agentproto.MachineBatch{}
	go func() {
		for ctx.Err() == nil {
			for _, b := range s.TakeBatches(ctx, cluster, 10*time.Second) {
				*got = append(*got, b)
				if outcome := answer(b); outcome != "" {
					s.SettleBatches(cluster, []agentproto.MachineReceipt{{ID: b.ID, Outcome: outcome}})
				}
			}
		}
	}()
	synctest.Wait()
	return got
}

func upload(body string) Upload {
	return Upload{Signal: agentproto.SignalMetrics, ContentType: "application/x-protobuf", ContentEncoding: "gzip", Size: int64(len(body)), Body: strings.NewReader(body)}
}

// Station 说存下了才算收下，也才算有声音；带给 Station 的是按令牌认出的那一台
func TestReceive(t *testing.T) {
	repo := openMachineRepo(t)
	s := newService(t, repo)
	m, _ := mustAdd(t, s, "c1", "backup-01")
	synctest.Test(t, func(t *testing.T) {
		s.intake.relay = newRelay(time.Now) // 通道要在里面建，时间才往前走
		if got := s.Receive(t.Context(), m, upload("x")); got != UploadNoStation {
			t.Errorf("没有 Station 在取：%v", got)
		}
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		outcomes := map[string]string{"stored": agentproto.OutcomeStored, "refused": agentproto.OutcomeRefused, "later": agentproto.OutcomeLater, "silent": ""}
		taken := station(ctx, s, "c1", func(b agentproto.MachineBatch) string { return outcomes[string(b.Body)] })
		for body, want := range map[string]UploadResult{"refused": UploadRefused, "later": UploadLater, "silent": UploadLater} {
			if got := s.Receive(t.Context(), m, upload(body)); got != want {
				t.Errorf("Station 回 %s：%v，要 %v", body, got, want)
			}
		}
		if now, _ := s.Get(m.ID); !now.LastSeenAt.IsZero() {
			t.Error("一批都没存下，不能算收到过")
		}
		if got := s.Receive(t.Context(), m, upload("stored")); got != UploadStored {
			t.Errorf("存下了：%v", got)
		}
		now, _ := s.Get(m.ID)
		if !now.LastSeenAt.Equal(time.Now()) || !now.MetricsAt.Equal(time.Now()) {
			t.Errorf("最近一次收到：%v，指标 %v", now.LastSeenAt, now.MetricsAt)
		}
		time.Sleep(time.Minute)
		logs := upload("stored")
		logs.Signal = agentproto.SignalLogs
		if got := s.Receive(t.Context(), m, logs); got != UploadStored {
			t.Errorf("日志：%v", got)
		}
		if after, _ := s.Get(m.ID); !after.LastSeenAt.Equal(time.Now()) || !after.MetricsAt.Equal(now.MetricsAt) {
			t.Errorf("收到日志算成了收到指标：%v", after.MetricsAt)
		}
		last := (*taken)[len(*taken)-2]
		if last.MachineID != m.ID || last.MachineName != "backup-01" || last.Signal != agentproto.SignalMetrics || last.ContentEncoding != "gzip" || string(last.Body) != "stored" {
			t.Errorf("交给 Station 的：%+v", last)
		}
		if held := s.intake.relay.held; held.of(agentproto.RankMetrics) != 0 {
			t.Errorf("都回答完了还占着 %d 字节", held)
		}
	})
	s.registry.saveSeen(t.Context())
	if again, _ := newService(t, repo).Get(m.ID); again.LastSeenAt.IsZero() {
		t.Error("重启之后不记得上一次是什么时候")
	}
}

// 不合格的不占位、不读请求体；没写多大的按读到的算
func TestReceive_Limits(t *testing.T) {
	s := newService(t, openMachineRepo(t))
	m, _ := mustAdd(t, s, "c1", "backup-01")
	synctest.Test(t, func(t *testing.T) {
		s.intake.relay = newRelay(time.Now)
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		station(ctx, s, "c1", func(agentproto.MachineBatch) string { return agentproto.OutcomeStored })
		untouched := readerFunc(func([]byte) (int, error) { t.Error("不该读请求体"); return 0, io.EOF })
		big := bytes.Repeat([]byte("x"), maxBatchBytes+1)
		for name, tc := range map[string]struct {
			up   Upload
			want UploadResult
		}{
			"太大":      {Upload{ContentType: "application/x-protobuf", Size: maxBatchBytes + 1, Body: untouched}, UploadTooLarge},
			"不是 OTLP": {Upload{ContentType: "text/plain", Size: 1, Body: untouched}, UploadUnsupported},
			"压缩认不出":   {Upload{ContentType: "application/json", ContentEncoding: "br", Size: 1, Body: untouched}, UploadUnsupported},
			"没写多大，太大": {Upload{ContentType: "application/json", Size: -1, Body: bytes.NewReader(big)}, UploadTooLarge},
			"没写多大":    {Upload{ContentType: "application/json", Size: -1, Body: bytes.NewReader(big[:maxBatchBytes])}, UploadStored},
			"传到一半断了":  {Upload{ContentType: "application/json", Size: 9, Body: readerFunc(func([]byte) (int, error) { return 0, io.ErrUnexpectedEOF })}, UploadLater},
		} {
			tc.up.Signal = agentproto.SignalMetrics
			if got := s.Receive(t.Context(), m, tc.up); got != tc.want {
				t.Errorf("%s：%v，要 %v", name, got, tc.want)
			}
		}
		s.intake.active.Store(maxUploadsAtOnce)
		if got := s.Receive(t.Context(), m, upload("x")); got != UploadLater || s.intake.active.Load() != maxUploadsAtOnce {
			t.Errorf("同时来的太多：%v，记着 %d 个", got, s.intake.active.Load())
		}
		s.intake.active.Store(0)
		if held := s.intake.relay.held; held.of(agentproto.RankMetrics) != 0 {
			t.Errorf("都回答完了还占着 %d 字节", held)
		}
	})
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// 机器上的官方采集器只在 429、502、503、504 时留着重送：暂时的都要落在里面，再送也没用的都不在
func TestStatusCode_RetriedOnlyWhenItHelps(t *testing.T) {
	retried := map[int]bool{429: true, 502: true, 503: true, 504: true}
	for result, again := range map[UploadResult]bool{
		UploadStored: false, UploadRefused: false, UploadTooLarge: false, UploadUnsupported: false, UploadNoStation: true, UploadLater: true,
	} {
		if code := result.StatusCode(); retried[code] != again {
			t.Errorf("%v 回 %d", result, code)
		}
	}
}
