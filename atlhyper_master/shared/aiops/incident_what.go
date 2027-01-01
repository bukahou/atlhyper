package aiops

import "time"

// IncidentWhat 「出了什么事」给页面的样子：用哪一种说法（Kind）与要填的几个数。字在页面的语言文件里；
// 用哪种说法、先说哪一样只在 WhatOf 里定，通知（notify/alert 的 now）按它给的那一种挑句子，两边的字由共用的样例核对
type IncidentWhat struct {
	Kind string `json:"kind"`
	// Signal、Reason 是哪一类信号与原因码；没有为空串。从外面打不开的，探测说得清为什么时 Reason 是探测的失败类别（现在只有证书过期）
	Signal string `json:"signal"`
	Reason string `json:"reason"`
	// Host 从外面打不开、证书快到期的是哪个域名；其余为空串
	Host string `json:"host"`
	// Number 坏掉的那个数：现在多少、平时多少；写不出数的为 null
	Number *WhatNumber `json:"number"`
	// Operation 主要是哪个接口（错误率、延迟）；说不出是哪一个为 null
	Operation *WorseOperation `json:"operation"`
	// OnlyOperation 整个服务的 P95 没变，慢的只是 Operation 这一个接口：Number 是它的
	OnlyOperation bool `json:"onlyOperation"`
	// Replicas 工作负载要几个副本、断了几个；不是工作负载、不知道为 null
	Replicas *WhatReplicas `json:"replicas"`
	// Services 集群错误日志主要来自哪几个服务
	Services []string `json:"services"`
	// Behind 打不开的入口背后，一个就绪的都没有的工作负载；没有为 null
	Behind *WhatObject `json:"behind"`
	// Memory 内存到了上限、快到上限的几个数；其余为 null
	Memory *WhatMemory `json:"memory"`
	// Machines 没有声音的是哪几台机器；别的事不带
	Machines *SilentMachines `json:"machines,omitempty"`
	// Script 失败了、没按时跑的是哪台机器上的哪个脚本；别的事不带
	Script *ScriptTrouble `json:"script,omitempty"`
	// Container 停了、没有再起来的是哪台机器上的哪个容器；别的事不带
	Container *ContainerTrouble `json:"machineContainer,omitempty"`
	// Disk 快满了的是哪台机器上的哪块盘；别的事没有
	Disk *DiskTrouble `json:"disk,omitempty"`
	// Middleware 出问题的是哪一套数据库、缓存，哪几样不对；别的事没有
	Middleware *MiddlewareTrouble `json:"middleware,omitempty"`
	// Hardware 哪一台的盘或内存要坏了，哪几样不对；别的事没有
	Hardware *HardwareTrouble `json:"hardware,omitempty"`
	// Condition 告警条件过的线；其余与看的人没有权限看条件的为 null
	Condition *WhatCondition `json:"condition"`
	// Days 证书还剩几天；其余为 0
	Days int `json:"days"`
	// At 里面的数是什么时候的
	At time.Time `json:"at"`
}

// 用哪一种说法（IncidentWhat.Kind）
const (
	WhatFailing       = "failing"        // 有多少请求失败
	WhatSlow          = "slow"           // 变慢了
	WhatNoRequests    = "no_requests"    // 一个请求都没有
	WhatFewRequests   = "few_requests"   // 请求只剩一小部分
	WhatRequestsOff   = "requests_off"   // 每秒请求数和平时不一样
	WhatErrorLogs     = "error_logs"     // 错误日志多了
	WhatContainer     = "container"      // 容器出问题，原因在 Reason
	WhatRestarted     = "restarted"      // 容器重启了
	WhatNewVersion    = "new_version"    // 新版本起不来，旧版本还在接请求；新版本是怎么坏的在 Signal、Reason
	WhatEvent         = "event"          // K8s 事件说出了事，原因在 Reason
	WhatNode          = "node"           // 节点连不上、重启了
	WhatUnavailable   = "unavailable"    // 副本断了，别的说不上来
	WhatNoPods        = "no_pods"        // 要几个副本，一个 Pod 都没有
	WhatMemoryKilled  = "memory_killed"  // 内存到了上限被终止
	WhatMemoryFilling = "memory_filling" // 内存快到上限
	WhatRollout       = "rollout"        // 发布卡住
	WhatUnreachable   = "unreachable"    // 从外面打不开
	WhatCertExpiring  = "cert_expiring"  // 证书快到期
	WhatMachineSilent = "machine_silent" // 不在 K8s 里的机器没有声音了
	WhatScriptFailed  = "script_failed"  // 外面的机器上的脚本失败了
	WhatScriptLate    = "script_late"    // 外面的机器上的脚本没按时跑
	// WhatContainerStopped 外面的机器上的容器停了、没有再起来
	WhatContainerStopped = "machine_container_stopped"
	// WhatDiskFilling 一台节点或机器上的一块盘快满了
	WhatDiskFilling = "disk_filling"
	// WhatMiddlewareTrouble 集群里的一套数据库、缓存出问题了
	WhatMiddlewareTrouble = "middleware_trouble"
	// WhatHardwareFailing 一台节点或机器的盘、内存要坏了
	WhatHardwareFailing = "hardware_failing"

	WhatConditionLine = "condition"     // 告警条件过线
	WhatSignal        = "signal"        // 其余：写是哪一类信号与原因
	WhatNoOwnSignal   = "no_own_signal" // 自己没有异常，是依赖的对象带的
)

