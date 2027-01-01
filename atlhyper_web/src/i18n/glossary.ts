/**
 * 中英词表：界面上反复出现的词，英文只有一种叫法。写英文文案前先查这里；新词先加进来再用。
 * 与英文 README 的用词一致。
 *
 * 写法：短句、现在时、主动语态，先说结论；按钮用动词开头；标题用句子式大小写；引号撇号用 “ ” ’。
 * 单复数写「{n} {n|Pod|Pods}」（lib/format/template.ts）。
 * 时长：45 s、5 min、3h、1h 20m、2d 3h、7 days；一段时间窗里小时写全（last 24 hours）；时刻与日期照旧 12-04 09:30。
 * 计数后面没有名词时写「3×」。没有权限写「Seeing … needs {need}」。
 *
 * 核对在 glossary.test.ts：
 * - strict：中文那句里有这个词，英文那句就必须有这个译法（或 also 里的一种）
 * - avoid：英文文案里任何地方都不该出现的另一种叫法（写成小写，按整词比对）
 */
export interface GlossaryTerm {
  zh: string;
  en: string;
  /** 同样可以的写法（动词形、短写），只供 strict 核对 */
  also?: string[];
  /** 含有这个词、但说的是另一件事的更长的词，strict 核对时不算 */
  except?: string[];
  avoid?: string[];
  strict?: boolean;
  note?: string;
}

