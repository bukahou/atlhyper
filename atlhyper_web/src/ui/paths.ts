/**
 * 所有页面地址的唯一出处（守卫测试：页面里的跳转地址只能来自这里）。
 */

const ui = (path = "") => path || "/";

/** 带查询参数的地址：空的参数不写 */
const withQuery = (path: string, q: Record<string, string | undefined>) => {
  const tail = new URLSearchParams(Object.entries(q).filter((e): e is [string, string] => !!e[1])).toString();
  return ui(`${path}${tail ? `?${tail}` : ""}`);
};

/** 跳过去时带的一段时间（UTC 的 RFC 3339）：目标页按它显示、不跟顶栏 */
export type PathRange = { from?: string; to?: string };

/** 链路、日志、错误页按哪个服务打开：同名的服务不止一个，命名空间与环境要一起说；真的不知道的写 undefined（= 不分） */
export interface ServiceRef {
  name: string;
  namespace: string | undefined;
  /** 空串 = 未标环境的那一个；null 与 undefined = 不分环境 */
  env: string | null | undefined;
}

const withService = (path: string, service: ServiceRef | undefined, q: Record<string, string | undefined>) => {
  const url = withQuery(path, { service: service?.name, namespace: service?.namespace, ...q });
  if (!service?.name || service.env === null || service.env === undefined) return url;
  return `${url}&env=${encodeURIComponent(service.env)}`;
};

export type SettingsSection = "notify" | "ai" | "members" | "clusters" | "code" | "audit" | "about";
export const SETTINGS_SECTIONS: SettingsSection[] = ["notify", "ai", "members", "clusters", "code", "audit", "about"];

export type CodeSettingsTab = "services" | "github";
export const CODE_SETTINGS_TABS: CodeSettingsTab[] = ["services", "github"];

export type ServiceTab = "overview" | "operations" | "runtime" | "profiles" | "events" | "config";
export const SERVICE_TABS: ServiceTab[] = ["overview", "operations", "runtime", "profiles", "events", "config"];

export type NotifyTab = "now" | "recv" | "rule" | "cond" | "silence" | "maintenance" | "sent" | "policy";
export const NOTIFY_TABS: NotifyTab[] = ["now", "recv", "rule", "cond", "silence", "maintenance", "sent", "policy"];