// WhatNumber 现在多少、平时多少
type WhatNumber struct {
	Unit UsualUnit `json:"unit"`
	// Now 还没读到现在的数时为 null
	Now   *float64 `json:"now"`
	Usual *float64 `json:"usual"` // 不知道平时多少为 null
	// Bound 「平时」是什么：about 平时、most 平时最多、least 平时至少、accepted 人认作的新的平时
	Bound string     `json:"bound"`
	Since *time.Time `json:"since"` // 从什么时候起一直这样；不知道为 null
	// Times 条数是平时的几倍；不是条数、不到三倍、不知道平时的为 0
	Times int `json:"times"`
}

const (
	UsualAbout    = "about"
	UsualMost     = "most"
	UsualLeast    = "least"
	UsualAccepted = "accepted"
)

type WhatReplicas struct {
	Desired int `json:"desired"`
	Down    int `json:"down"`
}

type WhatObject struct {
	Type      string `json:"type"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type WhatMemory struct {
	Container  string `json:"container"`
	Limit      string `json:"limit"`      // K8s 的写法；没设上限为空串
	Restarts   int    `json:"restarts"`   // 一共重启过几次；不知道为 0
	NowBytes   int64  `json:"nowBytes"`   // 快到上限的：现在用了多少
	LimitBytes int64  `json:"limitBytes"` // 快到上限的：上限
	// FullFrom 快到上限的：最早几点到；其余为 null
	FullFrom *time.Time `json:"fullFrom"`
}

type WhatCondition struct {
	Name      string  `json:"name"`
	Value     float64 `json:"value"`
	Threshold float64 `json:"threshold"`
	Op        string  `json:"op"`
	Unit      string  `json:"unit"`
}

// WithoutCondition 看的人没有权限看条件：去掉名字与数
func (w *IncidentWhat) WithoutCondition() *IncidentWhat {
	if w == nil || w.Condition == nil {
		return w
	}
	out := *w
	out.Condition = nil
	return &out
}

// WhatOf 该用哪一种说法、填什么；不知道出了什么事为 nil
func WhatOf(h *Happened) *IncidentWhat {
	if h.empty() {
		return nil
	}
	w := &IncidentWhat{Services: []string{}, At: h.At.UTC()}
	if r := h.Serving; r != nil && r.Desired > 0 {
		w.Replicas = &WhatReplicas{Desired: r.Desired, Down: r.Desired - min(r.Available, r.Desired)}
	}
	p := h.Problem
	if p != nil {
		w.Signal, w.Reason = p.Signal, p.Reason
	}
	switch {
	case h.Condition != nil:
		c := h.Condition
		w.Kind, w.Condition = WhatConditionLine, &WhatCondition{Name: c.Name, Value: c.Value, Threshold: c.Threshold, Op: c.Op, Unit: c.Unit}
	case h.Detector != nil && h.Detector.Key == DetectorMachineSilent:
		w.Kind, w.Machines = WhatMachineSilent, h.Detector.Silent.In(time.UTC)
	case h.Detector != nil && IsItemDetector(h.Detector.Key):
		w.fromMachineItem(h.Detector)
	case h.Detector != nil:
		w.Kind, w.Host, w.Reason = WhatUnreachable, h.Detector.Target, h.Detector.Reason
		if h.Detector.Key == DetectorCertExpiring {
			w.Kind, w.Days = WhatCertExpiring, h.Detector.Value
		}
		if h.Behind != nil {
			namespace, typ, name := SplitEntityKey(h.Behind.Subject)
			w.Behind = &WhatObject{Type: typ, Namespace: namespace, Name: name}
		}
	case h.saysMemoryKill():
		w.Kind, w.Memory = WhatMemoryKilled, &WhatMemory{Container: h.MemoryKill.Container, Limit: h.MemoryKill.Limit, Restarts: h.MemoryKill.Restarts}
	case p == nil && w.Replicas == nil:
		w.Kind = WhatNoOwnSignal
	case p == nil:
		w.Kind = WhatUnavailable
	default:
		w.fromProblem(p)
		if w.saysSignal() && h.Serving.OnlyNewVersionDown(p) {
			w.Kind = WhatNewVersion
		}
	}
	return w
}

// WhatFromEvidence 没有存下「出了什么事」的旧事件：按证据写是哪一类问题，「持续变差」的带上当时的数。
// 证据里的数一直记到恢复之后，已经回到平时以内的不算当时的数，不写
func WhatFromEvidence(headline *IncidentHeadline, evidence []IncidentEvidence, startedAt time.Time) *IncidentWhat {
	if headline == nil {
		return nil
	}
	p := &IncidentProblem{Signal: headline.Signal, Reason: headline.Reason}
	at := startedAt
	for i := range evidence {
		if e := &evidence[i]; e.Signal == headline.Signal {
			p.Usual, p.Memory, at = e.Usual, e.Memory, e.LastSeen
			break
		}
	}
	w := WhatOf(&Happened{At: at, Problem: p})
	if w.Signal == SignalAlertCondition && w.Reason == reasonProbeFailures {
		w.Kind = WhatUnreachable
	}
	if w.Number.backToUsual() {
		w.Number.Now = nil
	}
	return w
}

func (n *WhatNumber) noteTimes() {
	if n.Now != nil && n.Usual != nil {
		n.Times = n.Unit.manyTimes(*n.Now, *n.Usual)
	}
}

// backToUsual 这个数已经在平时以内，说不了坏的时候怎样
func (n *WhatNumber) backToUsual() bool {
	if n == nil || n.Now == nil || n.Usual == nil {
		return false
	}
	switch {
	case n.Bound == UsualLeast:
		return *n.Now >= *n.Usual
	case n.Unit == UsualPerMinute || n.Unit == UsualPerSecond: // 请求量少了、多了都算，单看大小说不了
		return false
	}
	return *n.Now <= *n.Usual
}

// saysMemoryKill 出的事是不是容器内存撑满被终止
func (h *Happened) saysMemoryKill() bool { return SaysMemoryKill(h.MemoryKill, h.Problem, h.Raised) }

// SaysMemoryKill 出的事是不是容器内存撑满被终止（通知与页面同一个判断）。变重的那一刻带着它的就是：
// 那时问题还可能只记成「重启了」「副本少了」，不说内存就不知道为什么；反复这样被终止的，隔一会儿就只看得到「反复重启」「没就绪」，也是它
func SaysMemoryKill(kill *MemoryKill, p *IncidentProblem, raised bool) bool {
	return kill != nil && kill.Container != "" && (raised || p == nil || p.Reason == ReasonOOMKilled || kill.Looping && looksBroken(p.Signal))
}

// looksBroken 说的是容器、副本自己坏了（不是请求慢了、错了）
func looksBroken(signal string) bool {
	switch signal {
	case SignalContainerCrash, SignalRestarts, SignalNotReady, SignalWorkloadUnavailable, SignalK8sEvent:
		return true
	}
	return false
}

// reasonProbeFailures 从外面连续打不开的证据写的指标键
const reasonProbeFailures = "probe.consecutive_failures"

// DetectorCertExpiring 与 model.DetectorKey 里的同一个值（model 引用本包，这里引不了它）
const DetectorCertExpiring = "cert_expiring"

// fromProblem 检测看出来的问题
func (w *IncidentWhat) fromProblem(p *IncidentProblem) {
	w.Services = append(w.Services, p.LogServices...)
	switch {
	case p.Memory != nil:
		m := p.Memory
		full := m.FullFrom.UTC()
		w.Kind, w.Memory = WhatMemoryFilling, &WhatMemory{Container: m.Container, NowBytes: m.NowBytes, LimitBytes: m.LimitBytes, FullFrom: &full}
	case p.Rollout != nil:
		w.Kind, w.Reason = WhatRollout, p.Rollout.Reason
		w.Replicas = &WhatReplicas{Desired: p.Rollout.Desired, Down: p.Rollout.Desired - min(p.Rollout.Available, p.Rollout.Desired)}
	case p.NoPods != nil:
		w.Kind, w.Replicas = WhatNoPods, &WhatReplicas{Desired: p.NoPods.Desired, Down: p.NoPods.Desired}
	case p.Usual != nil:
		u := p.Usual
		since := u.Since.UTC()
		w.Number, w.Operation = &WhatNumber{Unit: u.Unit, Now: u.Now, Bound: UsualMost, Since: &since}, u.Operation
		w.OnlyOperation = u.Alone() != ""
		if usual, known := u.usualBound(); known {
			w.Number.Usual = &usual
		}
		w.Number.noteTimes()
		switch {
		case u.Accepted != nil:
			w.Number.Bound, w.Number.Times = UsualAccepted, 0
		case u.Unit == UsualPerMinute:
			w.Number.Bound = UsualLeast
		}
		w.Kind = kindOfUnit(u.Unit, u.Now)
	case p.Level != nil:
		now := p.Level.Now
		w.Number = &WhatNumber{Unit: p.Level.Unit, Now: &now, Usual: p.Level.Usual, Bound: UsualAbout}
		w.Number.noteTimes()
		w.Kind = kindOfUnit(p.Level.Unit, &now)
	default:
		w.Kind = kindOfSignal(p, w.Replicas != nil)
	}
}
