// atlhyper_master_v2/model/ai_autonomy.go
// AtlHyper 能做到哪一步（A2）：0 只看 / 1 调查 / 2 批准后动手 / 3 白名单里的自己动手
package model

import (
	"errors"
	"fmt"

	"AtlHyper/model_v3/command"
)

// 档位
const (
	AutonomyWatch       = 0 // 只看：不自动调用模型（深度分析的触发方式为手动；人主动提问、手动调查照常）
	AutonomyInvestigate = 1 // 调查：按触发方式自动调查，不生成方案
	AutonomyPropose     = 2 // 批准后动手：调查给出的改动建成待批准方案
	AutonomyAct         = 3 // 自己动手：白名单里的方案不等批准直接执行，其余照 2 档
)

// AutonomyLevels 全部档位，从低到高
var AutonomyLevels = []int{AutonomyWatch, AutonomyInvestigate, AutonomyPropose, AutonomyAct}

// AutonomyHandling 某一档 AtlHyper 自己做什么：会不会自己调模型，调查交上来的改动怎么处理（方案服务按它建方案、自己执行，
// 给模型的交报告说明也按它写）
type AutonomyHandling struct {
	// AutoModelCalls AtlHyper 自己调模型（自动摘要、自动调查、组员加入后的重查、自动起草复盘）；
	// 只有人发起的（提问、点调查、点起草）不受它限制。各自动入口都按它判断
	AutoModelCalls bool
	Propose        bool // 建成待批准的方案（2 档以上）；否则只留在报告里
	AutoExecute    bool // 白名单里的不等批准直接执行（3 档）
}

// HandlingAt 某一档 AtlHyper 自己做什么
func HandlingAt(level int) AutonomyHandling {
	return AutonomyHandling{AutoModelCalls: level >= AutonomyInvestigate, Propose: level >= AutonomyPropose, AutoExecute: level >= AutonomyAct}
}

// 某一档怎么用模型（设置页每一档下面那句话的码，说法由前端按码取）
const (
	ModelUseOnRequest = "on_request" // 只监看，不自动调用模型：只有人提问、点调查、点起草时才调
	ModelUseAutomatic = "automatic"  // 按触发设置自动调用模型（花费计入各用途的额度）
)

// ModelUse 这一档怎么用模型的码
func (h AutonomyHandling) ModelUse() string {
	if h.AutoModelCalls {
		return ModelUseAutomatic
	}
	return ModelUseOnRequest
}

// AutonomyLevelView 设置页的一档：档位与它怎么用模型
type AutonomyLevelView struct {
	Level    int    `json:"level"`
	ModelUse string `json:"modelUse"`
}

// AutonomyLevelViews 全部档位（从低到高），设置页按它列
func AutonomyLevelViews() []AutonomyLevelView {
	out := make([]AutonomyLevelView, 0, len(AutonomyLevels))
	for _, l := range AutonomyLevels {
		out = append(out, AutonomyLevelView{Level: l, ModelUse: HandlingAt(l).ModelUse()})
	}
	return out
}

// 白名单的上限
const maxAutonomyRules = 20

// ErrAutonomyInvalid 设置不合格（档位越界、白名单写错、3 档却没有白名单）
var ErrAutonomyInvalid = errors.New("设置不合格")

// ErrAnalysisNotConfigured 深度分析还没有分配模型：档位改不了（档位的「自动 / 手动」存在它的触发方式里）
var ErrAnalysisNotConfigured = errors.New("深度分析还没有分配模型")

// AutonomyRule 白名单的一条：这种改动、对这些类型的对象、在这些命名空间里（空 = 所有命名空间）可以不等批准
type AutonomyRule struct {
	Change      string   `json:"change"`      // 能放的只有 AutonomyChanges 里的几种
	TargetKinds []string `json:"targetKinds"` // Deployment / StatefulSet / DaemonSet（DaemonSet 不能 scale）
	Namespaces  []string `json:"namespaces"`  // 空 = 所有命名空间
}

// AutonomyChanges 允许进 3 档白名单（不经人批准就执行）的改动，只在这里定。
// 换镜像（镜像名由模型给出）、改资源（没有容量检查）一律要人批准；回到上一次的镜像（镜像取自对象的版本历史）可以；
// 抓协程剖析（只读：进程短暂停一下，函数名存 30 天）是可选项，默认不在白名单里
var AutonomyChanges = []string{ChangeRestart, ChangeScale, ChangeRollbackImage, ChangeCaptureProfile}

// AutonomyTarget 一种改动能对哪些对象类型做
type AutonomyTarget struct {
	Change      string   `json:"change"`
	TargetKinds []string `json:"targetKinds"`
}

// AutonomyTargetsNow 白名单里每种改动能选的对象类型（DaemonSet 不能 scale，回到上一次的镜像只对 Deployment）
func AutonomyTargetsNow() []AutonomyTarget {
	out := make([]AutonomyTarget, 0, len(AutonomyChanges))
	for _, c := range AutonomyChanges {
		out = append(out, AutonomyTarget{Change: c, TargetKinds: ChangeTargetKinds(c)})
	}
	return out
}

