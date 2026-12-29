package k8s

import (
	"context"
	"fmt"
	"maps"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/common/logger"
)

var backendLog = logger.Module("IngressBackends")

const (
	// backendNamesFor 对一次名字用多久：每次查入口的数都会来问
	backendNamesFor = 30 * time.Second
	// rememberedBackends 最多记住多少个对出来过的名字
	rememberedBackends = 10_000
)

// backendNameSource 见 repository.BackendNameSource。对出来过的记着：路由改了规则、服务删掉之后，
// 库里最近几天的数还是原来的名字，照样归到原来的服务
type backendNameSource struct {
	read func(ctx context.Context) (repository.BackendNames, error)
	now  func() time.Time

	mu         sync.Mutex
	current    repository.BackendNames
	readAt     time.Time
	remembered map[string]string
}

func newBackendNameSource(read func(ctx context.Context) (repository.BackendNames, error)) *backendNameSource {
	return &backendNameSource{read: read, now: time.Now, remembered: map[string]string{}}
}

// BackendNames 见接口。读失败时用上一次的；一次都没读到过才是错误
func (s *backendNameSource) BackendNames(ctx context.Context) (repository.BackendNames, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil || s.now().Sub(s.readAt) >= backendNamesFor {
		names, err := s.read(ctx)
		switch {
		case err == nil:
			s.current, s.readAt = names, s.now()
		case s.current == nil:
			return nil, fmt.Errorf("读集群里的服务与路由: %w", err)
		default:
			backendLog.Warn("读集群里的服务与路由失败，这一次用上一次对出来的", "err", err)
		}
	}
	return rememberingNames{current: s.current, source: s}, nil
}

type rememberingNames struct {
	current repository.BackendNames
	source  *backendNameSource
}

// ServiceOf 先看现在的，对不上再看以前对出来过的
func (n rememberingNames) ServiceOf(backend string) (string, bool) {
	n.source.mu.Lock()
	defer n.source.mu.Unlock()
	key, ok := n.current.ServiceOf(backend)
	if !ok {
		key, ok = n.source.remembered[backend]
		return key, ok
	}
	if len(n.source.remembered) >= rememberedBackends {
		clear(n.source.remembered)
	}
	n.source.remembered[backend] = key
	return key, true
}

// nameIndex 名字 → 对得上的服务。同一个名字对得上两个服务时（「a-b」的 c 与 a 的「b-c」拼出来一样）记着是分不清的
type nameIndex map[string]string

const ambiguous = ""

func (i nameIndex) add(name, serviceKey string) {
	if have, ok := i[name]; ok && have != serviceKey {
		serviceKey = ambiguous
	}
	i[name] = serviceKey
}

// merge 把 other 里有、自己没有的补上
func (i nameIndex) merge(other nameIndex) {
	missing := maps.Clone(other)
	maps.DeleteFunc(missing, func(name, _ string) bool { _, ok := i[name]; return ok })
	maps.Copy(i, missing)
}
