package machines

import (
	"context"
	"errors"
	"slices"
	"time"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/machines/containers"
	"AtlHyper/atlhyper_master_v2/machines/scripts"
	"AtlHyper/atlhyper_master_v2/machines/updates"
	"AtlHyper/model_v3/agentproto"
)

// saveSeenEvery 多久把各台最近一次收到的时刻写一次库
const saveSeenEvery = 30 * time.Second

// Service 不在 K8s 里的机器：登记、收、转交
type Service struct {
	registry   *registry
	intake     *intake
	readings   readings
	silences   silenceCache
	scripts    *scripts.Book
	containers *containers.Book
	drops      drops
	apps       apps
	updates    *updates.Book
	programs   *programStore
	now        func() time.Time
	cancel     context.CancelFunc
	done       chan struct{}
}

// NewMachineService 读回登记着的机器；读不出来时返回错误
func NewMachineService(ctx context.Context, repo database.MachineRepository, items database.MachineItemRepository, updating database.MachineUpdateRepository, clusters Clusters, now func() time.Time) (*Service, error) {
	if now == nil {
		now = time.Now
	}
	bootID, err := newID()
	if err != nil {
		return nil, err
	}
	reg := newRegistry(repo, clusters, now)
	if err := reg.load(ctx); err != nil {
		return nil, err
	}
	s := &Service{registry: reg, now: now, programs: Programs, intake: &intake{registry: reg, relay: newRelay(now), bootID: bootID}}
	s.scripts, s.containers = scripts.NewBook(items, s, now), containers.NewBook(items, s, now)
	s.updates = updates.NewBook(updating, fleet{s}, now)
	if err := errors.Join(s.scripts.Load(ctx), s.containers.Load(ctx), s.updates.Load(ctx)); err != nil {
		return nil, err
	}
	return s, nil
}

// Start 开始定时看有没有声音，并把最近一次收到的时刻写库
func (s *Service) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel, s.done = cancel, make(chan struct{})
	go func() {
		defer close(s.done)
		judge, save := time.NewTicker(judgeEvery), time.NewTicker(saveSeenEvery)
		defer judge.Stop()
		defer save.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-judge.C:
				s.judgeSilences(ctx)
				s.updates.Step(ctx)
			case <-save.C:
				s.save(ctx)
			}
		}
	}()
}

// Drain 主控要停了：等着 Station 回音的都当场让机器晚点再送，不拖着停止。要在停网关之前
func (s *Service) Drain() { close(s.intake.relay.draining) }

// Stop 停下，并把还没写库的写完。要在停网关与给 Station 的口之后
func (s *Service) Stop() {
	if s.cancel == nil {
		return
	}
	s.cancel()
	<-s.done
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.save(ctx)
}

func (s *Service) save(ctx context.Context) {
	s.registry.saveSeen(ctx)
	s.scripts.Save(ctx)
	s.containers.Save(ctx)
}

// ==================== 登记（设置页） ====================

// List 一个集群下面的，按名字排；clusterID 为空 = 全部
func (s *Service) List(clusterID string) []Machine { return s.registry.list(clusterID) }

// IsRegistered 这个集群下面登记着叫这个名字的机器没有
func (s *Service) IsRegistered(clusterID, name string) bool {
	return slices.ContainsFunc(s.registry.list(clusterID), func(m Machine) bool { return m.Name == name })
}

// Silences 这台最近几次没有声音，新的在前
func (s *Service) Silences(ctx context.Context, id string, limit int) ([]database.MachineSilence, error) {
	return s.registry.repo.ListSilences(ctx, id, limit)
}

// Get 按编号取一台
func (s *Service) Get(id string) (Machine, bool) { return s.registry.get(id) }

