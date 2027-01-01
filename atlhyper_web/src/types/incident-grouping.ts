/**
 * 拓扑归并新增的响应字段（事件列表与事件详情）
 *
 * 依赖链上同一次故障的事件归为一组：一个源头事件，其余是受影响事件（事件照旧各自存在，另记归属关系）。
 * 只给当前有效的关联；边类型等码由前端按 i18n 显示。
 */

import type { components } from "./api.gen";

type Schemas = components["schemas"];

/** 详情里的关联：概要 + 归组依据（依赖路径）+ 归入时刻 */
export type IncidentLinkDetail = Schemas["AIOpsIncidentLinkRef"];

/**
 * 合成一件的几起：同一时刻同一条检测的、同一组副本的、同一台节点的、同一次发布的，与一个原因弄坏一片的（规则在后端）。
 * 除了写明 shared.source 的，只是同时发生，不是因果上的源头（那是 root）；一组只自动调查、自动起草复盘代表那一起
 */
export type IncidentCoGroup = Schemas["AIOpsIncidentCoGroup"];

/** 被这一起连带、自己没开事件的对象（kind / edge / source 是后端给的码，页面只按码取说法） */
export type IncidentAffected = components["schemas"]["AIOpsIncidentAffected"];
