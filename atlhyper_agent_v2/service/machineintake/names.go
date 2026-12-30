package machineintake

import (
	"sync"
	"time"
)

const (
	// maxServicesPerMachine 一台机器上最多认几个服务。名字是应用自己起的，可以每次都换一个：不限的话，服务列表会被它占满
	maxServicesPerMachine = 50
	serviceNameKept       = 24 * time.Hour
)

// serviceNames 各台机器上最近一天见过哪几个服务
type serviceNames struct {
	mu   sync.Mutex
	seen map[string]map[string]time.Time // 机器编号 → 服务 → 最近一次
}

// admit 这台机器上的这个服务收不收：见过的照收，新的在没到上限时收
func (n *serviceNames) admit(machineID, service string, now time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.seen == nil {
		n.seen = map[string]map[string]time.Time{}
	}
	known := n.seen[machineID]
	if known == nil {
		known = map[string]time.Time{}
		n.seen[machineID] = known
	}
	if _, ok := known[service]; !ok && len(known) >= maxServicesPerMachine {
		for name, at := range known {
			if now.Sub(at) > serviceNameKept {
				delete(known, name)
			}
		}
		if len(known) >= maxServicesPerMachine {
			return false
		}
	}
	known[service] = now
	return true
}
