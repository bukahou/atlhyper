/**
 * 新界面所有页面地址的唯一出处（守卫测试：新界面里的跳转地址只能来自这里）。
 *
 * 开发期间新界面在 /next 下，和旧界面并行；全部做完切换时 UI_BASE 改成 ""。
 * 还没在新界面做出来的页面，暂时指向旧界面的对应页（做完一页删一项）；
 * 旧界面也没有的（AI 应用），返回 null，导航里显示为「开发中」。
 */

export const UI_BASE = "/next";

const ui = (path = "") => `${UI_BASE}${path}`;

export type SettingsSection = "notify" | "ai" | "members" | "clusters" | "github" | "audit" | "about";
export const SETTINGS_SECTIONS: SettingsSection[] = ["notify", "ai", "members", "clusters", "github", "audit", "about"];

export type ServiceTab = "overview" | "operations" | "runtime" | "profiles" | "events" | "config";
export const SERVICE_TABS: ServiceTab[] = ["overview", "operations", "runtime", "profiles", "events", "config"];

export type NotifyTab = "recv" | "rule" | "cond" | "silence" | "sent" | "policy";
export const NOTIFY_TABS: NotifyTab[] = ["recv", "rule", "cond", "silence", "sent", "policy"];

export const paths = {
  root: () => ui(),
  home: () => ui(),
  incidents: () => ui("/incidents"),
  incident: (id: string) => ui(`/incidents/${encodeURIComponent(id)}`),
  services: () => ui("/services"),
  serviceMap: () => ui("/services/map"),
  /** 服务详情；tab 不给时是概览 */
  service: (namespace: string, name: string, tab?: ServiceTab) =>
    ui(`/services/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}${tab && tab !== "overview" ? `?tab=${tab}` : ""}`),
  errors: () => ui("/errors"),
  /** 一种错误（fingerprint：服务 + 错误类型 + 出错的操作 的指纹） */
  error: (fingerprint: string) => ui(`/errors/${encodeURIComponent(fingerprint)}`),
  aiApps: (): string | null => ui("/ai-apps"),
  /** 一次大模型调用的每一步（service：调模型的服务，查询要它） */
  aiCall: (traceId: string, spanId: string, service: string) =>
    ui(`/ai-apps/calls/${encodeURIComponent(traceId)}/${encodeURIComponent(spanId)}?service=${encodeURIComponent(service)}`),
  infra: () => ui("/infra"),
  node: (name: string) => ui(`/infra/nodes/${encodeURIComponent(name)}`),
  /** K8s 资源清单（18 类，kind 为小写的 K8s 类型） */
  /** open：打开这一个对象的详情抽屉（集群级对象 namespace 为空）；地址里写成 namespace/name，读回用 parseResourceRef */
  resources: (kind: string, open?: { namespace: string; name: string }) =>
    ui(`/infra/resources/${encodeURIComponent(kind)}${open ? `?open=${encodeURIComponent(open.namespace ? `${open.namespace}/${open.name}` : open.name)}` : ""}`),
  /** 基础设施 · 容量 */
  capacity: (): string | null => ui("/infra/capacity"),
  logs: () => ui("/logs"),
  traces: () => ui("/traces"),
  trace: (traceId: string) => ui(`/traces/${encodeURIComponent(traceId)}`),
  /** host：选中某个入口（下面的详情） */
  slo: (host?: string) => ui(`/slo${host ? `?host=${encodeURIComponent(host)}` : ""}`),
  ask: () => ui("/ask"),
  askConversation: (id: string | number) => ui(`/ask/${encodeURIComponent(String(id))}`),
  settings: (section: SettingsSection = "notify") => ui(`/settings/${section}`),
  notify: (tab: NotifyTab = "recv") => ui(`/settings/notify?tab=${tab}`),
  /** 登录页；next = 登录后回到哪（只认新界面里的地址） */
  login: (next?: string) => (next ? `${ui("/login")}?next=${encodeURIComponent(next)}` : ui("/login")),
  kit: () => ui("/kit"),
};

/** 地址是不是新界面里的页面（跨两套根布局的跳转要整页加载，见 shell 的链接组件） */
export function isNewUiPath(href: string): boolean {
  return href === UI_BASE || href.startsWith(`${UI_BASE}/`) || href.startsWith(`${UI_BASE}?`);
}

/**
 * 登录后要回到的地址：只接受新界面里的站内地址（防止开放跳转），其它一律回总览。
 */
export function safeReturnPath(raw: string | null | undefined): string {
  if (!raw || !raw.startsWith("/") || raw.startsWith("//") || raw.includes("\\") || raw.includes("://")) return paths.home();
  return isNewUiPath(raw) && !raw.startsWith(paths.login()) ? raw : paths.home();
}

/** 「namespace/name」（集群级对象只有 name）→ 对象；空的返回 null。资源抽屉的地址参数与结论按钮的 ref 都是这个写法 */
export function parseResourceRef(raw: string | null | undefined): { namespace: string; name: string } | null {
  if (!raw) return null;
  const at = raw.indexOf("/");
  return at < 0 ? { namespace: "", name: raw } : { namespace: raw.slice(0, at), name: raw.slice(at + 1) };
}
