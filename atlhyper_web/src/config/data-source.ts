/**
 * 数据源集中配置
 *
 * 模块注册表 + localStorage 持久化读写
 */

export type DataSourceMode = "mock" | "api";

export interface ModuleDataSource {
  key: string;
  category: string;
  labelKey: string;
  hasMock: boolean;
  defaultMode: DataSourceMode;
}

export const MODULE_REGISTRY: ModuleDataSource[] = [
  // Observe
  // 指标与信号新鲜度的查询已直接调接口（新界面不读本开关），这里不再能切到演示
  { key: "metrics", category: "observe", labelKey: "metrics", hasMock: false, defaultMode: "api" },
  // 日志没有演示数据（读函数在 queries/logs-fetch.ts，直接调真实接口），不能切换
  { key: "logs", category: "observe", labelKey: "logs", hasMock: false, defaultMode: "api" },
  // APM 没有演示数据（读函数在 queries/apm-fetch.ts，直接调真实接口），不能切换
  { key: "apm", category: "observe", labelKey: "apm", hasMock: false, defaultMode: "api" },
  // SLO 没有演示数据（读函数在 queries/slo-fetch.ts，直接调真实接口），不能切换
  { key: "slo", category: "observe", labelKey: "slo", hasMock: false, defaultMode: "api" },
  { key: "overview", category: "observe", labelKey: "overview", hasMock: true, defaultMode: "api" },
  // Cluster：查询已直接调接口（集群资源是 0 级数据，访客也看真实数据），这里不再能切到演示
  { key: "pod", category: "cluster", labelKey: "pod", hasMock: false, defaultMode: "api" },
  { key: "node", category: "cluster", labelKey: "node", hasMock: false, defaultMode: "api" },
  { key: "deployment", category: "cluster", labelKey: "deployment", hasMock: false, defaultMode: "api" },
  { key: "service", category: "cluster", labelKey: "service", hasMock: false, defaultMode: "api" },
  { key: "namespace", category: "cluster", labelKey: "namespace", hasMock: false, defaultMode: "api" },
  { key: "ingress", category: "cluster", labelKey: "ingress", hasMock: false, defaultMode: "api" },
  { key: "event", category: "cluster", labelKey: "event", hasMock: false, defaultMode: "api" },
  { key: "daemonset", category: "cluster", labelKey: "daemonset", hasMock: false, defaultMode: "api" },
  { key: "statefulset", category: "cluster", labelKey: "statefulset", hasMock: false, defaultMode: "api" },
  { key: "job", category: "cluster", labelKey: "job", hasMock: false, defaultMode: "api" },
  { key: "cronjob", category: "cluster", labelKey: "cronjob", hasMock: false, defaultMode: "api" },
  { key: "pv", category: "cluster", labelKey: "pv", hasMock: false, defaultMode: "api" },
  { key: "pvc", category: "cluster", labelKey: "pvc", hasMock: false, defaultMode: "api" },
  { key: "netpol", category: "cluster", labelKey: "networkPolicy", hasMock: false, defaultMode: "api" },
  { key: "quota", category: "cluster", labelKey: "resourceQuota", hasMock: false, defaultMode: "api" },
  { key: "limit", category: "cluster", labelKey: "limitRange", hasMock: false, defaultMode: "api" },
  { key: "sa", category: "cluster", labelKey: "serviceAccount", hasMock: false, defaultMode: "api" },
  // Admin
  { key: "users", category: "admin", labelKey: "users", hasMock: false, defaultMode: "api" },
  { key: "roles", category: "admin", labelKey: "roles", hasMock: false, defaultMode: "api" },
  { key: "audit", category: "admin", labelKey: "audit", hasMock: false, defaultMode: "api" },
  { key: "commands", category: "admin", labelKey: "commands", hasMock: false, defaultMode: "api" },
  // Settings
  { key: "aiSettings", category: "settings", labelKey: "aiSettings", hasMock: false, defaultMode: "api" },
  { key: "notifications", category: "settings", labelKey: "notifications", hasMock: false, defaultMode: "api" },
  // GitHub 的查询已直接调接口（新界面不读本开关），这里不再能切到演示；没有权限时页面自己显示演示数据
  { key: "github", category: "settings", labelKey: "github", hasMock: false, defaultMode: "api" },
  // AIOps
  { key: "risk", category: "aiops", labelKey: "riskDashboard", hasMock: false, defaultMode: "api" },
  { key: "incidents", category: "aiops", labelKey: "incidentsNav", hasMock: false, defaultMode: "api" },
  { key: "topology", category: "aiops", labelKey: "topologyNav", hasMock: false, defaultMode: "api" },
  { key: "chat", category: "aiops", labelKey: "ai", hasMock: false, defaultMode: "api" },
];

const STORAGE_KEY = "atlhyper-datasource";

/** 从 localStorage 读取所有数据源配置 */
function loadConfig(): Record<string, DataSourceMode> {
  if (typeof window === "undefined") return {};
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    return raw ? JSON.parse(raw) : {};
  } catch {
    return {};
  }
}

/** 保存数据源配置到 localStorage */
function saveConfig(config: Record<string, DataSourceMode>): void {
  if (typeof window === "undefined") return;
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(config));
  } catch {
    // ignore
  }
}

/**
 * 某个模块该用哪种数据源：保存过的选择优先，否则用注册表里的默认值。
 *
 * 没有演示数据的模块恒为真实接口 —— 即使 localStorage 里留着一条旧的 "mock"
 * （模块曾经标着可切换），也不会让查询去走一条不存在的演示数据分支。
 */
export function resolveDataSourceMode(key: string, savedConfig: Record<string, DataSourceMode>): DataSourceMode {
  const mod = MODULE_REGISTRY.find((m) => m.key === key);
  if (mod && !mod.hasMock) return "api";
  return savedConfig[key] ?? mod?.defaultMode ?? "api";
}

/** 获取指定模块的数据源模式 */
export function getDataSourceMode(key: string): DataSourceMode {
  return resolveDataSourceMode(key, loadConfig());
}

/** 设置指定模块的数据源模式 */
export function setDataSourceMode(key: string, mode: DataSourceMode): void {
  const config = loadConfig();
  config[key] = mode;
  saveConfig(config);
}
