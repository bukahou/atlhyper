/**
 * 全部页面的清单：每一条都会在深浅两种主题、桌面、宽屏与手机、中、日、英文下打开检查一遍（all-pages.spec.ts）。
 * 加了新页面、新页签，在这里加一行。
 */
import type { Page } from "@playwright/test";
import { paths } from "@/lib/paths";
import { AI_CALL } from "./data/ai";
import { CLIENT_ERROR, NEW_ERROR, OLD_ERROR, UNLOCATED_ERROR } from "./data/errors";
import { ACTIVE_INCIDENT, plannedIncident } from "./data/incidents";
import { OWN_SECRET, OWN_WORKLOAD, PROBLEM_POD } from "./data/infra";
import { SILENT } from "./data/machines";
import { CACHE, ORDERS, OUTSIDE, TIDB } from "./data/middleware";
import { conversations } from "./data/session";
import { HOST } from "./data/slo";
import { TRACE_ID } from "./data/telemetry";
import type { Viewer } from "./support/viewer";

export interface PageEntry {
  name: string;
  path: string;
  /** 不给时以管理员打开 */
  viewer?: Viewer;
  /** 顶栏的时间范围先选好哪一档；不给时是默认的 1 小时 */
  range?: "90d" | "1y";
  /** 陈列各种样子的页（设计规范）：加载中、没取到、数据旧了的样子本来就在上面 */
  specimen?: boolean;
  /** 一段对话、一张表单：在宽屏上放中间，不铺满 */
  narrow?: boolean;
}

const guest = (name: string, path: string, more: Partial<PageEntry> = {}): PageEntry => ({ name: `${name}（没登录）`, path, viewer: "guest", ...more });

