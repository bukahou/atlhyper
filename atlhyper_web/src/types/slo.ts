/**
 * SLO 监控相关类型定义
 * 与后端 atlhyper_master_v2/model/slo.go 保持一致
 */

// SLO 状态
type SLOStatus = "healthy" | "warning" | "critical" | "unknown";

// SLO 指标（对应 model.SLOMetrics）
interface SLOMetrics {
  availability: number;       // 可用性 (0-100)
  p95Latency: number;         // P95 延迟 (ms)
  p99Latency: number;         // P99 延迟 (ms)
  p95Estimated: boolean;      // 入口的耗时只分很少几档：两个分位是估的
  errorRate: number;           // 错误率 (0-100)
  requestsPerSec: number;     // 每秒请求数
  totalRequests: number;
  goodRequests: number;
  badRequests: number;       // 总请求数
}

// SLO 目标规格（对应 model.SLOTargetSpec）
// 一个域名一组目标：固定滚动窗口 + 可用率 + P95。
// 页面上的时间范围切换只影响图表画多长，不改变目标。
interface SLOTargetSpec {
  availability: number;       // 目标可用性
  p95Latency: number;         // 目标 P95 延迟 (ms)
  windowDays: number;         // 滚动窗口天数
}

// 单个窗口的燃烧率判定（对应 slo.BurnRateWindow）
interface BurnRateWindow {
  window: string;             // 1h / 6h / 24h / 3d
  rate: number;               // 燃烧率倍数
  threshold: number;          // 该窗口的告警阈值
  status: "good" | "warn" | "crit";
}

// 错误预算与燃烧率（对应 model.SLOBudget），都按目标窗口算（与查看窗口无关）
// 判定全部在后端完成，前端只渲染颜色与进度条。
interface SLOBudget {
  remainingPct: number;
  allowedEvents: number;      // 目标窗口内允许出错的请求数
  consumedEvents: number;     // 已经出错的请求数
  burnRates: BurnRateWindow[];
  /** 按现在的速度还能撑多少小时；只有在烧且还有剩余时才有，否则 null */
  exhaustHours: number | null;
}

// SLO 汇总（对应 model.SLOSummary）：各入口按自己的目标窗口达标与否，不随查看窗口变（总览的入口达标数是同一份）
export interface SLOSummary {
  totalServices: number;
  totalDomains: number;
  healthyCount: number;
  warningCount: number;
  criticalCount: number;
  /** 判得出的入口（目标窗口里有请求）的平均；一个都没有时为 null */
  avgAvailability: number | null;
  avgErrorBudget: number | null;
  totalRps: number;
  /** 新界面的四个数（后端给）：达标几个、一共几个、预算剩得最少的入口、P95 最慢的入口；没有判得出的入口时后两项为 null */
  passing: number;
  total: number;
  /** 判得出达没达标的入口 = total − noData − notCollected − tooEarly */
  judged: number;
  /** 目标窗口里没有请求的入口（不算达标也不算没达标） */
  noData: number;
  /** 这一轮没读到目标窗口数据的入口 */
  notCollected: number;
  /** 数据还太少、先不下结论的入口 */
  tooEarly: number;
  /** 数据不满目标窗口时实际有多久的（秒）；都满了为 null */
  dataSpanSeconds: number | null;
  /** 各入口的目标窗口（天）都一样时是那个天数，不一样时为 0 */
  windowDays: number;
  tightestBudget: SLOHostValue | null;
  slowest: SLOHostValue | null;
}

interface SLOHostValue {
  host: string;
  value: number;
}

/** 状态条的一格：开始时间与状态（后端按目标判） */
interface SLOBar {
  from: string;
  state: "ok" | "warn" | "crit" | "none";
}

// 历史数据点（对应 model.SLODomainHistoryItem）
interface SLOHistoryPoint {
  timestamp: string;
  availability: number;
  p95Latency: number;
  p99Latency: number;
  rps: number;
  errorRate: number;
  errorBudget: number;
}

// 域名历史数据响应（对应 model.SLODomainHistoryResponse）
export interface DomainSLOHistoryResponse {
  host: string;
  /** errorBudget：到那一刻为止、目标窗口里的剩余预算（滚动，后端算好）；最后一点是现在，与表里的数相同 */
  history: SLOHistoryPoint[];
  /** 目标窗口（天） */
  windowDays: number;
  /** 一格多长（秒）；没有点时为 0 */
  stepSeconds: number;
}

// ==================== V2 API 类型（按真实域名分组） ====================

// 后端服务级别 SLO（对应 model.ServiceSLO）
// 注意：Metrics 数据是按 service 级别聚合的，不是按 path 级别
interface ServiceSLO {
  serviceKey: string;              // Traefik service key (namespace-name-port@kubernetes)
  serviceName: string;             // 服务名称
  servicePort: number;             // 服务端口
  namespace: string;               // 命名空间
  paths: string[];                 // 使用该服务的路径列表（仅展示用，共享同一份 metrics）
  ingressName: string;             // IngressRoute/Ingress 名称
  current: SLOMetrics | null;      // 查看窗口里的指标
  previous?: SLOMetrics | null;    // 查看窗口的上一周期
  targetSummary: SLOMetrics | null; // 目标窗口里的指标（达标与否按它）
  target: SLOTargetSpec | null;     // 该服务的 SLO 目标（就是所在域名的目标）
  budget?: SLOBudget;             // 错误预算与燃烧率（目标窗口）
  status: SLOStatus;               // 状态（目标窗口）
  errorBudgetRemaining: number | null; // 目标窗口里剩余的错误预算；没有请求时为 null
}