export const paths = {
  root: () => ui(),
  home: () => ui(),
  /** planned：列表上方「计划内 N 起」是展开的 */
  incidents: (q: { planned?: boolean } = {}) => withQuery("/incidents", { planned: q.planned ? "1" : undefined }),
  /** 事件详情；lane = 进去时在故障链里选中的那一环（实体键） */
  incident: (id: string, lane?: string) => ui(`/incidents/${encodeURIComponent(id)}${lane ? `?lane=${encodeURIComponent(lane)}` : ""}`),
  services: () => ui("/services"),
  /** env：打开时看哪一组环境（环境名或组名） */
  serviceMap: (env?: string) => withQuery("/services/map", { env }),
  /** 服务清单页的「接入体检」视图（全部服务的一览） */
  serviceConformance: () => ui("/services/conformance"),
  /** 环境体检：这个集群每一样数据到没到、没到的怎么开 */
  environment: () => ui("/environment"),
  /** 服务详情；tab 不给时是概览；env 给了时看这个环境（空串 = 未标环境），不给时后端按这个服务有几个环境定 */
  service: (namespace: string, name: string, tab?: ServiceTab, env?: string) => {
    const q = new URLSearchParams();
    if (tab && tab !== "overview") q.set("tab", tab);
    if (env !== undefined) q.set("env", env);
    const qs = q.toString();
    return ui(`/services/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}${qs ? `?${qs}` : ""}`);
  },
  /** 服务详情的剖析页签，直接打开某一次剖析 */
  serviceProfile: (namespace: string, name: string, profileId: string, env?: string) =>
    ui(`/services/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}?tab=profiles&profile=${encodeURIComponent(profileId)}${env !== undefined ? `&env=${encodeURIComponent(env)}` : ""}`),
  /** service：只看这个服务 */
  /** 全集群的变更时间线；entity / namespace 只看一个对象 / 命名空间，from / to 固定时间窗（不跟顶栏） */
  changes: (q: { entity?: string; namespace?: string; from?: string; to?: string } = {}) => {
    const qs = new URLSearchParams(Object.entries(q).filter((e): e is [string, string] => !!e[1]));
    const tail = qs.toString();
    return ui(`/changes${tail ? `?${tail}` : ""}`);
  },
  /** service：只看这个服务；from / to：只看这一段（不跟顶栏）；class：只看服务端的 / 调用方的 */
  errors: (service?: ServiceRef, q: PathRange & { class?: "server" | "client" } = {}) => withService("/errors", service, { from: q.from, to: q.to, class: q.class }),
  /** 一种错误（fingerprint：服务 + 错误类型 + 出错的操作 的指纹）；from / to：只看这一段（不跟顶栏） */
  error: (fingerprint: string, q: PathRange = {}) => withQuery(`/errors/${encodeURIComponent(fingerprint)}`, { from: q.from, to: q.to }),
  aiApps: () => ui("/ai-apps"),
  /** 一次大模型调用的每一步（service：调模型的服务，查询要它） */
  aiCall: (traceId: string, spanId: string, service: string) =>
    ui(`/ai-apps/calls/${encodeURIComponent(traceId)}/${encodeURIComponent(spanId)}?service=${encodeURIComponent(service)}`),
  /** 数据库与缓存；id 是清单里的编号（种类/命名空间/名字，只从链路里看到的是 traces/种类/摘要），三段照着写进地址 */
  middleware: (id?: string) => ui(`/middleware${id ? `/${id.split("/").map(encodeURIComponent).join("/")}` : ""}`),
  infra: () => ui("/infra"),
  /** 节点与机器的详情；from / to：图与「谁在用」只看这一段（不跟顶栏） */
  node: (name: string, q: PathRange = {}) => withQuery(`/infra/nodes/${encodeURIComponent(name)}`, { from: q.from, to: q.to }),
  /** 一台不在 K8s 里的机器（名字在当前集群里不重） */
  machine: (name: string, q: PathRange = {}) => withQuery(`/infra/machines/${encodeURIComponent(name)}`, { from: q.from, to: q.to }),
  /** K8s 资源清单（18 类，kind 为小写的 K8s 类型） */
  /** open：打开这一个对象的详情抽屉（集群级对象 namespace 为空）；地址里写成 namespace/name，读回用 parseResourceRef */
  resources: (kind: string, open?: { namespace: string; name: string }) =>
    ui(`/infra/resources/${encodeURIComponent(kind)}${open ? `?open=${encodeURIComponent(open.namespace ? `${open.namespace}/${open.name}` : open.name)}` : ""}`),
  /** 基础设施 · 容量 */
  resourcesRoot: () => ui("/infra/resources"),
  capacity: () => ui("/infra/capacity"),
  /** service：打开时先按这个服务筛；from / to：只看这一段（不跟顶栏） */
  logs: (service?: ServiceRef, q: PathRange = {}) => withService("/logs", service, { from: q.from, to: q.to }),
  /** 一台不在 K8s 里的机器的日志 */
  /** of：只看哪一个的（source 是哪一种来源，origin 是容器的名字、系统日志的单元、文件的路径） */
  machineLogs: (name: string, of?: { source: string; origin: string }) => withQuery("/logs", { machine: name, ...(of ? { source: of.source, origin: of.origin } : {}) }),
  /** from / to：只看这一段（不跟顶栏） */
  traces: (service?: ServiceRef, q: PathRange = {}) => withService("/traces", service, { from: q.from, to: q.to }),
  /** 链路页，打开这个服务的一个接口 */
  traceOperation: (service: ServiceRef, operation: string) => withService("/traces", service, { operation }),
  trace: (traceId: string) => ui(`/traces/${encodeURIComponent(traceId)}`),
  /** host：选中某个入口（下面的详情） */
  slo: (host?: string) => ui(`/slo${host ? `?host=${encodeURIComponent(host)}` : ""}`),
  ask: () => ui("/ask"),
  askConversation: (id: string | number) => ui(`/ask/${encodeURIComponent(String(id))}`),
  /** 设置区的根（判断当前页在不在设置里用；页面是各分区） */
  settingsRoot: () => ui("/settings"),
  settings: (section: SettingsSection = "notify") => ui(`/settings/${section}`),
  notify: (tab: NotifyTab = "now") => ui(`/settings/notify?tab=${tab}`),
  /** 设置 · 通知的维护时段，标出其中一条 */
  maintenanceWindow: (id: number) => ui(`/settings/notify?tab=maintenance&window=${encodeURIComponent(String(id))}`),
  /** 设置 · 代码来源；tab 不给时是「服务」；service 给了时打开登记对话框并预选这个服务（命名空间、服务名、环境） */
  codeSettings: (tab?: CodeSettingsTab, service?: { namespace: string; name: string; env: string }) =>
    withQuery("/settings/code", { tab: tab && tab !== "services" ? tab : undefined, ns: service?.namespace, svc: service?.name, env: service ? service.env || undefined : undefined }),
  /** 登录页；next = 登录后回到哪（只认新界面里的地址） */
  login: (next?: string) => (next ? `${ui("/login")}?next=${encodeURIComponent(next)}` : ui("/login")),
  /** 设密码：第一次来、忘了密码（主控生成的注册链接也指着它，登录名与码在 # 后面）；next 同上 */
  setPassword: (next?: string) => withQuery("/set-password", { next }),
  /** 允许外部程序连接的页面；request = 这次连接（授权端点给的，登录之后回来接着走） */
  connect: (request?: string) => withQuery("/connect", { request }),
  /** 我的账号 */
  account: () => ui("/account"),
  kit: () => ui("/kit"),
};

