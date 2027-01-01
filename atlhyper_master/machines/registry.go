package machines

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/opaquetoken"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/machine"
)

var log = logger.Module("Machines")

// tokenPrefix 令牌的固定开头，一眼认得出是什么
const tokenPrefix = "atlm_"

// maxPerCluster 一个集群最多登记多少台
const maxPerCluster = 500

var (
	// ErrNameTaken 名字已经有了：别的机器，或集群里的一台节点
	ErrNameTaken = errors.New("这个名字已经有了")
	// ErrNoCluster 没有这个集群
	ErrNoCluster = errors.New("没有这个集群")
)

// Clusters 登记时要问的：有没有这个集群、它的节点叫什么
type Clusters interface {
	// NodeNames 集群里各台节点的名字；没有这个集群时 known 为假
	NodeNames(ctx context.Context, clusterID string) (names []string, known bool, err error)
}

// Machine 一台登记着的机器
type Machine struct {
	ID, ClusterID, Name string
	SometimesOff        bool // 平时会关机：没有声音只记，不通知
	Collect             Collect
	Installed           *Installed // 那台机器上装的是哪一份；还没送回来过为 nil
	CreatedBy           string
	CreatedAt           time.Time
	TokenIssuedAt       time.Time
	LastSeenAt          time.Time // 最近一次收下它的数据；零值 = 从来没有
	// MetricsAt 最近一次收下它自己的指标，⛔ 不算日志与应用的；主控起来之后还没有收到过为零值，不存库。刚换上新程序的机器看它证明自己成了
	MetricsAt time.Time
	// SilentSince 从什么时候起没有声音（见 silence.go）；零值 = 有声音，或还没到算没有声音的时候
	SilentSince time.Time
	lead        string    // 与哪一台一起没有声音的（编号；自己一台时是它自己）
	backAt      time.Time // 没有声音之后又收到第一批的时刻
}

// registry 登记着的全部机器。整份留在内存里：每批数据都要按令牌认一次，吊销要当场生效
type registry struct {
	repo     database.MachineRepository
	clusters Clusters
	now      func() time.Time

	mu      sync.RWMutex
	byID    map[string]*Machine
	hashOf  map[string]string // 编号 → 令牌的散列
	byHash  map[string]string // 令牌的散列 → 编号
	unsaved map[string]bool   // 最近一次收到的时刻还没写库的
}

func newRegistry(repo database.MachineRepository, clusters Clusters, now func() time.Time) *registry {
	return &registry{repo: repo, clusters: clusters, now: now,
		byID: map[string]*Machine{}, hashOf: map[string]string{}, byHash: map[string]string{}, unsaved: map[string]bool{}}
}