export const GLOSSARY: GlossaryTerm[] = [
  // ── 事件与故障链 ──
  { zh: "事件", en: "incident", note: "K8s 事件写 Kubernetes event（窄处 K8s event），两者不混" },
  { zh: "K8s 事件", en: "Kubernetes event", also: ["K8s event"], strict: true },
  { zh: "故障链", en: "fault chain", avoid: ["failure chain", "causal chain"], strict: true },
  { zh: "源头", en: "source", avoid: ["origin incident"], note: "故障链里最早出问题的一环；只按时间定，不等于原因" },
  { zh: "一环（链里的一个对象）", en: "link" },
  { zh: "受影响", en: "affected" },
  { zh: "被连带", en: "also affected", note: "过了门槛但自己没开事件的对象" },
  { zh: "主体 / 对象", en: "object" },
  { zh: "严重度", en: "severity", strict: true },
  { zh: "严重 / 高 / 中 / 低", en: "critical / high / medium / low" },
  { zh: "风险分", en: "risk score", also: ["score"], strict: true },
  { zh: "风险", en: "risk" },
  { zh: "进行中", en: "ongoing" },
  { zh: "平时", en: "usual", note: "和前几天同一时刻、变差之前比的那个数；不写 baseline / normal" },
  { zh: "比平时差、一直没好", en: "worse than usual", avoid: ["degraded"] },
  { zh: "已回落，确认中", en: "cleared, confirming", note: "指标回到平时，还没确认稳定" },
  { zh: "恢复观察（期）", en: "observation (period)", note: "确认恢复之后再盯的一段" },
  { zh: "复发", en: "recur / come back", avoid: ["relapse"] },
  { zh: "失联关闭", en: "closed, lost contact", note: "对象很久没有数据而关闭，不等于恢复" },
  { zh: "同一组", en: "same group" },
  { zh: "代表（那一起）", en: "lead incident", note: "一组里只调查的那一起" },
  { zh: "认领", en: "take", also: ["took", "taken", "claim", "owner"], note: "按钮 Take it；没人认领写 No owner" },
  { zh: "转交", en: "hand off", also: ["handed off"], avoid: ["handover"] },
  { zh: "放手", en: "release" },
  { zh: "处理人", en: "owner", avoid: ["assignee"], strict: true },
  { zh: "时间线", en: "timeline", avoid: ["time line"], strict: true },
  { zh: "计划内的中断", en: "planned downtime", also: ["planned"], avoid: ["planned outage", "expected outage"], strict: true },
  { zh: "维护时段", en: "maintenance window", avoid: ["maintenance period"], strict: true },
  { zh: "复盘", en: "postmortem", avoid: ["post-mortem", "retrospective"], strict: true },

  // ── 调查与方案 ──
  { zh: "调查", en: "investigation", also: ["investigate", "investigated", "investigating"] },
  { zh: "深度分析", en: "deep analysis", strict: true, avoid: ["in-depth analysis"] },
  { zh: "直接原因", en: "direct cause", avoid: ["immediate cause", "proximate cause"], strict: true },
  { zh: "根本原因", en: "root cause", also: ["direct cause or root"], strict: true },
  { zh: "把握", en: "confidence", also: ["confident"], avoid: ["certainty"], strict: true },
  { zh: "证实了 / 排除了 / 还不确定", en: "confirmed / ruled out / still uncertain" },
  { zh: "依据 / 证据", en: "evidence" },
  { zh: "建议", en: "suggestion", also: ["suggest"] },
  { zh: "方案", en: "plan", avoid: ["proposal"], strict: true },
  { zh: "批准", en: "approve", also: ["approval", "approved"], except: ["批准后动手"], strict: true },
  { zh: "撤回（方案）", en: "withdraw" },
  { zh: "改回（去）", en: "revert", note: "方案没达标时恢复原值；镜像回到上一版写 roll back" },
  { zh: "回到上一次的镜像", en: "roll back to the previous image" },
  { zh: "达标（方案）", en: "met the criteria" },
  { zh: "需要人看", en: "someone needs to look into it", avoid: ["a person needs"] },
  { zh: "只要方案", en: "keep plan, don’t run", note: "方案留着、不执行；状态写 Plan kept, not run" },
  { zh: "待核实", en: "needs checking" },
  { zh: "只看 / 调查 / 批准后动手 / 自己动手", en: "Watch / Investigate / Propose / Act" },
  { zh: "白名单", en: "allowlist", avoid: ["whitelist"], strict: true },
  { zh: "额度（AI）", en: "budget" },

  // ── 检测与通知 ──
  { zh: "告警条件", en: "alert condition", also: ["condition"], strict: true },
  { zh: "Station", en: "Station", note: "每个集群一个：接收并存放遥测、读 K8s、执行操作、向主控上报。v3 里叫 Agent，说旧版的写「Station 或 v3 的 Agent」" },
  { zh: "Agent", en: "Agent", note: "每台节点一个，只采本机数据；⛔ 不拿来说上报、执行操作的那个（守着：agent-wording.test.ts）" },
  { zh: "Station 失联", en: "Station offline", avoid: ["station lost", "agent lost", "agent offline"], strict: true },
  { zh: "自带检测", en: "built-in detector", also: ["detector"], strict: true },
  { zh: "平时（的范围）", en: "usual (range)", avoid: ["baseline"], note: "界面上不说 baseline" },
  { zh: "外部探测", en: "external probe", also: ["probe"], strict: true },
  { zh: "通知", en: "notification", also: ["notify"] },
  { zh: "静默", en: "silence" },
  { zh: "接收人", en: "receiver", also: ["recipient"], strict: true, note: "邮件里一个个的收件人写 recipient" },
  { zh: "分组等待 / 分组间隔 / 重复间隔", en: "group wait / group interval / repeat interval", note: "与 Alertmanager 的叫法相同" },

  // ── 信号 ──
  { zh: "链路", en: "trace", also: ["tracing"], strict: true },
  { zh: "日志", en: "log", also: ["logs", "logging"], strict: true },
  { zh: "指标", en: "metric", also: ["metrics"] },
  { zh: "错误率", en: "error rate", strict: true },
  { zh: "延迟", en: "latency", also: ["slow", "delay"] },
  { zh: "请求量", en: "request volume", also: ["requests"] },
  { zh: "网卡", en: "network interface", also: ["NIC"], avoid: ["network card"], note: "表头窄处写 NIC" },
  { zh: "网卡断过 / 断开", en: "disconnected / disconnect", note: "不写 drop：在网络里 drop 指丢包（platform.drops 说的才是丢包）" },
  { zh: "慢请求", en: "slow request", strict: true },
  { zh: "调用栈", en: "stack trace", avoid: ["stacktrace", "call stack"], strict: true },
  { zh: "剖析", en: "profile", also: ["profiling"], strict: true },
  { zh: "接入体检", en: "telemetry check", strict: true, note: "看一个服务按 OpenTelemetry 约定报了什么、缺什么" },
  { zh: "采集器", en: "collector", strict: true },
  { zh: "这一轮没采到", en: "not collected this round" },
  { zh: "数据旧了", en: "stale data", also: ["stale"], strict: true },
  { zh: "遥测", en: "telemetry", strict: true },
  { zh: "运行时", en: "runtime", strict: true },
  { zh: "堆内存", en: "heap", strict: true },
  { zh: "连接池", en: "connection pool", also: ["pool"], strict: true },

  // ── 集群 ──
  { zh: "集群底层", en: "cluster internals", note: "Pod 网络、磁盘、etcd、集群 DNS 这四项" },
  { zh: "节点", en: "node", strict: true },
  { zh: "工作负载", en: "workload", strict: true },
  { zh: "命名空间", en: "namespace", strict: true },
  { zh: "副本", en: "replica", also: ["replicas", "copy"] },
  { zh: "入口", en: "ingress", note: "K8s 的 Ingress；对外的域名写 public domain" },
  { zh: "镜像", en: "image", strict: true, except: ["镜像仓库"], note: "镜像仓库写 registry" },
  { zh: "上限 / 申请（CPU、内存）", en: "limit / request" },
  { zh: "内存超限被终止", en: "OOM killed" },
  { zh: "封锁（节点）", en: "cordon" },
  { zh: "驱逐", en: "evict" },
  { zh: "发布", en: "release", also: ["rollout", "released", "deploy", "publish"], note: "K8s 滚动更新的过程写 rollout" },
  { zh: "发布卡住", en: "stuck rollout", note: "一次发布过了期限还没完成" },
  { zh: "变更", en: "change", strict: true },
  { zh: "提交（代码）", en: "commit" },
  { zh: "代码来源", en: "code source", strict: true },
  { zh: "容量", en: "capacity" },
  { zh: "错误预算", en: "error budget", strict: true },
  { zh: "还能错多少", en: "error budget left", also: ["error budget"], strict: true, note: "SLO 页的中文叫法；英文、日文用各自习惯的说法" },
  { zh: "目标窗口", en: "SLO window", also: ["window"], avoid: ["target window"], strict: true },
  { zh: "对外入口 / 对外的域名", en: "public domain" },
  { zh: "从外面打不开", en: "won’t open from outside" },
  { zh: "存储卷", en: "volume", strict: true },
  { zh: "申领（PVC）", en: "claim" },
  { zh: "就绪", en: "ready", note: "就绪检查写 readiness probe" },

  // ── 人与界面 ──
  { zh: "总览", en: "overview" },
  { zh: "登录", en: "sign in", avoid: ["log in", "login", "log out", "logout"], note: "名词 sign-in，退出 sign out" },
  { zh: "访客 / 成员 / 查看者 / 运维 / 管理员", en: "guest / member / viewer / operator / admin" },
  { zh: "权限", en: "access / permission", note: "人能看什么写 access；Station 在 K8s 里的权限写 permission" },
  { zh: "令牌", en: "token" },
  { zh: "签发 / 轮换 / 吊销（令牌）", en: "issue / rotate / revoke" },
  { zh: "登记（集群、代码来源）", en: "register" },
  { zh: "档位（AtlHyper 能做到哪一步）", en: "how far AtlHyper may go", note: "一档写 level" },
  { zh: "用途（模型给谁用）", en: "role" },
  { zh: "审计", en: "audit log" },
];

/** 英文文案里的固定写法：Pod、Station、Agent、Master 是专名，大写；美式拼写 */
export const SPELLING_AVOID = ["cancelled", "colour", "behaviour", "recognised", "analyse", "pod", "pods", "station", "agent", "master", "please", "e.g", "via the", "(s)"];
