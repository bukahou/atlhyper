package wording

// Copy 一种语言的全部文案。三种语言各一份（zh.go / ja.go / en.go），同样的键、同样的占位（copy_test.go 核对）。
// 带占位的是模板，用 Fill 填
type Copy struct {
	Language Language

	Words            Words
	Summary          SummaryCopy
	Titles           TitleCopy
	Message          MessageCopy
	Notice           NoticeCopy
	Memory           MemoryCopy
	NoPods           NoPodsCopy
	Clock            ClockCopy
	NodeAgent        NodeAgentCopy
	Machine          MachineCopy
	Script           ScriptCopy
	MachineContainer MachineContainerCopy // 外面的机器上的容器停了
	Disk             DiskCopy             // 一块盘快满了
	Middleware       MiddlewareCopy       // 一套数据库、缓存出了问题
	Hardware         HardwareCopy         // 一台机器的盘或内存要坏了
	Timed            TimedCopy            // 写得出多久、什么时候的几句（timed.go）
	Now              NowCopy
	OneCause         OneCauseCopy
}

// Words 反复出现的叫法：代码值 → 说法
type Words struct {
	EntityTypes       map[string]string // 对象类型
	Signals           map[string]string // 证据信号类型
	ContainerReasons  map[string]string // 容器 / Pod 的原因
	JobFailureReasons map[string]string
	NodeDownReasons   map[string]string
	PlatformReasons   map[string]string // 集群底层各项
	RolloutReasons    map[string]string // 发布卡住时停在哪一步
	UsualReasons      map[string]string // 持续变差
	OtherReason       string            // 没登记的原因码
	WithReason        string            // {problem} {reason}
	Severities        map[string]string
	PlanChanges       map[string]string // 方案的改动类型
	PlanChangeOther   string
	PlanExecutions    map[string]string // 一条指令执行没有
	PlanTakenOver     map[string]string // 对象被谁接管了：{by} {when}
	PlanTakenOverWhen string            // {at}
	PlanTakenOverElse string
	AfterRollback     map[string]string // 改回去之后那一步的结论
	AfterRollbackWhy  map[string]string // 改回后没法判的原因
	AfterRollbackElse string
	AfterRollbackNo   string            // {why}
	OverdueCause      map[string]string // 原来算哪一种计划内：{label}
	OverdueReasons    map[string]string // 为什么转成正常故障：{cause}
	ConditionValues   map[string]string // 按单位写一个值：{v}
	ListSeparator     string
	ClauseSeparator   string
}

// SummaryCopy 一条告警的那一句：发生了什么
type SummaryCopy struct {
	Joined string // {first} {rest}：先写什么问题，再接一句

	Recurred    string // {what}
	Flapping    string // {n} {what}
	Reoccurring string // {n} {rest}

	// 比平时差：现在多少、平时多少、已经多久
	WorseNow      map[string]string // 按单位写现在的数：{v}
	WorseAmount   map[string]string // 按单位写平时的数：{v}
	WorseItem     map[string]string // 是哪一项（还没读到现在的数时）
	WorseOnly     string            // {item}
	WorseThan     string            // {now} {usual}
	WorseHighest  string            // {days} {v}
	WorseLowest   string            // {days} {v}
	WorseEarlier  string            // {v}
	WorseSep      string
	WorseAccepted string // {v}：平时说的是人认下的水平
	AsOfThen      string // {what} {at}：隔了一阵子才说的，里面的数是那时候的

	// 内存撑满
	MemoryKillAtLimit string // {container} {limit} {at} {pods} {now}
	MemoryKillNoLimit string // {container} {at} {pods} {now}
	MemoryKillPods    string // {n}
	MemoryKillBack    string
	MemoryKillNotBack string
	MemoryKillQuiet   string

	// 发布卡住
	RolloutStuck         string // {span} {serving} {why}
	RolloutProblem       string // {problem} {rest}
	RolloutOldServing    string
	RolloutNoneServing   string
	RolloutSomeServing   string // {available} {desired}
	RolloutContainerStop string // {container} {why}
	SpanMinutes          string // {n}
	SpanHours            string
	SpanDays             string

	// 计划内的中断转成正常故障
	OverdueWhy      string // {sentence}：给模型的时间线
	OverdueThenWhat string // {overdue} {what}

	// 告警条件与自带检测
	ConditionCrossed   string // {name} {value} {line}
	ConditionAbove     string // {threshold}
	ConditionBelow     string // {threshold}
	ConditionFor       string // {n} 分钟，接在 ConditionCrossed 后面
	ConditionCleared   string // {name} {span}
	CertExpiring       string // {host} {n}
	CertRenewed        string // {host}
	ProbeFailing       string // {host} {n}
	ProbeCertExpired   string // 打不开的原因：证书过期
	ProbeOpensAgain    string // {host} {span}
	SubjectGone        string
	NextIncidentOpened string
	ClosedQuietly      string
	ClosedLostContact  string
	NewUsual           string // {who} {at} {levels}

	AgentOffline         string
	AgentBack            string
	TelemetryNoData      string
	TelemetryQueryFailed string
	TelemetryBack        string

	// 一组合成的那一条
	GroupPlatform  string // {targets}
	GroupNode      string // {targets}
	GroupRelease   string // {targets}
	GroupReplicas  string // {targets}
	GroupSameTime  string // {targets}
	GroupRecovered string // {span}
	// GroupRecoveredSome 这一片都好了，归在它下面的还有没好的：{span}（里面接着写还没好的是谁）
	GroupRecoveredSome string
	GroupMoved         string
}

