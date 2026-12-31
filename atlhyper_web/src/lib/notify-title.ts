import type { NotifyDelivery } from "@/types/notify";
import { hardwareTitle } from "@/lib/incident/script-text";
import { sayWhat, type WhatTexts } from "@/lib/incident/what";
import { fill } from "@/ui/format/template";

/** 对方（Slack、邮件服务器）给的失败类别：原文另有内容，页面收起来给看；其余是主控自己决定不发的，类别那句已经说全 */
const PEER_FAILURES = new Set<string>(["timeout", "unreachable", "rejected", "auth", "config", "other"]);

export function hasRawReason(errorKind: string): boolean {
  return PEER_FAILURES.has(errorKind);
}

/** 一组里前几个对象：「类型|命名空间/名字」写成「类型 命名空间/名字」，没有类型的（域名）原样；没列完的末尾写 … */
export function groupObjectsText(objects: string, count: number, types: Record<string, string>): string {
  const names = objects.split(",").map((object) => {
    const [type, target = ""] = object.split("|");
    return type === "" ? target : `${types[type] ?? type} ${target}`;
  });
  return names.join(", ") + (count > names.length ? " …" : "");
}

/** 参数里带 signal / cause、标题里写成 {problem} 的几种 */
const PROBLEM_TITLES = new Set<string>(["incident_problem", "cogroup_replicas", "cogroup_platform"]);

/** 标题里要另外写成话的部分：主证据（信号类型 + 原因码）、方案的说明另带的后缀 */
export interface DeliveryTitleExtras {
  /** incident_problem、cogroup_replicas、cogroup_platform：signal / cause → 话（与事件详情的关键证据同一套叫法） */
  problem?: (signal: string, cause: string) => string;
  /** 方案的说明（参数里有 planChange）在标题后加的一段：{change} {target} */
  planSuffix?: string;
  /** 几处共同的那一处是哪一种 → 话（{name}） */
  shared?: Record<string, string>;
  /** 改动类型 → 话 */
  planChanges?: Record<string, string>;
  /** 出了什么事按它写（与事件列表同一句） */
  what?: WhatTexts;
  /** 几个服务被同一处拖坏的：那一处在出错还是变慢 → 整句；是哪一种 → 话（{name}） */
  dependency?: Record<string, string>;
  dependencyOn?: Record<string, string>;
}

/**
 * 发送记录的标题：知道出了什么事的写事件列表上的同一句（对象带命名空间）；有代码时按语言文件写成句子（参数由后端给），改版前的旧记录或不认识的代码照原文。
 * paramTexts：某个参数的取值 → 话（如 type 按主体类型、reason 按 K8s 事件原因），没列到的原样
 */
export function deliveryTitleText(
  d: Pick<NotifyDelivery, "alertTitle" | "title"> & Partial<Pick<NotifyDelivery, "what" | "kind">>,
  titles: Record<string, string>,
  paramTexts: Record<string, Record<string, string>> = {},
  extras: DeliveryTitleExtras = {},
): string {
  const template = d.title ? titles[d.title.code] : undefined;
  if (!d.title || !template) return d.alertTitle;
  const raw = d.title.params;
  if (d.what && extras.what) {
    const who = d.what.host || (raw.type === "logs" ? extras.what.copy.wholeCluster : (raw.target ?? ""));
    return sayWhat(d.what, who, d.kind !== "resolved", extras.what).title;
  }
  if (d.title.code === "hardware_failing" && extras.what) return hardwareTitle(raw.host ?? "", raw.part ?? "", raw.name, raw.health ?? "", extras.what.copy.hardware);
  const params: Record<string, string> = Object.fromEntries(Object.entries(raw).map(([k, v]) => [k, paramTexts[k]?.[v] ?? v]));
  if (raw.objects) params.targets = groupObjectsText(raw.objects, Number(raw.count), paramTexts.type ?? {});
  if (raw.sharedName) params.shared = fill(extras.shared?.[raw.shared ?? ""] ?? "{name}", { name: raw.sharedName });
  if (PROBLEM_TITLES.has(d.title.code) && extras.problem) params.problem = extras.problem(raw.signal ?? "", raw.cause ?? "");
  if (raw.sharedName && extras.dependency && d.title.code === "cogroup_dependency") {
    params.object = fill(extras.dependencyOn?.[raw.shared ?? ""] ?? "{name}", { name: raw.sharedName });
    return fill(extras.dependency[raw.how ?? ""] ?? template, params);
  }
  let text = fill(template, params);
  if (raw.planChange && extras.planSuffix) {
    text += fill(extras.planSuffix, { change: extras.planChanges?.[raw.planChange] ?? raw.planChange, target: raw.planTarget ?? "" });
  }
  return text;
}

/**
 * 送达记录的种类：「反复出现」有次数时带上第几次（次数是后端给的独立字段，⛔ 不从消息文字里解析）；
 * 改版前的旧记录没有次数，只写种类
 */
export function deliveryKindText(d: Pick<NotifyDelivery, "kind" | "reoccurrences">, kinds: Record<string, string>, nth: string): string {
  const kind = kinds[d.kind] ?? d.kind;
  if (d.kind !== "reoccurring" || d.reoccurrences == null) return kind;
  return fill(nth, { kind, n: d.reoccurrences });
}
