package aiops

// Trouble 一处坏成什么样，粗分成几类：几处一起坏的合成一件时，靠它看各处的毛病一不一样、逐个写出来
type Trouble string

const (
	TroubleDown         Trouble = "down"          // 没就绪、副本断了、一个 Pod 都没有
	TroubleCrashing     Trouble = "crashing"      // 起来就退出，看不出为什么
	TroubleMemoryKilled Trouble = "memory_killed" // 内存到了上限被终止
	TroubleImage        Trouble = "image"         // 拉不到镜像
	TroubleCannotStart  Trouble = "cannot_start"  // 配置、挂载、镜像里的命令有误，容器建不起来
	TroubleUnscheduled  Trouble = "unscheduled"   // Pod 排不上节点
	TroubleFailing      Trouble = "failing"       // 请求失败
	TroubleSlow         Trouble = "slow"          // 变慢
	TroubleFewer        Trouble = "fewer"         // 请求没了、少了
	TroubleUnreachable  Trouble = "unreachable"   // 从外面打不开
	TroubleOther        Trouble = "other"         // 其余：照事件自己的说法
)

// Troubles 全部几类（各语言都要有说法）
var Troubles = []Trouble{TroubleDown, TroubleCrashing, TroubleMemoryKilled, TroubleImage, TroubleCannotStart, TroubleUnscheduled, TroubleFailing, TroubleSlow, TroubleFewer, TroubleUnreachable, TroubleOther}

// containerTroubles 容器、K8s 事件、发布卡住的原因码 → 哪一类；没列的是没就绪
var containerTroubles = map[string]Trouble{
	"CrashLoopBackOff": TroubleCrashing, "Error": TroubleCrashing, "RecentCrash": TroubleCrashing, "BackOff": TroubleCrashing, RolloutCrashing: TroubleCrashing,
	ReasonOOMKilled:    TroubleMemoryKilled,
	"ImagePullBackOff": TroubleImage, "ErrImagePull": TroubleImage, "InvalidImageName": TroubleImage, RolloutImagePull: TroubleImage,
	"CreateContainerConfigError": TroubleCannotStart, "CreateContainerError": TroubleCannotStart, "RunContainerError": TroubleCannotStart, "ContainerCannotRun": TroubleCannotStart, "StartError": TroubleCannotStart,
	"Failed": TroubleCannotStart, "FailedMount": TroubleCannotStart, "FailedAttachVolume": TroubleCannotStart, RolloutCannotStart: TroubleCannotStart, RolloutNoPods: TroubleCannotStart,
	"FailedScheduling": TroubleUnscheduled, RolloutUnschedulable: TroubleUnscheduled,
}

// TroubleOf 出的事是哪一类；不知道出了什么事为空串
func TroubleOf(h *Happened) Trouble {
	w := WhatOf(h)
	if w == nil {
		return ""
	}
	switch w.Kind {
	case WhatMemoryKilled:
		return TroubleMemoryKilled
	case WhatContainer, WhatEvent, WhatRollout:
		if t, ok := containerTroubles[w.Reason]; ok {
			return t
		}
		return TroubleDown
	case WhatNewVersion:
		if t, ok := containerTroubles[w.Reason]; ok {
			return t
		}
		return TroubleCrashing
	case WhatRestarted:
		return TroubleCrashing
	case WhatUnavailable, WhatNoPods:
		return TroubleDown
	case WhatFailing:
		return TroubleFailing
	case WhatSlow:
		return TroubleSlow
	case WhatNoRequests, WhatFewRequests:
		return TroubleFewer
	case WhatUnreachable:
		return TroubleUnreachable
	case WhatSignal:
		switch w.Signal {
		case SignalNotReady, SignalWorkloadUnavailable, SignalContainerCrash:
			return TroubleDown
		case SignalAPMErrors:
			return TroubleFailing
		case SignalAPMLatency:
			return TroubleSlow
		case SignalRequestDrop:
			return TroubleFewer
		}
	}
	return TroubleOther
}

// OwnReason 这一类自己说得清为什么：内存到了上限、镜像拉不下来、配置有误、排不上节点。不用别处的原因来解释它
func (t Trouble) OwnReason() bool {
	switch t {
	case TroubleMemoryKilled, TroubleImage, TroubleCannotStart, TroubleUnscheduled:
		return true
	}
	return false
}

// AlikeTroubles 几处的毛病说得上是同一类：都没就绪、都在报错……。从外面打不开是背后坏了的结果，不算一类；不知道的不算进去
func AlikeTroubles(troubles []Trouble) bool {
	var found Trouble
	for _, t := range troubles {
		switch {
		case t == "" || t == TroubleUnreachable:
		case found == "":
			found = t
		case t != found:
			return false
		}
	}
	return found != TroubleOther
}

// AppKey 是哪个应用：命名空间与名字，不分工作负载、服务、环境
func AppKey(subject string) string {
	ns, typ, name := SplitEntityKey(subject)
	if typ == "" {
		return subject
	}
	return ns + "/" + name
}

// MissedTrouble 监控数据断着的那一段里坏过、已经好了的一个服务
type MissedTrouble struct {
	Subject string  `json:"subject"`
	Kind    Trouble `json:"kind"` // TroubleFailing / TroubleSlow
	Minutes int     `json:"minutes"`
}