// TitleCopy 告警的标题
type TitleCopy struct {
	Risk             string // {object}
	Problem          string // {object} {problem}
	Condition        string // {object} {condition}
	AgentOffline     string
	TelemetryGap     string
	ProbeUnreachable string // {host}
	CertExpiring     string // {host}
	K8sEvent         string // {kind} {resource} {reason}
	GroupPlatform    string // {node} {problem} {n}
	GroupNode        string // {node} {problem} {n}
	GroupRelease     string // {app} {revision} {n}
	GroupReplicas    string // {problem} {n}
	GroupUnreachable string // {n}
	GroupCert        string // {n}
	GroupCondition   string // {condition} {n}
}

// MessageCopy 一条消息的外形：标题行、逐行的名字、链接、时长
type MessageCopy struct {
	GroupTitle     string // {cluster} {first} {n}：几件合成一条的，写第一件的事与另有几件
	RecoveredTitle string // {cluster} {first} {n}：几件都是恢复的
	Recovered      string // 恢复的那一条开头写它，不写严重度
	// LinkedRoot 接在一句话后面：这一起归在哪个还没通知过的源头下 {root}
	LinkedRoot string
	Kinds      map[string]string
	Labels     Labels
	Omitted    string // {n}
	LinkLabel  string // 邮件里链接前面的名字
	LinkText   string // Slack 里链接的字

	UnderMinute string
	Day         string // {n}：只有这一段时
	Hour        string
	Minute      string
	DayThen     string // {n}：后面还有一段时，与接在后面的写法
	HourThen    string
	MinuteThen  string

	Impacted      string // {n} {list}
	Affected      string // {n} {list}：没有受影响的事件时
	AlsoAffected  string // {n} {list}：接在受影响的后面
	Outcomes      map[string]string
	ListMore      string // 列不完时接在后面
	TelemetryGap  string // 监控数据断着的时候哪些看不到、哪些照常
	TelemetryLook map[string]string
	ProbeErrors   map[string]string
	StatusCode    string // {code}

	TestSubject string
	TestBody    string // {receiver} {time}
}

// Labels 消息里逐行字段的名字
type Labels struct {
	Kind, Subject, RootCause, More, UsualFrom, Duration, Recurrence, Occurrences24h, Reoccurrences         string
	LastHeartbeat, TelemetryBlind, TelemetryLook, EventReason, EventCount, ProbeFailures, ProbeError       string
	CertDaysLeft, CertNotAfter, GroupTargets, StartedAt, Impact, ImpactOutcome, Note, Plan, PlanTarget, At string
	PlanDoes, PlanWhere, PlanFor, PlanUntil                                                                string // 在等人的方案：要改什么、去哪改（批准了也不会执行的）、为了哪件事、多久作废
}

// NoticeCopy 说明（认领、转交、放手、方案的结果）的一句话
type NoticeCopy struct {
	Kinds map[string]string

	PlanRef       string // {title}
	PlanRefChange string // {title} {change}
	TakenOver     string // {text}
	// RepositoryChanged 接在说明后面：换镜像时镜像仓库也变了 {from} {to}
	RepositoryChanged string
	Execution         string // {text}：接在后面，改动的那条指令
	Rollback          string // {text}：接在后面，改回去的那条指令

	Claimed   string // {actor}
	HandedOff string // {actor} {to}
	Released  string // {actor}

	Waiting PlanWaitingCopy // 有方案在等人批准，或要人去别处改

	PlanAuto            string            // {plan}
	PlanAutoCapture     string            // {plan}
	PlanCaptured        string            // {plan}
	PlanSucceeded       string            // {plan} {execution}
	PlanFailed          map[string]string // 按结果代码：{plan} {takenOver}
	PlanFailedElse      string            // {plan}
	PlanRolledBack      string            // {plan} {execution}
	PlanRollbackFailed  string            // {plan}
	PlanRollbackOutcome string            // {plan} {after}
}
