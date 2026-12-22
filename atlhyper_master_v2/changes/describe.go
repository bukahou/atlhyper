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
	"hpaReverts":       "归 HPA {hpa} 管，会被改回",
	KindConfigChanged:  "内容改了",
	KindCronJobStarted: "起了一个 Job：{job}",
	KindJobFinished:    "跑完了",
	KindNodeCordoned:   "节点被封锁，不再接新的 Pod",
	KindNodeUncordoned: "节点解除封锁",
	KindNodeRebooted:   "节点重启",
	"kernelChanged":    "内核 {from} → {to}",
	"kernelSame":       "内核没变（{version}）",
	KindNodeNICDown:    "节点的网卡断开过",
	"nicDrops":         "{nic} 断了 {times} 次",
	"nicDropsSpan":     "{nic} 在 {span}里断了 {times} 次",
	"nicDropLoose":     "{nic} 断了 {times} 次：之后 {span}采不到它，断开的时刻在这一段里",
	"nicStillDown":     "记下时还没连回来",
	KindCommand:        "AtlHyper 下发的操作：{action}",
	KindPlanExecuted:   "方案执行：{change}",
	KindPlanRolledBack: "方案没达标，已改回：{change}",
	KindSettingChanged: "{op}了{setting}",
	// Pod 镜像就地改动：改了 / 换回了模板写的 / 主控启动时只知道与模板不一致（没见过之前的镜像）
	KindPodImageChanged: "Pod 的镜像被就地改动",
	"podImageRestored":  "Pod 的镜像被就地换回了模板写的",
	"podImageMismatch":  "Pod 的镜像与模板不一致",
	"podImageNow":       "{container} 现在是 {to}",
	"podImageTemplate":  "模板写的是 {template}",
	"conditionName":     "条件：{name}",
	"settingField":      "{key}：{from} → {to}",
	"settingFieldNew":   "{key}：{to}（更早的值没有记录）",
	"originLabel":       "来源：{origin}",
	"originBy":          "{origin}（{actor} 操作）",
	"originClient":      "{origin}（{client}）",
	"originClients":     "{origin}（改过它的客户端：{clients}）",
	"argoAuto":          "Argo CD 自动同步 {app}",
	"argoManual":        "Argo CD 手动同步 {app}",
	"argoRevision":      "{sync}（提交 {revision}）",
}

// partText 发布时 Pod 模板里还改了哪一类
var partText = map[string]string{
	PartProbes:         "改了健康检查（探针）",
	PartVolumes:        "改了卷或挂载",
	PartCommand:        "改了启动命令或参数",
	PartPorts:          "改了容器端口",
	PartEnvFrom:        "改了整份引用的 ConfigMap / Secret",
	PartScheduling:     "改了调度设置（节点选择、容忍、亲和等）",
	PartServiceAccount: "改了服务账号或拉镜像的凭据",
	PartPodMetadata:    "改了 Pod 模板的标签或注解",
	PartContainers:     "增减了容器或改了拉镜像策略",
}

// originText 谁做的（指令、方案、设置的修改本身就是 AtlHyper 做的，不另写来源）
var originText = map[string]string{
	OriginAtlHyper: "AtlHyper 下发",
	OriginArgoCD:   "Argo CD 同步",
	OriginRestart:  "滚动重启",
	OriginHPA:      "HPA 自动伸缩",
	OriginManual:   "手动",
	OriginSchedule: "定时任务",
	OriginUnknown:  "认不出是谁改的",
}

// settingText 哪一类设置；settingOpText 改的是什么
var settingText = map[string]string{
	"probe": "外部探测的配置", "slo_target": "SLO 目标", "alert_condition": "告警条件", "detector": "自带检测", "ai_autonomy": "AI 能做到哪一步（档位）",
}

var settingOpText = map[string]string{
	"create": "新建", "update": "修改", "delete": "删除", "enable": "启用", "disable": "停用",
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
	command.StatusUnknown: "结果未知",
	command.StatusRevoked: "已撤回",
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
	Images           []imageChange        `json:"images"`
	ResourcesChanged bool                 `json:"resourcesChanged"`
	EnvChanged       bool                 `json:"envChanged"`
	Restarted        bool                 `json:"restarted"`
	EnvCount         *intChange           `json:"envCount"`
	Replicas         *intChange           `json:"replicas"`
	ScaledBy         string               `json:"scaledBy"`
	HPA              string               `json:"hpa"`
	Job              string               `json:"job"`
	Result           string               `json:"result"`
	DurationSeconds  *int64               `json:"durationSeconds"`
	Action           string               `json:"action"`
	Status           string               `json:"status"`
	Change           string               `json:"change"`
	Parts            []string             `json:"parts"`
	Client           string               `json:"client"`
	Clients          []string             `json:"clients"`
	ArgoApp          string               `json:"argoApp"`
	ArgoRevision     string               `json:"argoRevision"`
	ArgoAutomated    *bool                `json:"argoAutomated"`
	Setting          string               `json:"setting"`
	Op               string               `json:"op"`
	ConditionName    string               `json:"conditionName"`
	Fields           []model.SettingField `json:"fields"`
	Kernel           *kernelChange        `json:"kernel"`
	KernelVersion    string               `json:"kernelVersion"`
	// 网卡断开（node_nic_down）：哪块网卡、断了几次、前后隔多久、隔得久是不是因为这一段采不到它、记下时连回来没有
	NIC         string `json:"nic"`
	Times       int64  `json:"times"`
	SpanSeconds *int64 `json:"spanSeconds"`
	Loose       bool   `json:"loose"`
	Down        bool   `json:"down"`
	// Pod 镜像就地改动（pod_image_changed）：一个容器的前后镜像与模板；from 为空 = 只知道与模板不一致
	Container string `json:"container"`
	From      string `json:"from"`
	To        string `json:"to"`
	Template  string `json:"template"`
	Restored  bool   `json:"restored"`
}

