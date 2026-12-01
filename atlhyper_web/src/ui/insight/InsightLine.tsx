"use client";

/**
 * 每页顶上那句结论：后端给代码与参数，这里按 t.ui.insight 的模板拼成句子（粗体那句 + 补充句 + 右侧按钮）。
 * 取不到（集群还没数据、出错）时照样占位，说「还说不出结论」，不让这一行消失。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { Insight, InsightAction, InsightPhrase } from "@/api/insight";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Btn, Skeleton } from "@/ui/primitives/basic";
import { AiLine } from "@/ui/primitives/layout";
import { parseResourceRef, paths } from "@/ui/paths";

type Params = Record<string, string | number>;

/** 按钮去哪儿；目标页还没做出来的返回 null（不显示这个按钮） */
export function insightActionHref(action: InsightAction): string | null {
  switch (action.code) {
    case "view_node":
      return paths.node(action.target.ref);
    case "view_capacity":
      return paths.capacity();
    case "view_pod": {
      const open = parseResourceRef(action.target.ref);
      return open ? paths.resources("pod", open) : null;
    }
  }
}

export function InsightLine({ query, className = "c12" }: { query: UseQueryResult<Insight>; className?: string }) {
  const { t } = useI18n();
  const ti = t.ui.insight;
  if (query.isPending) {
    return (
      <AiLine className={className}>
        <Skeleton width="60%" />
      </AiLine>
    );
  }
  if (!query.data) return <AiLine className={className}>{ti.unavailable}</AiLine>;

  const text = (p: InsightPhrase) => {
    const params = { ...(p.params as Params) };
    // 部件代码换成文字（只做展示映射）
    if (typeof params.part === "string") params.part = ti.parts[params.part] ?? params.part;
    if (typeof params.issue === "string") params.issue = ti.issues[params.issue] ?? params.issue;
    return fill(ti.codes[p.code], params);
  };
  const actions = query.data.actions
    .map((a) => ({ a, href: insightActionHref(a) }))
    .filter((x): x is { a: InsightAction; href: string } => x.href !== null);
  return (
    <AiLine
      className={className}
      action={actions.map(({ a, href }) => (
        <Btn key={a.code + a.target.ref} small href={href}>
          {fill(ti.actions[a.code], { ref: a.target.ref })}
        </Btn>
      ))}
    >
      <b>{text(query.data.headline)}</b>
      {query.data.detail.map((p, i) => (
        <span key={i}>{text(p)}</span>
      ))}
    </AiLine>
  );
}
