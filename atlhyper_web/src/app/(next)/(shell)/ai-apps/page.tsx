"use client";

/**
 * AI 应用（/ai-apps）：集群里哪些服务在调用大模型，包括 AtlHyper 自己。先是花了多少、失败几次、慢不慢，再是清单；
 * 这段时间没有调用时只有一句话和最近一次是什么时候。
 * 汇总与按用途是聚合（访客可看）；最近的调用要 traces.read；AtlHyper 自己的预算要 ai.settings.read。时间范围跟顶栏。
 */
import { useState } from "react";
import { deviceTimeZone } from "@/ui/format/time";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { distinguishText } from "@/ui/services/distinguish";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { aiBudgetsQuery } from "@/queries/ai-settings";
import type { GenAIFilter } from "@/api/genai";
import { genaiCallsQuery, genaiUsesQuery } from "@/queries/genai";
import { windowRangeOf } from "@/ui/hooks/windowRange";
import { DailyTokens, UsesFigures } from "@/ui/ai-apps/UsesOverview";
import { ToolsTable } from "@/ui/ai-apps/ToolsTable";
import { BudgetCard, CallsCard, NotInstrumented, UsesTable } from "@/ui/ai-apps/UsesTables";
import { useUiRange } from "@/ui/hooks/useUiRange";
import { InsightView } from "@/ui/insight/InsightLine";
import { FilterBar } from "@/ui/primitives/FilterBar";
import { Hint } from "@/ui/primitives/Hint";
import { useCrumbs } from "@/ui/shell/crumbs";
import { QueryBlock } from "@/ui/states/QueryBlock";

export default function AIAppsPage() {
  const { t } = useI18n();
  const a = t.ui.aiApps;
  useCrumbs([{ label: a.crumb }]);
  const { clusterId } = useCurrentCluster();
  const can = useCan();
  const ready = useSessionReady();
  const [range] = useUiRange();
  const win = windowRangeOf(range);
  // 筛选：服务（命名空间 + 服务）、模型（可选项随接口给，不受筛选影响）；「最近的调用」与汇总同一套筛选
  const [filter, setFilter] = useState<GenAIFilter>({ namespace: "", service: "", model: "" });
  const [tz] = useState(deviceTimeZone);
  const uses = useQuery(genaiUsesQuery(clusterId, win, filter, tz));
  const calls = useQuery(genaiCallsQuery(clusterId, win, filter, "", ready && can("traces.read")));
  // 服务的下拉：几项、哪项是当前筛的、同名的怎么标都由后端给（当前筛的服务这段时间没调用时后端也列出）
  const serviceOptions = uses.data?.services ?? [];
  const pickedIndex = filter.service ? serviceOptions.findIndex((o) => o.selected) : -1;
  const budgets = useQuery(aiBudgetsQuery(ready && can("ai.settings.read")));
  const d = uses.data;
  const quiet = d?.summary.calls === 0;
  const groups = [
    {
      key: "service",
      label: a.filterService,
      value: String(pickedIndex),
      options: [
        { value: "-1", label: a.allServices },
        ...serviceOptions.map((o, i) => {
          const tag = distinguishText(o, t.ui.services);
          return { value: String(i), label: fill(tag ? a.optionTagged : a.option, { name: o.name, tag, calls: o.calls }) };
        }),
      ],
      onChange: (v: string) => {
        const o = serviceOptions[Number(v)];
        setFilter((f) => ({ ...f, namespace: o?.namespace ?? "", service: o?.name ?? "", env: o ? o.environment : undefined }));
      },
      as: "select" as const,
      picked: filter.service !== "",
    },
    {
      key: "model",
      label: a.filterModel,
      value: filter.model,
      options: [{ value: "", label: a.allModels }, ...(d?.models ?? []).map((o) => ({ value: o.name, label: fill(a.option, { name: o.name, calls: o.calls }) }))],
      onChange: (model: string) => setFilter((f) => ({ ...f, model })),
      as: "select" as const,
      picked: filter.model !== "",
    },
    // 只有一个可选的筛了也一样，不占地方；正筛着的一直留着，好放开
  ].filter((g) => g.picked || g.options.length > 2);
  return (
    <main className="content wide">
      <div className="c12 log-head">
        <h1>{a.title}</h1>
        <Hint>
          <p>{a.desc}</p>
          <p>{a.tokensNote}</p>
          <p>{a.source}</p>
        </Hint>
      </div>
      {/* 那句结论与「看这一次」由后端给：没有调用时只有它，写明最近一次是什么时候 */}
      {d && <InsightView insight={d.insight} />}
      <FilterBar groups={groups} />
      {!d && (
        <section className="card c12">
          <QueryBlock query={uses} range={range} requireCluster>
            {() => null}
          </QueryBlock>
        </section>
      )}
      {/* 汇总没取到时，最近的调用照列 */}
      {!d && uses.isError && <CallsCard calls={calls} />}
      {d && !d.instrumented && <NotInstrumented />}
      {d && !quiet && (
        <>
          <UsesFigures uses={d} />
          <UsesTable uses={d} />
          <CallsCard calls={calls} />
          <DailyTokens uses={d} />
          {/* 旧版主控不给这一项（前端先更新的那一会儿）：不出这一栏 */}
          {d.tools?.unused && <ToolsTable uses={d} />}
        </>
      )}
      <BudgetCard budgets={budgets} />
    </main>
  );
}
