/**
 * 事件详情页改版新增的响应字段（GET /api/v2/aiops/incidents/{id}）
 *
 * 后端只给结构化的码与数值；一句话结论、信号名称、状态名都由前端按 i18n 渲染。
 * 风险一律 0–100 整数；时间一律 UTC（RFC 3339），前端按浏览器时区显示。
 */
import type { components } from "@/types/api.gen";

type Schemas = components["schemas"];

/** 信号类型：由基线 / 风险模块的指标名归类（契约「信号类型」表） */
export type IncidentSignal =
  | "container_crash"
  | "workload_unavailable"
  | "k8s_event"
  | "restarts"
  | "not_ready"
  | "resource"
  | "node_pressure"
  | "apm_errors"
  | "apm_latency"
  | "log_errors"
  | "log_warnings" // 警告日志比平时多：不是报错，和错误日志分开列
  /** 用户设的告警条件过线；reason 为指标键（如 pod.memory_limit_pct） */
  | "alert_condition"
  /** 服务自己上报的运行时异常（协程、堆、连接池占满） */
  | "runtime"
  | "request_drop" // 请求比平时少很多；reason 见语言文件 usualReasons
  | "request_volume" // 每秒请求数和平时不一样
  /** Job 判定失败；reason 为 K8s 的失败原因（BackoffLimitExceeded、DeadlineExceeded …） */
  | "job_failed"
  | "rollout_stuck" // 一次发布过了期限还没完成；reason 见语言文件 rolloutReasons
  | "memory_filling" // 内存一直在涨，照这样一天之内会到上限
  /** 节点不就绪或重启过（主体是节点的那一起）；reason 为 not_ready / rebooted */
  | "node_down"
  /** 集群底层：一台节点上的 Pod 从别的节点连不上 / 盘写入太慢 / etcd 不正常 / 集群 DNS 不正常；reason 见语言文件 platformReasons */
  | "pod_network"
  | "disk_slow"
  | "etcd"
  | "datastore"
  | "cluster_dns"
  | "other";

/** 影响数字；不适用的项为 null */
export type IncidentImpact = Schemas["AIOpsIncidentImpact"];

/** 「比平时差」的几个数：现在、前几天这个时候、变差之前、从什么时候起 */
export type WorseThanUsual = Schemas["AIOpsWorseThanUsual"];

export type * from "./incident-timeline";

/** 处理人那一栏的一个动作：claim / handoff / release；locked = 没有权限，出带锁的按钮 */
/** 「就当新的平时」一栏与其中一项 */
export type IncidentNewUsual = components["schemas"]["IncidentNewUsual"];export type IncidentOwnerAction = components["schemas"]["AIOpsIncidentOwnerAction"];

export type IncidentRecurRule = components["schemas"]["AIOpsIncidentDetail"]["recurRule"];

/** 同一对象前后相接的另一起：编号、开始、异常结束（还在异常中为 null）、两起之间稳定了多久（秒，后端算好；不知道为 null） */
export type IncidentNeighbor = Schemas["IncidentNeighbor"];