// 解析相对地址用的占位源；只用来判断解析结果是否还在本站
const PARSE_BASE = "http://atlhyper.invalid";

/**
 * 站内地址：链接与跳转走客户端路由；其余（外部网址）整页打开。
 * 浏览器解析网址前会删掉制表符与换行（"/\t/evil" 变成协议相对的 "//evil"），反斜杠在部分浏览器上等同斜杠，
 * 所以先拒绝控制字符与反斜杠，再按浏览器的规则解析，解析后仍在本站才算。
 * 解析后的路径也不能以两条斜杠开头（"/.//evil" 解析成路径 "//evil"）：路由拿这个路径再拼一次地址，就成了站外的。
 */
export function isInternalPath(href: string): boolean {
  if (!href.startsWith("/") || href.startsWith("//")) return false;
  for (let i = 0; i < href.length; i++) {
    const c = href.charCodeAt(i);
    if (c < 0x20 || c === 0x7f || c === 0x5c) return false;
  }
  try {
    const { origin, pathname } = new URL(href, PARSE_BASE);
    return origin === PARSE_BASE && !pathname.startsWith("//");
  } catch {
    return false;
  }
}

/**
 * 登录后要回到的地址：只接受站内地址（防止开放跳转），登录页、设密码的页面与其它一律回总览。
 */
export function safeReturnPath(raw: string | null | undefined): string {
  if (!raw || !isInternalPath(raw)) return paths.home();
  const entrance = [paths.login(), paths.setPassword()].some((p) => raw === p || raw.startsWith(`${p}?`) || raw.startsWith(`${p}/`) || raw.startsWith(`${p}#`));
  return entrance ? paths.home() : raw;
}

/** 「namespace/name」（集群级对象只有 name）→ 对象；空的返回 null。资源抽屉的地址参数与结论按钮的 ref 都是这个写法 */
export function parseResourceRef(raw: string | null | undefined): { namespace: string; name: string } | null {
  if (!raw) return null;
  const at = raw.indexOf("/");
  return at < 0 ? { namespace: "", name: raw } : { namespace: raw.slice(0, at), name: raw.slice(at + 1) };
}
