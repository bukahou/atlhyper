package model

// EnvironmentCheck 环境体检：认出了这个集群是什么样，每一样数据到没到、没到的为什么、怎么开、缺了影响什么。
// 判断全在后端：四类各是什么、一句话的代码与参数、能复制的命令；页面照着画
type EnvironmentCheck struct {
	ClusterID string `json:"clusterId"`
	// CheckedAt 按哪一刻收到的快照判的（RFC 3339，UTC）；还没有快照为 null
	CheckedAt *string  `json:"checkedAt"`
	Summary   Phrase   `json:"summary"` // 最上面那一句
	Tags      []Phrase `json:"tags"`    // 认出了什么：版本、几台机器、入口、网格……
	// Todo 要你做的：数据没收到，有一步可以做；Attention 要留意的
	Todo      []EnvironmentItem `json:"todo"`
	Attention []EnvironmentItem `json:"attention"`
	Fine      []EnvironmentRow  `json:"fine"`   // 都正常
	Absent    []EnvironmentRow  `json:"absent"` // 这个环境里本来就没有
	// Unknown 现在还说不出来的（刚装好、没读到）：不算正常，也不算没有
	Unknown []EnvironmentRow `json:"unknown"`
}

// EnvironmentItem 要做的、要留意的一样
type EnvironmentItem struct {
	Key string `json:"key"` // EnvironmentKeys：是什么
	// About 名字里用到的：{count} 几个、{services} 哪几个服务；没有的为空对象
	About map[string]any `json:"about"`
	Tag   Phrase         `json:"tag"`  // 没收到、没有开、采样 10%……
	Tone  Tone           `json:"tone"` // warn 要看一眼；unknown 只是说一声（灰色）
	Why   Phrase         `json:"why"`  // 为什么
	// How 怎么开；没有能做的为 null
	How *EnvironmentHow `json:"how"`
	// Missing 缺了影响什么；不缺数据的为 null
	Missing *Phrase `json:"missing"`
}

// EnvironmentHow 怎么开：能复制的一行、一个链接、或要人确认的几个域名
type EnvironmentHow struct {
	Kind string `json:"kind"` // EnvironmentHow*
	// Code 能复制的一行；没有为空串
	Code string `json:"code"`
	// Link 说明在哪里（EnvironmentLink*，页面按语言换成地址）；没有为空串
	Link string `json:"link"`
	// Hosts 等人确认「从外面打得开」的域名（kind = confirm_outside）
	Hosts []string `json:"hosts"`
}

const (
	EnvironmentHowCommand  = "command"         // 在终端里跑
	EnvironmentHowSetting  = "setting"         // 不是用 Helm 直接装的：改安装用的值，再照原来的办法更新
	EnvironmentHowArgument = "argument"        // 直接应用清单装的入口：给它的启动参数加上这一个，再声明指标端口
	EnvironmentHowEnvVar   = "env"             // 写进应用的环境变量
	EnvironmentHowLink     = "link"            // 只有说明
	EnvironmentHowConfirm  = "confirm_outside" // 等人从外面打开试一次

	EnvironmentLinkConnectApps   = "connect_apps"
	EnvironmentLinkContainerLogs = "container_logs"
	EnvironmentLinkIngress       = "ingress"
	EnvironmentLinkMetricsServer = "metrics_server"
	EnvironmentLinkUpgrade       = "upgrade"
	EnvironmentLinkTrouble       = "troubleshooting"
)

// EnvironmentRow 都正常、本来就没有、还说不出来的一样：是什么、一句话
type EnvironmentRow struct {
	Key  string `json:"key"`
	Text Phrase `json:"text"`
}

// EnvironmentCluster 设置 · 集群里的一格：几样要做、几件要留意
type EnvironmentCluster struct {
	ClusterID string `json:"clusterId"`
	Todo      int    `json:"todo"`
	Attention int    `json:"attention"`
	Text      Phrase `json:"text"`
}

// EnvironmentBrief 别的页面用：总览最上面那一条，与 SLO、日志、服务三页空着时的原因
type EnvironmentBrief struct {
	// Notice 要你做的里面，这个人还没说「先不管」的；没有为 null（那一条不出现）
	Notice *EnvironmentNotice `json:"notice"`
	// Reasons 哪一页为什么没有数据：键是 EnvironmentPage*；有数据的不在里面
	Reasons map[string]EnvironmentReason `json:"reasons"`
}

// EnvironmentNotice 总览最上面那一条
type EnvironmentNotice struct {
	Items []string `json:"items"` // EnvironmentKeys
	// CanDismiss 登录了才能「先不管」：记在账号上
	CanDismiss bool `json:"canDismiss"`
}

// EnvironmentReason 一页空着的原因；Steps = 体检页上有怎么开
type EnvironmentReason struct {
	Text  Phrase `json:"text"`
	Steps bool   `json:"steps"`
}

const (
	EnvironmentPageSLO      = "slo"
	EnvironmentPageLogs     = "logs"
	EnvironmentPageServices = "services"
)

// EnvironmentDismissInput PUT /api/v2/environment/dismissed 的请求体：这几样先不管
type EnvironmentDismissInput struct {
	ClusterID string   `json:"clusterId"`
	Items     []string `json:"items"`
}
