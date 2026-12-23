"use client";

/**
 * 每页顶上那句结论：后端给代码与参数，这里按 t.ui.insight 的模板拼成句子（粗体那句 + 补充句 + 右侧按钮）。
 * 这一行不消失：后端说还没有结论（404）时写「还说不出」，没取到写没取到并给重试；读不懂时只有这一行写没取到，下面照常。
 */
import { Fragment } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { Insight, InsightAction } from "@/api/insight";
import { useI18n } from "@/i18n/context";
import { isUnreadable } from "@/lib/unreadable";
import { isNotFound, viewErrorCode } from "@/lib/view-error";
import { useConnectionStore } from "@/store/connectionStore";
import { fill } from "@/ui/format/template";
import { Btn, Skeleton } from "@/ui/primitives/basic";
import { AiLine } from "@/ui/primitives/layout";
import { parseResourceRef, paths } from "@/ui/paths";
import { BlockBoundary } from "@/ui/states/BlockBoundary";
import { usePhraseText } from "./usePhraseText";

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
    case "view_map":
      return paths.serviceMap();
    case "view_incident":
      return action.target.ref ? paths.incident(action.target.ref) : null;
    case "view_slo":
      return action.target.ref ? paths.slo(action.target.ref) : null;
    case "view_error":
      return action.target.ref ? paths.error(action.target.ref) : null;
    case "view_service": {
      const svc = parseResourceRef(action.target.ref);
      return svc && svc.namespace ? paths.service(svc.namespace, svc.name) : null;
    }
    case "view_ai_call": {
      // ref = 服务/traceId/spanId
      const [service, traceId, spanId] = action.target.ref.split("/");
      return service && traceId && spanId ? paths.aiCall(traceId, spanId, service) : null;
    }
  }
}

/** 没取到那句结论 */
function InsightFailed({ className, retry }: { className: string; retry: () => void }) {
  const { t } = useI18n();
  return (
    <AiLine className={className} action={<Btn small onClick={retry}>{t.ui.common.retry}</Btn>}>
      {t.ui.insight.loadFailed}
    </AiLine>
  );
}

export function InsightLine({ query, className = "c12" }: { query: UseQueryResult<Insight>; className?: string }) {
  return (
    <BlockBoundary notice={(retry) => <InsightFailed className={className} retry={retry} />}>
      <InsightState query={query} className={className} />
    </BlockBoundary>
  );
}

function InsightState({ query, className }: { query: UseQueryResult<Insight>; className: string }) {
  const { t } = useI18n();
  const down = useConnectionStore((st) => st.down);
  if (query.isPending) {
    return (
      <AiLine className={className}>
        <Skeleton width="60%" />
      </AiLine>
    );
  }
  if (!query.data) {
    if (isUnreadable(query.error)) throw query.error; // 由外面的 BlockBoundary 接
    if (down) return <AiLine className={className}>{t.ui.states.connection.title}</AiLine>;
    if (!isNotFound(query.error) && viewErrorCode(query.error) !== "no_snapshot") return <InsightFailed className={className} retry={() => void query.refetch()} />;
    return <AiLine className={className}>{t.ui.insight.unavailable}</AiLine>;
  }
  return <InsightView insight={query.data} className={className} />;
}

/** 已经拿到的一句结论（随别的接口一起给的，如运行时、AI 应用） */
export function InsightView({ insight, className = "c12" }: { insight: Insight; className?: string }) {
  const { t } = useI18n();
  const ti = t.ui.insight;
  const text = usePhraseText();
  const actions = insight.actions
    .map((a) => ({ a, href: insightActionHref(a) }))
    .filter((x): x is { a: InsightAction; href: string } => x.href !== null);
  return (
    <AiLine
      className={className}
      action={actions.map(({ a, href }) => (
        <Btn key={a.code + a.target.ref} small href={href}>
          {a.target.name ? fill(ti.actions.view_incident_named, { name: a.target.name }) : fill(ti.actions[a.code], { ref: a.target.ref })}
        </Btn>
      ))}
    >
      <b>{text(insight.headline)}</b>
      {insight.detail.map((p, i) => (
        <Fragment key={i}>
          {t.ui.join.sentence}
          <span>{text(p)}</span>
        </Fragment>
      ))}
    </AiLine>
  );
}