// 域名级别 SLO（对应 model.DomainSLOResponseV2）
export interface DomainSLOV2 {
  domain: string;                  // 真实域名（如 example.com）
  tls: boolean;                    // 是否启用 TLS
  envGroup: string;                // 属于哪一组环境；说不出来时为空串
  services: ServiceSLO[];          // 该域名下的所有后端服务
  summary: SLOMetrics | null;      // 查看窗口（这段时间）里的汇总
  previous?: SLOMetrics | null;    // 查看窗口的上一周期
  /** 目标窗口里的汇总：表里和目标比的可用性、P95 就是它；没有请求或没读到时为 null */
  targetSummary: SLOMetrics | null;
  /** 这一轮有没有读到目标窗口的数据 */
  targetWindowCollected: boolean;
  /** 数据还不满目标窗口时给：实际有多久、够不够判；满了为 null */
  partialData: { spanSeconds: number; enough: boolean } | null;
  target: SLOTargetSpec;           // 该域名的 SLO 目标
  budget?: SLOBudget;              // 错误预算与燃烧率（目标窗口）
  status: SLOStatus;               // 域名状态（目标窗口）
  /** 目标窗口里剩余的错误预算；没有请求或没读到时为 null */
  errorBudgetRemaining: number | null;
  /** 最近 24 小时每小时一格、最近 7 天每 6 小时一格 */
  bars24h?: SLOBar[];
  bars7d?: SLOBar[];
  /** 查看窗口的读数纳入了几个后端；不知道时为 null（后端给，见 api.gen 的 SLOV2SLOBackendCoverage） */
  coverage: SLOBackendCoverage | null;
  /** 目标窗口的读数纳入了几个后端；不知道时为 null */
  targetCoverage: SLOBackendCoverage | null;
  /** 各档燃烧率纳入了几个后端 */
  burnCoverage: SLOBackendCoverage[];
}

export type SLOBackendCoverage = import("@/types/api.gen").components["schemas"]["SLOV2SLOBackendCoverage"];


// V2 域名列表响应（对应 model.SLODomainsResponseV2）
export interface DomainSLOListResponseV2 {
  domains: DomainSLOV2[];
  summary: SLOSummary;
  /** 改目标时可选的滚动窗口天数（后端给，与保存时的校验同一份） */
  windowOptions?: number[];
  /** 这次统计用的那一档窗口（页面其余 SLO 查询都用它） */
  window: string;
  /** 顶栏的时间范围对不上时怎么换的：rounded / custom，对得上为空串 */
  windowNote: "" | "rounded" | "custom";
}

// ==================== 延迟分布 API 类型 ====================

// 延迟分布桶
interface LatencyBucket {
  le: number;       // 上界 (ms)；inf 时为最后一个有限边界
  count: number;    // 该桶内的请求数
  inf: boolean;     // 超出最后一个边界的那一桶（排在最后）
}

// HTTP 方法分布
interface MethodBreakdown {
  method: string;   // GET, POST, PUT, DELETE, OTHER
  count: number;
}

// 状态码分布
interface StatusCodeBreakdown {
  code: string;     // "2xx", "3xx", "4xx", "5xx"
  count: number;
}

// 延迟分布响应
export interface LatencyDistributionResponse {
  domain: string;
  totalRequests: number;
  p50LatencyMs: number;
  p95LatencyMs: number;
  p99LatencyMs: number;
  avgLatencyMs: number;
  buckets: LatencyBucket[];
  methods: MethodBreakdown[];
  statusCodes: StatusCodeBreakdown[];
  /** 这个域名背后各后端服务的请求与 5xx，5xx 多的在前（后端拆好） */
  backends: SLOBackendErrors[];
}

/** 一个后端服务经这个域名的请求与 5xx；sharePct 占这个域名全部 5xx 的百分比（域名没有 5xx 时为 0） */
interface SLOBackendErrors {
  namespace: string;
  service: string;
  /** 服务页认的名字（同一命名空间；与 service 不同时是链路里的名字，后端按服务名对应规则给） */
  pageService: string;
  requests: number;
  errors5xx: number;
  sharePct: number;
}

// 延迟分布请求参数
export interface SLOLatencyParams {
  clusterId: string;
  domain: string;
  timeRange?: string;
}

// API 请求参数
export interface SLODomainsParams {
  clusterId?: string;
  timeRange?: string;  // 直接指定一档：1h | 6h | 24h | 3d | 7d（不影响 SLO 目标窗口）
  /** 顶栏的时间范围（后端换成能盖住它的一档，并在 windowNote 说明） */
  since?: string;
  from?: string;
  to?: string;
  /** 只要这一组环境的；空串、不给 = 全部 */
  envGroup?: string;
}

export interface SLODomainHistoryParams {
  clusterId: string;
  host: string;
  timeRange?: string;
}

export interface SLOTargetCreateParams {
  clusterId: string;
  host: string;
  windowDays: number;
  availabilityTarget: number;
  p95LatencyTarget: number;
}