// Matches 这个改动在不在这条规则里；不在允许名单里的改动类型一律不算（库里旧的规则也不生效）
func (r AutonomyRule) Matches(c PlanChange) bool {
	if !contains(AutonomyChanges, r.Change) || r.Change != c.Kind || !contains(r.TargetKinds, c.Target.Kind) {
		return false
	}
	return len(r.Namespaces) == 0 || contains(r.Namespaces, c.Target.Namespace)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// AutonomyLimits 「限制」卡片上的几项（后端给，前端只显示）
type AutonomyLimits struct {
	MaxRounds          int `json:"maxRounds"`          // 一次调查最多几轮
	MaxToolsPerRound   int `json:"maxToolsPerRound"`   // 每轮最多查几处
	ToolTimeoutSeconds int `json:"toolTimeoutSeconds"` // 查一处最多等多久
	ChatMinLevel       int `json:"chatMinLevel"`       // 谁能提问：最低角色等级
	MaxTargetsPerRun   int `json:"maxTargetsPerRun"`   // 一次最多动几个对象（同一对象等观察期过了才能动下一个）
	WatchMinutes       int `json:"watchMinutes"`       // 改动后观察多久
	// ReinvestigateAfterSeconds / AutoInvestigationsPerDay 同一起事件复发时自动调查的节流（见 AutoReinvestigateAfterSeconds）
	ReinvestigateAfterSeconds int `json:"reinvestigateAfterSeconds"`
	AutoInvestigationsPerDay  int `json:"autoInvestigationsPerDay"`
	// MaxAutoInvestigations 自动深度调查同时最多几起，超出的排队（人点的不排队、不占名额）
	MaxAutoInvestigations int `json:"maxAutoInvestigations"`
}

// 同一起事件复发时自动调查的节流：一次自动调查 = 后台分析与它带出的深度分析；人点的重新调查不受限。
// 严重度比上次自动调查时高、或成员比上次多时照常查
const (
	AutoReinvestigateAfterSeconds = 6 * 3600 // 上次自动调查之后这么久内再复发，不自动重查
	AutoInvestigationsPerDay      = 3        // 同一起事件 24 小时内最多自动调查几次
)

// AutoAnalysisHoldSeconds 自动深度分析在事件开立后先等多久：到时风险已回落、累计异常够得上「很快自己恢复」
// （incident.QuickSelfRecovered，与复盘同一个口径）的不做深度分析，时间线记一条；没回落的照常做。
// 摘要不等；人点的深度分析、补充说明重新调查、提问都不受影响
const AutoAnalysisHoldSeconds = 2 * 60

// AIAutonomy 设置 · AI 的「AtlHyper 能做到哪一步」与「限制」
type AIAutonomy struct {
	Level int `json:"level"`
	// Levels 全部档位与各自怎么用模型（设置页按它列，说法按 modelUse 的码取）
	Levels []AutonomyLevelView `json:"levels"`
	// TriggerMode 深度分析现在的触发方式（manual / auto / schedule）；0 档就是手动
	TriggerMode string         `json:"triggerMode"`
	Allowlist   []AutonomyRule `json:"allowlist"`
	// LevelWhenManual / LevelWhenAuto 把深度分析的触发方式改成手动 / 自动（或定时）后档位是几：
	// 档位由触发方式与两个开关一起推出，在预算弹窗改触发方式时据此写明档位会不会变
	LevelWhenManual int `json:"levelWhenManual"`
	LevelWhenAuto   int `json:"levelWhenAuto"`
	// AllowedChanges 允许进白名单的改动（设置页的可选项；Allowlist 里不在其中的规则不生效）
	AllowedChanges []string `json:"allowedChanges"`
	// AllowedTargets 每种允许的改动能选哪些对象类型（设置页「对象类型」的可选项）
	AllowedTargets []AutonomyTarget `json:"allowedTargets"`
	// ProtectedNamespaces 一律不自动动手的命名空间（以 * 结尾的按前缀认）：白名单里写了也不生效
	ProtectedNamespaces ProtectedNamespaces `json:"protectedNamespaces"`
	Limits              AutonomyLimits      `json:"limits"`
	UpdatedAt           string              `json:"updatedAt"` // 没改过为空串
	UpdatedBy           string              `json:"updatedBy"`
}

// AutonomyUpdate 改档位与白名单
type AutonomyUpdate struct {
	Level     *int           `json:"level"`
	Allowlist []AutonomyRule `json:"allowlist"`
}

// Validate 档位 0–3；白名单每条的改动类型、对象类型、命名空间都要合法；3 档至少一条
func (u AutonomyUpdate) Validate() error {
	if u.Level == nil || *u.Level < AutonomyWatch || *u.Level > AutonomyAct {
		return fmt.Errorf("%w：level 要在 0–3 之间", ErrAutonomyInvalid)
	}
	if len(u.Allowlist) > maxAutonomyRules {
		return fmt.Errorf("%w：白名单最多 %d 条", ErrAutonomyInvalid, maxAutonomyRules)
	}
	for i, r := range u.Allowlist {
		if !contains(AutonomyChanges, r.Change) {
			return fmt.Errorf("%w：allowlist[%d].change %q 不允许不经批准执行（只允许 %v）", ErrAutonomyInvalid, i, r.Change, AutonomyChanges)
		}
		if len(r.TargetKinds) == 0 {
			return fmt.Errorf("%w：allowlist[%d].targetKinds 至少一个", ErrAutonomyInvalid, i)
		}
		allowed := ChangeTargetKinds(r.Change)
		for _, k := range r.TargetKinds {
			if !contains(allowed, k) {
				return fmt.Errorf("%w：allowlist[%d] 的对象类型 %q 不能做 %s", ErrAutonomyInvalid, i, k, r.Change)
			}
		}
		for _, ns := range r.Namespaces {
			if ns == "" || command.ValidateTarget(ns, "") != nil {
				return fmt.Errorf("%w：allowlist[%d] 的命名空间 %q 不合法", ErrAutonomyInvalid, i, ns)
			}
		}
	}
	if *u.Level == AutonomyAct && len(u.Allowlist) == 0 {
		return fmt.Errorf("%w：3 档要至少一条白名单", ErrAutonomyInvalid)
	}
	return nil
}
