/**
 * 拓扑归并新增的响应字段（事件列表与事件详情）
 *
 * 依赖链上同一次故障的事件归为一组：一个源头事件，其余是受影响事件（事件照旧各自存在，另记归属关系）。
 * 只给当前有效的关联；边类型等码由前端按 i18n 显示。
 */

import type { components } from "./api.gen";

/** 依赖路径的一步：实体键 + 从上一步走到这一步经过的边；显示用的名字与环境由后端给（页面不拆键） */
interface IncidentPathStep {
  entityKey: string;
  /** 对象的类型；logs 没有自己的名字，按类型写 */
  type: string;
  name: string;
  /** 带环境的服务的环境；其余为空串 */
  environment: string;
  /**
   * 边类型：空串 = 起点；其余是依赖图的边（calls / selects / runs_on / routes_to）。
   * 后端将来新增边类型时可能出现没见过的取值，所以类型放宽为 string，没见过的取值原样显示
   */
  edge: string;
}

/** 关联的另一端事件的概要：列表里源头的 impacted 条目 */
export interface IncidentLinkSummary {
  incidentId: string;
  /** 主体键，如 shop/service/api */
  subject: string;
  subjectType: string;
  /** 后端由 subject 解析出的命名空间（集群级对象为空串）；老版本后端没有时从主体键拆 */
  subjectNamespace?: string;
  /** 后端由 subject 解析出的名称；老版本后端没有时从主体键拆 */
  subjectName?: string;
  state: string;
  severity: string;
  /** 什么时候开始、出了什么事；旧版主控不给，旧事件没有记下的为 null */
  startedAt?: string;
  what?: components["schemas"]["IncidentWhat"] | null;
}

/** 详情里的关联：概要 + 归组依据（依赖路径）+ 归入时刻 */
export interface IncidentLinkDetail extends IncidentLinkSummary {
  /** 从受影响事件的成员沿依赖走到源头的成员；第一步的 edge 为空串 */
  /** 依赖路径；没记下时不给 */
  path?: IncidentPathStep[];
  linkedAt?: string | null;
}

/** 列表每条事件新增的三项 */
export interface IncidentListGrouping {
  /** 受影响事件：归到的源头事件号；不是受影响事件时为空串 */
  rootIncidentId: string;
  /** 受影响事件：源头的概要（平铺时「源头：<主体>」用）；否则 null */
  root: IncidentLinkSummary | null;
  /** 源头事件：当前归到它下面的受影响事件数；否则 0 */
  linkedCount: number;
  /** 只在 grouped=true 且本条是源头时给出，否则为空数组 */
  impacted: IncidentLinkSummary[];
  /** 同一时刻一起出问题的那一组（同一条检测在几个对象上同时触发）；不在组里为 null。旧版主控不给 */
  coGroup?: IncidentCoGroup | null;
  /** 多出来的时间或失败，大半花在哪一个数据库、集群外面的地址上；看不出为 null。旧版主控不给 */
  blamed?: components["schemas"]["AIOpsDependencyBlame"] | null;
}

/**
 * 合成一件的几起：同一时刻同一条检测的、同一组副本的、同一台节点的、同一次发布的，与一个原因弄坏一片的（规则在后端）。
 * 除了写明 shared.source 的，只是同时发生，不是因果上的源头（那是 root）；一组只自动调查、自动起草复盘代表那一起
 */
export interface IncidentCoGroup {
  /** 组编号 = 代表那一起的事件号 */
  id: string;
  representative: boolean;
  /** 哪一种组：simultaneous 同一时刻同一条检测一起触发；replicas 同一组副本先后出同样的事；node 节点不就绪或重启时出的事；
   * release 同一次发布带出的几起；together 本来互不相干的几处同一分钟一起坏；entry 从外面进来都要经过的组件坏了、一起打不开的入口；
   * dependency 被同一个数据库、外部地址拖坏的几起。旧版主控不给，按 simultaneous */
  kind?: components["schemas"]["AIOpsIncidentCoGroup"]["kind"];
  /** kind = release 时：是哪一次发布（同步的应用与提交号）；其余为 null。旧版主控不给 */
  release?: { origin: string; app: string; revision: string } | null;
  /** 共同的那一处：entry、dependency 是源头，together 是看得出都和它有关的；说不出与其余几种为 null。旧版主控不给 */
  shared?: components["schemas"]["AIOpsSharedObject"] | null;
  /** 组里一共几起（含代表） */
  size: number;
  /** 一个原因弄坏一片的几种：真的坏了几个应用（通知里写的同一个数）；其余为 0。旧版主控不给 */
  apps?: number;
  /** 各处是不是同一类毛病：假 = 可能是同一个原因，也可能是碰巧。旧版主控不给，当作是 */
  alike?: boolean;
  /** 其中还在进行的几起（含代表）。旧版主控不给 */
  ongoing?: number;
  /** 开立时间相隔多久之内算同时 */
  windowSeconds: number;
  /** 组里各起（含代表，按开立先后）：详情总给；列表只在折叠视图、且这一起是代表时给 */
  members: IncidentLinkSummary[];
}

/** 组员页顶上那一行：归到了哪个源头下；说法码由后端按两起现在的状态定 */
export interface IncidentRootNote {
  /** under 两起都还在进行；root_recovered 源头已恢复、这一起还在进行；was_under 这一起已恢复（曾归到源头下） */
  code: "under" | "root_recovered" | "was_under";
  rootIncidentId: string;
  rootSubjectName: string;
}

/** 被这一起连带、自己没开事件的对象（kind / edge / source 是后端给的码，页面只按码取说法） */
export type IncidentAffected = components["schemas"]["AIOpsIncidentAffected"];

/** 详情新增的几项 */
export interface IncidentDetailGrouping {
  /** 被这一起连带、自己没开事件的对象（记在源头或没有归到别人下面的那一起下） */
  impacts: IncidentAffected[];
  /** ok = 取到过证据（impacts 为空就是没有）；no_data = 没取到调用数据；under_root = 记在源头那一起；not_recorded = 没算过（改版前） */
  impactsStatus: components["schemas"]["AIOpsIncidentDetail"]["impactsStatus"];
  /** 进行期间一次都没取到的证据类别 */
  impactsUnchecked: components["schemas"]["AIOpsIncidentDetail"]["impactsUnchecked"];
  /** 被连带对象到了上限、有对象没记上时为上限 N（写「只记了前 N 个」）；否则 null */
  impactsLimit: number | null;
  /** 组员页顶上那一行（与 root 同一份，曾经归到过的都算）；没有归到过源头下为 null */
  rootNote: IncidentRootNote | null;
  /** 本事件归到某个源头时给出，否则 null */
  root: IncidentLinkDetail | null;
  /** 本事件是源头时：归到它下面的受影响事件；否则空数组 */
  impacted: IncidentLinkDetail[];
}
