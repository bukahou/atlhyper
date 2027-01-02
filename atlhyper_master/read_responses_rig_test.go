package atlhyper_master

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/model/agentproto"
	"AtlHyper/model/cluster"
	"AtlHyper/model/command"
)

const (
	readCluster       = "c1"
	readAdminPassword = "placeholder-admin-pass"
)

// readRig 真的主控（NewMaster 装配的那一个），库里每种东西各有一份、集群报过几份快照、Station 有问必答
type readRig struct {
	t       *testing.T
	m       *Master
	samples *sampler
	cancel  context.CancelFunc
	// unanswered 样例里没有的查询
	unanswered map[string]bool
}

// freePort 挑一个现在空着的端口。不用系统给的（:0）：那是出站连接用的那一段里的，
// 从挑出来到真的监听之间，别的测试往外连的时候会把它占去
func freePort(t *testing.T) int {
	t.Helper()
	for range 200 {
		port := 20000 + rand.IntN(10000)
		l, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
		if err != nil {
			continue // 有人在用，换一个
		}
		l.Close()
		return port
	}
	t.Fatal("20000–29999 里没有挑到空着的端口")
	return 0
}

// cleanConfig 只用写在这里的配置：本机的环境变量（里面有别的项目的）一个也不带进来
func cleanConfig(t *testing.T, dbPath string, port int) {
	t.Helper()
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	for name, value := range map[string]string{
		"MASTER_ADMIN_USERNAME": "ops", "MASTER_ADMIN_PASSWORD": readAdminPassword, "MASTER_JWT_SECRET": "read-responses-jwt-secret-placeholder-not-real",
		"MASTER_ENCRYPTION_KEY": "read-responses-encryption-key-placeholder-not-real", "MASTER_DB_PATH": dbPath, "MASTER_GATEWAY_PORT": fmt.Sprint(port),
	} {
		t.Setenv(name, value)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	previous := config.GlobalConfig
	config.GlobalConfig = cfg
	t.Cleanup(func() { config.GlobalConfig = previous })
}

func newReadRig(t *testing.T) *readRig {
	t.Helper()
	r := &readRig{t: t, samples: &sampler{now: time.Now(), set: readSamples}, unanswered: map[string]bool{}}
	// 先起一个把库写好、停掉，再起一个：机器、告警条件这些是启动时读进内存的
	r.start()
	r.seed()
	r.stop()
	time.Sleep(time.Minute)
	r.start()
	return r
}

// start 与 Run 的次序相同；不起的：收快照的端口（直接交给处理器）、等退出信号、按保留期清理，
// 与读镜像仓库的后台任务（要联网）
func (r *readRig) start() {
	r.t.Helper()
	m, err := NewMaster()
	if err != nil {
		r.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.m, r.cancel = m, cancel
	for _, step := range []func() error{m.store.Start, m.bus.Start, m.eventPersist.Start, m.alertManager.Start, func() error { return m.aiopsEngine.Start(ctx) }, m.conditions.Start} {
		if err := step(); err != nil {
			r.t.Fatal(err)
		}
	}
	m.planner.Start()
	m.profileHints.Start()
	m.capacity.Start()
	m.health.Start()
	m.errorGroups.Start()
	m.hourStats.Start(ctx)
	m.releaseWatch.Start(ctx)
	m.serviceWorkloads.Start(ctx)
	m.localAccounts.Start()
	m.programs.Start()
	m.machines.Start()
	for _, take := range []string{agentproto.TopicOps, agentproto.TopicAI} {
		go r.answer(ctx, m, take)
	}
}

func (r *readRig) stop() {
	r.t.Helper()
	r.cancel()
	if err := r.m.Stop(); err != nil {
		r.t.Error(err)
	}
}

// answer 扮 Station：取一条查询，照样例回
func (r *readRig) answer(ctx context.Context, m *Master, take string) {
	for ctx.Err() == nil {
		cmd, err := m.bus.WaitCommand(ctx, readCluster, take, time.Hour)
		if err != nil || cmd == nil {
			continue
		}
		result := &command.Result{CommandID: cmd.ID, Success: true, ExecutedAt: time.Now()}
		key := cmd.Action
		if sub, _ := cmd.Params["sub_action"].(string); sub != "" {
			key += "/" + sub
		}
		if sample, ok := r.stationAnswer(key); ok {
			raw, err := json.Marshal(sample)
			if err != nil {
				panic(err)
			}
			result.Output = string(raw)
			if text, isText := sample.(string); isText {
				result.Output = text
			}
		} else {
			r.unanswered[key] = true
			result.Success, result.Code, result.Error = false, command.CodeNotFound, "样例里没有"
		}
		_, _ = m.bus.AckCommand(readCluster, cmd.ID, result)
	}
}

// play 集群报 total 这么久的快照，每 every 一份。除了采集时刻每份都一样：对象没有变，就没有按随机编号排先后的变更
func (r *readRig) play(total, every time.Duration) {
	r.samples.now = time.Now()
	for seq, end := uint64(1), time.Now().Add(total); time.Now().Before(end); seq++ {
		snap := sampleOf[cluster.ClusterSnapshot](r.samples)
		snap.ClusterID, snap.FetchedAt, snap.SnapshotSeq = readCluster, time.Now(), seq
		tidySnapshot(&snap)
		if err := r.m.processor.ProcessSnapshot(context.Background(), readCluster, &snap); err != nil {
			r.t.Fatal(err)
		}
		if err := r.m.processor.ProcessHeartbeat(readCluster, "v1.0.0"); err != nil {
			r.t.Fatal(err)
		}
		synctest.Wait()
		time.Sleep(every)
	}
	synctest.Wait()
}

// seed 库里每种东西各写一份：各仓库新建、保存、追加一条的方法逐个调，参数按类型造。
// 有先后要求的（先有事件才有它的时间线）靠多试几遍
func (r *readRig) seed() {
	ctx := context.Background()
	type call struct {
		name string
		run  func() error
	}
	var calls []call
	db := reflect.ValueOf(r.m.database).Elem()
	for i := range db.NumField() {
		repo := db.Field(i)
		if repo.Kind() != reflect.Interface || repo.IsNil() {
			continue
		}
		for j := range repo.NumMethod() {
			method, name := repo.Method(j), db.Type().Field(i).Name+"."+repo.Type().Method(j).Name
			if args, ok := r.seedArgs(ctx, method.Type(), repo.Type().Method(j).Name, name); ok {
				calls = append(calls, call{name, func() error {
					out := method.Call(args)
					err, _ := out[len(out)-1].Interface().(error)
					return err
				}})
			}
		}
	}
	failed := map[string]error{}
	for range 3 {
		var again []call
		for _, c := range calls {
			if err := c.run(); err != nil {
				failed[c.name] = err
				again = append(again, c)
			} else {
				delete(failed, c.name)
			}
		}
		calls = again
	}
	for name, err := range failed {
		r.t.Errorf("没写进库：%s：%v", name, err)
	}
}

func (r *readRig) seedArgs(ctx context.Context, method reflect.Type, name, full string) ([]reflect.Value, bool) {
	if !slices.ContainsFunc([]string{"Create", "Upsert", "Save", "Insert", "Add", "Record"}, func(p string) bool { return strings.HasPrefix(name, p) }) ||
		slices.Contains(notSeeded, full) || method.NumIn() < 2 || method.NumOut() == 0 || !method.Out(method.NumOut()-1).Implements(reflect.TypeFor[error]()) {
		return nil, false
	}
	args := []reflect.Value{reflect.ValueOf(ctx)}
	for i := 1; i < method.NumIn(); i++ {
		in := method.In(i)
		value := reflect.New(in).Elem()
		switch base := in; {
		case in.Kind() == reflect.Pointer || in.Kind() == reflect.Slice:
			if base = in.Elem(); base.Kind() == reflect.Pointer {
				base = base.Elem()
			}
			if base.Kind() != reflect.Struct {
				return nil, false
			}
			fallthrough
		case in.Kind() == reflect.Struct && in != sampleTimeType:
			r.samples.fill(value, "", "", 0)
		case in.Kind() == reflect.Int || in.Kind() == reflect.Int64:
			value.SetInt(10)
		case full == "AIAutonomy.SaveWithTriggerMode" && in.Kind() == reflect.String:
			// 角色与触发方式给空：只写档位这一行
		default:
			return nil, false
		}
		args = append(args, value)
	}
	if fix := seedFixups[full]; fix != nil {
		fix(args)
	}
	return args, true
}
