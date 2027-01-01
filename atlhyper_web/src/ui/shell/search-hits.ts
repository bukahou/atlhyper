/**
 * ⌘K 搜索结果 → 面板里的一行（纯函数：按种类选图标、生成地址、套第二行的文案）
 */
import type { SearchHit } from "@/api/search";
import type { IconName } from "@/ui/primitives/icons";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";

export interface SearchCopy {
  service: string;
  pod: string;
  node: string;
  nodeNotReady: string;
  workload: string;
  ingress: string;
  middleware: string;
  incident: string;
  incidentPlanned: string;
  error: string;
  /** 调用别人出的错、没有 traces.read：不带被调的路径 */
  errorCall: string;
}

const ICON: Record<SearchHit["kind"], IconName> = { service: "svc", pod: "chip", node: "server", workload: "graph", ingress: "globe", middleware: "database", incident: "alert", error: "err" };

export function hitHref(h: SearchHit): string {
  const e = h.entity;
  switch (h.kind) {
    case "service":
      return paths.service(e.namespace, e.name);
    case "pod":
    case "workload":
      return paths.resources(e.resourceKind, { namespace: e.namespace, name: e.name });
    case "node":
      return paths.node(e.name);
    case "ingress":
      return paths.slo(e.name);
    case "middleware":
      return paths.middleware(e.id);
    case "incident":
      return paths.incident(e.id);
    case "error":
      return paths.error(e.id);
  }
}

export function hitIcon(h: SearchHit): IconName {
  return ICON[h.kind];
}

/** 第二行：code 选模板，params 填进去；节点按是否就绪选两句之一，事件与工作负载的状态 / 类型由调用方换成文案 */
export function hitSubtitle(
  h: SearchHit,
  copy: SearchCopy,
  label: { state: (s: string) => string; kind: (k: string) => string; podStatus: (reason: string, phase: string) => string },
): string {
  const p = h.subtitle.params;
  switch (h.subtitle.code) {
    case "node":
      return p.ready === "false" ? copy.nodeNotReady : copy.node;
    case "workload":
      return fill(copy.workload, { ...p, kind: label.kind(p.kind ?? "") });
    case "incident":
      // expected = 现在按计划内的中断算（后端判）
      return fill(p.expected === "true" ? copy.incidentPlanned : copy.incident, { ...p, state: label.state(p.state ?? "") });
    case "pod":
      // 状态与 Pod 清单同一张文案表：有故障原因写原因，否则写阶段（不显示 K8s 原文）
      return fill(copy.pod, { namespace: p.namespace ?? "", status: label.podStatus(p.reason ?? "", p.phase ?? "") });
    default:
      return fill(copy[h.subtitle.code], p);
  }
}

/** 输入的字与页面的名字完全相同（不分大小写）时默认选中那一页；names 是这一页的几种叫法 */
export function defaultPage(q: string, pages: { key: string; names: string[] }[]): string | null {
  const needle = q.trim().toLowerCase();
  return pages.find((p) => p.names.some((n) => n.toLowerCase() === needle))?.key ?? null;
}

/** 名字就是对象自己的那几种；事件、错误的名字是它的主体的，只按编号认 */
const NAMED_KINDS: ReadonlySet<SearchHit["kind"]> = new Set(["service", "workload", "pod", "node", "ingress", "middleware"]);

/**
 * 按输入的字默认选中哪个对象：编号或名字完全相同的优先，其次名字以它开头的第一个；都没有时为 null（照旧选「问 AtlHyper」）。
 * 一句话里带着名字（比名字长）是在提问，不选对象
 */
export function defaultHit(q: string, hits: SearchHit[]): SearchHit | null {
  const needle = q.trim().toLowerCase();
  if (!needle) return null;
  const named = hits.filter((h) => NAMED_KINDS.has(h.kind));
  const names = (h: SearchHit) => [h.label.toLowerCase(), h.entity.name.toLowerCase()];
  return (
    hits.find((h) => h.entity.id !== "" && h.entity.id.toLowerCase() === needle) ??
    named.find((h) => names(h).includes(needle)) ??
    named.find((h) => names(h).some((n) => n.startsWith(needle))) ??
    null
  );
}
