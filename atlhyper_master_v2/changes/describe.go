package changes

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

// 一条变更写成话（给模型读）。说法与变更列表（前端 ui-resources-zh.ts 的 change 一节）一字不差、拼法相同，
// 由 describe_test.go 逐条核对；键名与那一节相同。
// 种类代码与详情里的字段名（resourcesChanged、restarted……）是内部标记，给出去会被原样写进调查与复盘的正文

// phrases 种类的标题与发布的各项补充（{xxx} 是要填的值）
var phrases = map[string]string{
	KindRollout:        "发布",
	"image":            "{container} 的镜像从 {from} 换成 {to}",
	"resources":        "改了资源申请或上限",
	"env":              "环境变量从 {from} 个变成 {to} 个",
	"envChanged":       "改了环境变量（个数没变）",
	"restarted":        "滚动重启",
	"otherSettings":    "镜像没变，改的是 Pod 模板里的其它设置（如注解、探针、挂载）",
	KindScale:          "副本数从 {from} 调到 {to}",
	"scaleHpa":         "HPA 自动把副本数从 {from} 调到 {to}",
	"scaleManual":      "手动把副本数从 {from} 调到 {to}",
	"hpaReverts":       "归 HPA {hpa} 管，会被改回",
	KindConfigChanged:  "内容改了",
	KindCronJobStarted: "起了一个 Job：{job}",
	KindJobFinished:    "跑完了",
	KindNodeCordoned:   "节点被封锁，不再接新的 Pod",
	KindNodeUncordoned: "节点解除封锁",
	KindCommand:        "AtlHyper 下发的操作：{action}",
	KindPlanExecuted:   "方案执行：{change}",
	KindPlanRolledBack: "方案没达标，已改回：{change}",
}

// jobResultText Job 的结果
var jobResultText = map[string]string{"succeeded": "成功", "failed": "失败"}

// commandStatusText 写指令的状态
var commandStatusText = map[string]string{
	command.StatusPending: "等待执行",
	command.StatusRunning: "执行中",
	command.StatusSuccess: "成功",
	command.StatusFailed:  "失败",
	command.StatusTimeout: "超时",
}

// commandActionText 写指令的动作
var commandActionText = map[string]string{
	command.ActionScale:        "调副本数",
	command.ActionRestart:      "滚动重启",
	command.ActionUpdateImage:  "换镜像",
	command.ActionSetResources: "改 CPU / 内存",
	command.ActionDelete:       "删除",
	command.ActionCordon:       "封锁节点",
	command.ActionUncordon:     "解封节点",
}

// durationText Job 用了多久
var durationText = map[string]string{"durationS": "{n} 秒", "durationM": "{n} 分钟", "durationH": "{n} 小时"}

// noneText 没有值
const noneText = "—"

// describedDetail 详情里写成话要用到的项（各种类的字段见 detect.go、规格的 ChangeDetail）
type describedDetail struct {
	Images           []imageChange `json:"images"`
	ResourcesChanged bool          `json:"resourcesChanged"`
	EnvChanged       bool          `json:"envChanged"`
	Restarted        bool          `json:"restarted"`
	EnvCount         *intChange    `json:"envCount"`
	Replicas         *intChange    `json:"replicas"`
	ScaledBy         string        `json:"scaledBy"`
	HPA              string        `json:"hpa"`
	Job              string        `json:"job"`
	Result           string        `json:"result"`
	DurationSeconds  *int64        `json:"durationSeconds"`
	Action           string        `json:"action"`
	Status           string        `json:"status"`
	Change           string        `json:"change"`
}

// Describe 一条变更 → 标题与补充（与变更列表的粗体那行、补充那几行相同）。
// 详情解析不了时按空的详情写（发布写「改的是其它设置」），与变更列表对不认识的详情的写法一致
func Describe(kind string, detail json.RawMessage) (title string, sub []string) {
	var d describedDetail
	if err := json.Unmarshal(detail, &d); err != nil {
		d = describedDetail{}
	}
	switch kind {
	case KindRollout:
		title = phrases[KindRollout]
		if d.Restarted {
			sub = append(sub, phrases["restarted"])
		}
		for _, img := range d.Images {
			sub = append(sub, fill(phrases["image"], "container", img.Container, "from", img.From, "to", img.To))
		}
		if d.ResourcesChanged {
			sub = append(sub, phrases["resources"])
		}
		if d.EnvCount != nil {
			sub = append(sub, fill(phrases["env"], "from", itoa(d.EnvCount.From), "to", itoa(d.EnvCount.To)))
		}
		if d.EnvChanged {
			sub = append(sub, phrases["envChanged"])
		}
		if len(sub) == 0 {
			sub = append(sub, phrases["otherSettings"])
		}
	case KindScale:
		title = phrases[KindRollout]
		if d.Replicas != nil {
			title = fill(phrases[scalePhrase(d.ScaledBy)], "from", itoa(d.Replicas.From), "to", itoa(d.Replicas.To))
		}
		if d.ScaledBy == ScaledByManual && d.HPA != "" {
			sub = append(sub, fill(phrases["hpaReverts"], "hpa", d.HPA))
		}
	case KindJobFinished:
		title = phrases[KindJobFinished]
		if d.Result != "" {
			sub = append(sub, textOr(jobResultText, d.Result)+" · "+jobDuration(d.DurationSeconds))
		}
	case KindCronJobStarted:
		title = fill(phrases[KindCronJobStarted], "job", d.Job)
	case KindCommand:
		title = fill(phrases[KindCommand], "action", textOr(commandActionText, d.Action))
		if d.Status != "" {
			sub = append(sub, textOr(commandStatusText, d.Status))
		}
	case KindPlanExecuted, KindPlanRolledBack:
		change := ""
		if d.Change != "" {
			change = model.PlanChangeLabel(d.Change)
		}
		title = fill(phrases[kind], "change", change)
	default:
		title = textOr(phrases, kind)
	}
	return title, sub
}

// scalePhrase 副本数变了的标题：HPA 调的、手动调的，说不准（旧记录、那一轮没采到 HPA）时不说是谁
func scalePhrase(by string) string {
	switch by {
	case ScaledByHPA:
		return "scaleHpa"
	case ScaledByManual:
		return "scaleManual"
	}
	return KindScale
}

// jobDuration 秒数 → 「45 秒 / 3 分钟 / 2 小时」；没有时写「—」
func jobDuration(seconds *int64) string {
	if seconds == nil {
		return noneText
	}
	sec := *seconds
	switch {
	case sec < 120:
		return fill(durationText["durationS"], "n", itoa(sec))
	case sec < 7200:
		return fill(durationText["durationM"], "n", itoa(int64(math.Round(float64(sec)/60))))
	default:
		return fill(durationText["durationH"], "n", itoa(int64(math.Round(float64(sec)/3600))))
	}
}

// fill 把 {名字} 换成值；pairs 是 名字, 值, 名字, 值……
func fill(template string, pairs ...string) string {
	replacements := make([]string, 0, len(pairs))
	for i := 0; i+1 < len(pairs); i += 2 {
		replacements = append(replacements, "{"+pairs[i]+"}", pairs[i+1])
	}
	return strings.NewReplacer(replacements...).Replace(template)
}

// textOr 登记过的说法；没登记的原样
func textOr(texts map[string]string, key string) string {
	if t, ok := texts[key]; ok {
		return t
	}
	return key
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