export const PAGES: PageEntry[] = [
  { name: "总览", path: paths.home() },
  { name: "事件", path: paths.incidents() },
  { name: "事件：计划内展开", path: paths.incidents({ planned: true }) },
  { name: "事件详情", path: paths.incident(ACTIVE_INCIDENT) },
  { name: "事件详情：计划内", path: paths.incident(plannedIncident.id) },
  guest("事件详情", paths.incident(ACTIVE_INCIDENT)),
  { name: "变更", path: paths.changes() },
  { name: "服务", path: paths.services() },
  { name: "服务依赖图", path: paths.serviceMap() },
  { name: "中间件", path: paths.middleware() },
  guest("中间件", paths.middleware()),
  { name: "中间件详情：Redis", path: paths.middleware(CACHE) },
  { name: "中间件详情：TiDB", path: paths.middleware(TIDB) },
  { name: "中间件详情：要账号的，怎么给", path: paths.middleware(ORDERS) },
  { name: "中间件详情：只从链路里看得到", path: paths.middleware(OUTSIDE) },
  { name: "接入体检", path: paths.serviceConformance() },
  { name: "环境体检", path: paths.environment() },
  { name: "服务详情", path: paths.service("shop", "checkout") },
  { name: "服务详情：90 天", path: paths.service("shop", "checkout"), range: "90d" },
  { name: "服务详情：接口，选了 1 年", path: paths.service("shop", "checkout", "operations"), range: "1y" },
  { name: "服务详情：接口", path: paths.service("shop", "checkout", "operations") },
  { name: "服务详情：运行时", path: paths.service("shop", "checkout", "runtime") },
  { name: "服务详情：剖析", path: paths.service("shop", "checkout", "profiles") },
  { name: "服务详情：事件", path: paths.service("shop", "checkout", "events") },
  { name: "服务详情：配置", path: paths.service("shop", "checkout", "config") },
  { name: "错误", path: paths.errors() },
  { name: "错误详情：新引入", path: paths.error(NEW_ERROR) },
  { name: "错误详情：旧问题", path: paths.error(OLD_ERROR) },
  { name: "错误详情：定位不到行", path: paths.error(UNLOCATED_ERROR) },
  { name: "错误详情：调用方的问题", path: paths.error(CLIENT_ERROR) },
  { name: "AI 应用", path: paths.aiApps() },
  { name: "一次大模型调用", path: paths.aiCall(AI_CALL.traceId, AI_CALL.spanId, AI_CALL.service) },
  { name: "基础设施", path: paths.infra() },
  { name: "节点详情", path: paths.node("node-2") },
  { name: "节点详情：1 年，存满了", path: paths.node("node-2"), range: "1y" },
  { name: "节点详情：90 天，刚装上只有 7 天", path: paths.node("node-1"), range: "90d" },
  { name: "外面的机器：90 天，中间关过几天", path: paths.machine("report-vm"), range: "90d" },
  { name: "外面的机器：有数据", path: paths.machine("report-vm") },
  { name: "外面的机器：没有声音", path: paths.machine(SILENT) },
  guest("外面的机器", paths.machine(SILENT)),
  { name: "容量", path: paths.capacity() },
  { name: "资源：Pod", path: paths.resources("pod") },
  { name: "资源：Pod 抽屉", path: paths.resources("pod", { namespace: "shop", name: PROBLEM_POD }) },
  { name: "资源：Deployment", path: paths.resources("deployment") },
  { name: "资源：自己的工作负载，不给换镜像", path: paths.resources("deployment", { namespace: "platform", name: OWN_WORKLOAD }) },
  { name: "资源：Secret 抽屉，内容不给看", path: paths.resources("secret", { namespace: "platform", name: OWN_SECRET }) },
  { name: "资源：K8s 事件", path: paths.resources("event") },
  { name: "日志", path: paths.logs() },
  { name: "日志：选了 90 天，只留 7 天", path: paths.logs(), range: "90d" },
  { name: "链路", path: paths.traces() },
  { name: "一条链路", path: paths.trace(TRACE_ID) },
  { name: "SLO", path: paths.slo() },
  { name: "SLO：选中一个入口", path: paths.slo(HOST) },
  { name: "SLO：90 天，刚装上只有 7 天", path: paths.slo(), range: "90d" },
  { name: "SLO：选了 1 年，最长看 90 天", path: paths.slo(HOST), range: "1y" },
  { name: "提问", path: paths.ask(), narrow: true },
  { name: "一次对话", path: paths.askConversation(conversations[0].id), narrow: true },
  { name: "设置：现在会通知什么", path: paths.notify() },
  { name: "设置：接收人", path: paths.notify("recv") },
  { name: "设置：路由规则", path: paths.notify("rule") },
  { name: "设置：告警条件", path: paths.notify("cond") },
  { name: "设置：静默", path: paths.notify("silence") },
  { name: "设置：维护时段", path: paths.notify("maintenance") },
  { name: "设置：发送记录", path: paths.notify("sent") },
  { name: "设置：通知策略", path: paths.notify("policy") },
  { name: "设置：AI", path: paths.settings("ai") },
  { name: "设置：成员", path: paths.settings("members") },
  { name: "设置：集群", path: paths.settings("clusters") },
  { name: "设置：代码来源", path: paths.codeSettings() },
  { name: "设置：GitHub", path: paths.codeSettings("github") },
  { name: "设置：审计", path: paths.settings("audit") },
  { name: "设置：关于", path: paths.settings("about") },
  { name: "设计规范", path: paths.kit(), specimen: true },
  { name: "我的账号", path: paths.account() },
  { name: "允许外部程序连接", path: paths.connect("placeholder-request"), narrow: true },
  guest("登录页", paths.login(), { narrow: true }),
  guest("设密码", paths.setPassword(), { narrow: true }),
  guest("我的账号", paths.account(), { narrow: true }),
  guest("外部程序没连上", `${paths.connect()}?failed=invalid_request`, { narrow: true }),
  guest("总览", paths.home()),
  guest("错误详情", paths.error(NEW_ERROR)),
  guest("日志", paths.logs()),
  guest("提问", paths.ask(), { narrow: true }),
  guest("设置：接收人", paths.notify("recv")),
  guest("设置：维护时段", paths.notify("maintenance")),
  guest("设置：AI", paths.settings("ai")),
  guest("设置：成员", paths.settings("members")),
  guest("设置：集群", paths.settings("clusters")),
  guest("设置：审计", paths.settings("audit")),
];

/** 打开之前先把顶栏的时间范围选好 */
export const chooseRange = (page: Page, range: string | undefined) => (range ? page.addInitScript((value) => localStorage.setItem("atlhyper-ui-range", value), range) : Promise.resolve());
