import type { NotifyDelivery } from "@/types/notify";
import { fill } from "@/ui/format/template";

/** 对方（Slack、邮件服务器）给的失败类别：原文另有内容，页面收起来给看；其余是主控自己决定不发的，类别那句已经说全 */
const PEER_FAILURES = new Set<string>(["timeout", "unreachable", "rejected", "auth", "config", "other"]);

export function hasRawReason(errorKind: string): boolean {
  return PEER_FAILURES.has(errorKind);
}

/** 一组里前几个对象：实体键（命名空间/类型/名字）写成「类型 命名空间/名字」，域名原样；没列完的末尾写 … */
export function groupTargetsText(keys: string, count: number, types: Record<string, string>): string {
  const names = keys.split(",").map((key) => {
    const [ns, type, ...rest] = key.split("/");
    if (type === undefined || rest.length === 0) return key;
    const name = rest.join("/");
    return `${types[type] ?? type} ${ns === "_cluster" ? name : `${ns}/${name}`}`;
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
  /** 改动类型 → 话 */
  planChanges?: Record<string, string>;
}

/**
 * 发送记录的标题：有代码时按语言文件写成句子（参数由后端给），改版前的旧记录或不认识的代码照原文。
 * paramTexts：某个参数的取值 → 话（如 type 按主体类型、reason 按 K8s 事件原因），没列到的原样
 */
export function deliveryTitleText(
  d: Pick<NotifyDelivery, "alertTitle" | "title">,
  titles: Record<string, string>,
  paramTexts: Record<string, Record<string, string>> = {},
  extras: DeliveryTitleExtras = {},
): string {
  const template = d.title ? titles[d.title.code] : undefined;
  if (!d.title || !template) return d.alertTitle;
  const raw = d.title.params;
  const params: Record<string, string> = Object.fromEntries(Object.entries(raw).map(([k, v]) => [k, paramTexts[k]?.[v] ?? v]));
  if (raw.targetKeys) params.targets = groupTargetsText(raw.targetKeys, Number(raw.count), paramTexts.type ?? {});
  if (PROBLEM_TITLES.has(d.title.code) && extras.problem) params.problem = extras.problem(raw.signal ?? "", raw.cause ?? "");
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