// load 启动时从库里读回；读不出来就启动失败：当成一台都没有的话，每台机器都会被告诉令牌无效、把数据丢掉
func (r *registry) load(ctx context.Context) error {
	rows, err := r.repo.ListLive(ctx)
	if err != nil {
		return fmt.Errorf("读登记着的机器: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, row := range rows {
		m := &Machine{ID: row.ID, ClusterID: row.ClusterID, Name: row.Name, SometimesOff: row.SometimesOff, CreatedBy: row.CreatedBy,
			CreatedAt: row.CreatedAt, TokenIssuedAt: row.TokenIssuedAt, Collect: NothingMore()}
		if err := m.readCollect(row); err != nil {
			return err
		}
		if row.LastSeenAt != nil {
			m.LastSeenAt = *row.LastSeenAt
		}
		if row.SilentSince != nil {
			m.SilentSince, m.lead = *row.SilentSince, row.SilentWith
		}
		r.put(m, row.TokenHash)
	}
	return nil
}

func (r *registry) put(m *Machine, hash string) {
	r.byID[m.ID], r.hashOf[m.ID], r.byHash[hash] = m, hash, m.ID
}

// identify 出示的令牌是哪一台的；没登记过、换掉了、吊销了的 ok 为假
func (r *registry) identify(token string) (m Machine, ok bool) {
	if !strings.HasPrefix(token, tokenPrefix) {
		return Machine{}, false
	}
	hash := opaquetoken.Hash(token)
	r.mu.RLock()
	defer r.mu.RUnlock()
	id, found := r.byHash[hash]
	if !found || !opaquetoken.Matches(token, r.hashOf[id]) {
		return Machine{}, false
	}
	return *r.byID[id], true
}

func (r *registry) get(id string) (Machine, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if m := r.byID[id]; m != nil {
		return *m, true
	}
	return Machine{}, false
}

// list 一个集群的，按名字排；clusterID 为空 = 全部
func (r *registry) list(clusterID string) []Machine {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := []Machine{}
	for _, m := range r.byID {
		if clusterID == "" || m.ClusterID == clusterID {
			out = append(out, *m)
		}
	}
	slices.SortFunc(out, func(a, b Machine) int {
		return strings.Compare(a.ClusterID+"/"+a.Name, b.ClusterID+"/"+b.Name)
	})
	return out
}

// add 登记一台，返回只给这一次的令牌
func (r *registry) add(ctx context.Context, clusterID, name string, sometimesOff bool, collect Collect, by string) (Machine, string, error) {
	if err := machine.ValidateName(name); err != nil {
		return Machine{}, "", err
	}
	collect, wrong, err := collect.normalize()
	if err != nil {
		return Machine{}, "", &CollectError{Path: wrong, Err: err}
	}
	kept, err := json.Marshal(collect)
	if err != nil {
		return Machine{}, "", err
	}
	nodes, known, err := r.clusters.NodeNames(ctx, clusterID)
	switch {
	case err != nil:
		return Machine{}, "", err
	case !known:
		return Machine{}, "", ErrNoCluster
	case slices.Contains(nodes, name):
		return Machine{}, "", ErrNameTaken
	}
	token, err := opaquetoken.Generate(tokenPrefix)
	if err != nil {
		return Machine{}, "", err
	}
	id, err := newID()
	if err != nil {
		return Machine{}, "", err
	}
	now := r.now().UTC().Truncate(time.Second)
	row := &database.Machine{ID: id, ClusterID: clusterID, Name: name, TokenHash: token.Hash, TokenIssuedAt: now, SometimesOff: sometimesOff, Collect: string(kept), CreatedBy: by, CreatedAt: now}
	if err := r.repo.Create(ctx, row, maxPerCluster); errors.Is(err, database.ErrMachineExists) {
		return Machine{}, "", ErrNameTaken
	} else if err != nil {
		return Machine{}, "", err
	}
	m := &Machine{ID: id, ClusterID: clusterID, Name: name, SometimesOff: sometimesOff, Collect: collect, CreatedBy: by, CreatedAt: now, TokenIssuedAt: now}
	r.mu.Lock()
	r.put(m, token.Hash)
	r.mu.Unlock()
	log.Info("登记了一台外面的机器", "cluster", clusterID, "machine", name)
	return *m, token.Plaintext, nil
}

func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (r *registry) setSometimesOff(ctx context.Context, id string, sometimesOff bool) (Machine, error) {
	if err := r.repo.SetSometimesOff(ctx, id, sometimesOff); err != nil {
		return Machine{}, err
	}
	return r.change(id, func(m *Machine) { m.SometimesOff = sometimesOff })
}

// rotate 换一枚令牌，旧的当场作废
func (r *registry) rotate(ctx context.Context, id string) (Machine, string, error) {
	token, err := opaquetoken.Generate(tokenPrefix)
	if err != nil {
		return Machine{}, "", err
	}
	now := r.now().UTC().Truncate(time.Second)
	if err := r.repo.SetToken(ctx, id, token.Hash, now); err != nil {
		return Machine{}, "", err
	}
	m, err := r.change(id, func(m *Machine) {
		delete(r.byHash, r.hashOf[id])
		r.hashOf[id], r.byHash[token.Hash] = token.Hash, id
		m.TokenIssuedAt = now
	})
	if err == nil {
		log.Info("换了一枚机器的令牌", "cluster", m.ClusterID, "machine", m.Name)
	}
	return m, token.Plaintext, err
}

// revoke 吊销并从列表拿掉
func (r *registry) revoke(ctx context.Context, id string) (Machine, error) {
	if err := r.repo.Revoke(ctx, id, r.now()); err != nil {
		return Machine{}, err
	}
	m, err := r.change(id, func(*Machine) {
		delete(r.byHash, r.hashOf[id])
		delete(r.hashOf, id)
		delete(r.byID, id)
		delete(r.unsaved, id)
	})
	if err == nil {
		log.Info("吊销了一台外面的机器", "cluster", m.ClusterID, "machine", m.Name)
	}
	return m, err
}

// change 改内存里的那一份（库已经改过）
func (r *registry) change(id string, apply func(*Machine)) (Machine, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.byID[id]
	if m == nil {
		return Machine{}, database.ErrMachineNotFound
	}
	apply(m)
	return *m, nil
}

// seen 收下了它的一批数据；库稍后由 saveSeen 写
func (r *registry) seen(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m := r.byID[id]; m != nil {
		m.LastSeenAt = r.now().UTC()
		r.unsaved[id] = true
		if !m.SilentSince.IsZero() && m.backAt.IsZero() {
			m.backAt = m.LastSeenAt
		}
	}
}

// seenMetrics 收下的那一批是它自己的指标
func (r *registry) seenMetrics(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m := r.byID[id]; m != nil {
		m.MetricsAt = r.now().UTC()
	}
}

// saveSeen 把最近一次收到的时刻写进库：重启之后还说得出上一次是什么时候。写不进去的下一次再写
func (r *registry) saveSeen(ctx context.Context) {
	r.mu.Lock()
	at := make(map[string]time.Time, len(r.unsaved))
	for id := range r.unsaved {
		at[id] = r.byID[id].LastSeenAt
	}
	clear(r.unsaved)
	r.mu.Unlock()
	for id, t := range at {
		if err := r.repo.NoteSeen(ctx, id, t); err != nil {
			log.Warn("没记下机器最近一次的时刻，稍后再写", "machine", id, "err", err)
			r.mu.Lock()
			if r.byID[id] != nil {
				r.unsaved[id] = true
			}
			r.mu.Unlock()
		}
	}
}