// kernelChange 节点重启前后的内核版本
type kernelChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Describe 一条变更 → 标题与补充（与变更列表的粗体那行、补充那几行相同），来源是最后一行。
// 详情解析不了时按空的详情写（发布写「改的是其它设置」），与变更列表对不认识的详情的写法一致
func Describe(item model.ChangeItem) (title string, sub []string) {
	kind := item.Kind
	var d describedDetail
	if err := json.Unmarshal(item.Detail, &d); err != nil {
		d = describedDetail{}
	}
	title, sub = describeWhat(kind, d)
	if o := describeOrigin(kind, item.Origin, item.Actor, d); o != "" {
		sub = append(sub, o)
	}
	return title, sub
}

// describeOrigin 来源那一行；指令、方案、设置的修改与没有来源的（含作业认不出谁起的 none）不写
func describeOrigin(kind, origin, actor string, d describedDetail) string {
	switch kind {
	case KindCommand, KindPlanExecuted, KindPlanRolledBack, KindSettingChanged:
		return ""
	}
	if origin == "" || origin == OriginNone {
		return ""
	}
	text := textOr(originText, origin)
	switch {
	case origin == OriginArgoCD && d.ArgoApp != "":
		if d.ArgoAutomated != nil && *d.ArgoAutomated {
			text = fill(phrases["argoAuto"], "app", d.ArgoApp)
		} else if d.ArgoAutomated != nil {
			text = fill(phrases["argoManual"], "app", d.ArgoApp)
		}
		if d.ArgoRevision != "" {
			text = fill(phrases["argoRevision"], "sync", text, "revision", d.ArgoRevision)
		}
	case d.Client != "":
		text = fill(phrases["originClient"], "origin", text, "client", d.Client)
	case len(d.Clients) > 0:
		text = fill(phrases["originClients"], "origin", text, "clients", strings.Join(d.Clients, "、"))
	}
	if actor != "" {
		text = fill(phrases["originBy"], "origin", text, "actor", actor)
	}
	return fill(phrases["originLabel"], "origin", text)
}

// describeWhat 改了什么（标题与补充）
func describeWhat(kind string, d describedDetail) (title string, sub []string) {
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
		for _, p := range d.Parts {
			sub = append(sub, textOr(partText, p))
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
	case KindNodeRebooted:
		title = phrases[KindNodeRebooted]
		switch {
		case d.Kernel != nil:
			sub = append(sub, fill(phrases["kernelChanged"], "from", d.Kernel.From, "to", d.Kernel.To))
		case d.KernelVersion != "":
			sub = append(sub, fill(phrases["kernelSame"], "version", d.KernelVersion))
		}
	case KindNodeNICDown:
		title, sub = phrases[KindNodeNICDown], describeNICDrop(d)
	case KindCommand:
		title = fill(phrases[KindCommand], "action", textOr(commandActionText, d.Action))
		if d.Status != "" {
			sub = append(sub, textOr(commandStatusText, d.Status))
		}
	case KindSettingChanged:
		title = fill(phrases[KindSettingChanged], "op", textOr(settingOpText, d.Op), "setting", textOr(settingText, d.Setting))
		if d.ConditionName != "" {
			sub = append(sub, fill(phrases["conditionName"], "name", d.ConditionName))
		}
		for _, f := range d.Fields {
			if f.From == nil {
				sub = append(sub, fill(phrases["settingFieldNew"], "key", f.Key, "to", f.To))
			} else {
				sub = append(sub, fill(phrases["settingField"], "key", f.Key, "from", *f.From, "to", f.To))
			}
		}
	case KindPodImageChanged:
		switch {
		case d.From == "":
			title = phrases["podImageMismatch"]
			sub = append(sub, fill(phrases["podImageNow"], "container", d.Container, "to", d.To))
		case d.Restored:
			title = phrases["podImageRestored"]
			sub = append(sub, fill(phrases["image"], "container", d.Container, "from", d.From, "to", d.To))
		default:
			title = phrases[KindPodImageChanged]
			sub = append(sub, fill(phrases["image"], "container", d.Container, "from", d.From, "to", d.To))
		}
		if d.Template != "" && !d.Restored {
			sub = append(sub, fill(phrases["podImageTemplate"], "template", d.Template))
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

// scalePhrase 副本数变了的标题：HPA 调的写明；其余不在标题里说是谁（谁做的在来源那一行）
func scalePhrase(by string) string {
	if by == ScaledByHPA {
		return "scaleHpa"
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