// Add 登记一台，返回只给这一次的令牌。名字不合规矩返回 machine.ErrInvalidName，已经有了返回 ErrNameTaken，
// 没有这个集群返回 ErrNoCluster，到上限返回 database.ErrMachineLimitReached，收什么写得不对返回 *CollectError
func (s *Service) Add(ctx context.Context, clusterID, name string, sometimesOff bool, collect Collect, by string) (Machine, string, error) {
	return s.registry.add(ctx, clusterID, name, sometimesOff, collect, by)
}

// SetCollect 改收什么：那台机器上的 Agent 自己换上（Machine.Switching）；早先那种装法的要再跑一次命令（Machine.Outdated）
func (s *Service) SetCollect(ctx context.Context, id string, collect Collect) (Machine, error) {
	return s.registry.setCollect(ctx, id, collect)
}

// SetSometimesOff、RotateToken、Revoke 没有这台时返回 database.ErrMachineNotFound
func (s *Service) SetSometimesOff(ctx context.Context, id string, sometimesOff bool) (Machine, error) {
	return s.registry.setSometimesOff(ctx, id, sometimesOff)
}

// RotateToken 换一枚令牌，旧的当场作废；返回只给这一次的新令牌
func (s *Service) RotateToken(ctx context.Context, id string) (Machine, string, error) {
	return s.registry.rotate(ctx, id)
}

// Revoke 吊销并从列表拿掉，返回拿掉的那一台
func (s *Service) Revoke(ctx context.Context, id string) (Machine, error) {
	m, err := s.registry.revoke(ctx, id)
	if err == nil {
		s.forgetReading(m) // 再登记一台同名的，不拿这一台的数说
		s.scripts.ForgetMachine(id)
		s.containers.ForgetMachine(id)
		s.silences.forget(id)
		s.updates.ForgetMachine(id)
	}
	return m, err
}

// ==================== 机器来（网关的 /ingest/） ====================

// Identify 出示的令牌是哪一台的；认不出时 ok 为假
func (s *Service) Identify(token string) (Machine, bool) { return s.registry.identify(token) }

// Receive 收下一批，等 Station 说存下了才算；最多等 25 秒
func (s *Service) Receive(ctx context.Context, m Machine, up Upload) UploadResult {
	return s.intake.receive(ctx, m, up)
}

// StationReady 这个集群的 Station 现在在不在取
func (s *Service) StationReady(clusterID string) bool {
	_, ok := s.intake.relay.openSince(clusterID)
	return ok
}

// CollectPlan 这台机器上收什么，给安装脚本与机器上的 Agent 看
func (s *Service) CollectPlan(m Machine) string {
	plan := m.Collect.plan()
	plan.Program, plan.Update = s.programs.Version(), s.updates.Wanted(m.ID)
	return plan.Encode()
}

// CollectorConfig 早先装着官方采集器的机器要的配置
func (s *Service) CollectorConfig(m Machine, part machineconfig.OfficialPart) ([]byte, error) {
	return machineconfig.RenderOfficial(m.Collect.plan(), part)
}

// NoteInstalled 机器上现在怎样（machine.Report）：照哪一份收的、哪些读不了
func (s *Service) NoteInstalled(ctx context.Context, m Machine, report string) error {
	installed, err := parseInstalled(report, m.Collect, s.now())
	if err != nil {
		return err
	}
	if err := s.registry.setInstalled(ctx, m.ID, installed); err != nil {
		return err
	}
	return s.updates.Report(ctx, m.ID, installed.Update)
}

// ==================== Station 来（主控给 Station 的口） ====================

// TakeBatches Station 来取这个集群的，没有时最多等 wait
func (s *Service) TakeBatches(ctx context.Context, clusterID string, wait time.Duration) []agentproto.MachineBatch {
	return s.intake.takeBatches(ctx, clusterID, wait)
}

// SettleBatches Station 取走的几批各自怎样了
func (s *Service) SettleBatches(clusterID string, receipts []agentproto.MachineReceipt) {
	s.intake.relay.settle(clusterID, receipts)
}
