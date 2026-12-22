"use client";

/**
 * AI 应用（/ai-apps）：集群里哪些服务在调用大模型，包括 AtlHyper 自己。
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
import { UsesOverview } from "@/ui/ai-apps/UsesOverview";
import { ToolsTable } from "@/ui/ai-apps/ToolsTable";
import { BudgetCard, CallsCard, NotInstrumented, UsesTable } from "@/ui/ai-apps/UsesTables";
import { useUiRange } from "@/ui/hooks/useUiRange";
import { PageHeader } from "@/ui/primitives/layout";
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
  return (
    <main className="content">
      <PageHeader
        className="c12"
        title={a.title}
        desc={a.desc}
        actions={
          <div className="row wrap">
            <select
              className="input sel"
              value={String(pickedIndex)}
              onChange={(e) => {
                const o = serviceOptions[Number(e.target.value)];
                setFilter((f) => ({ ...f, namespace: o?.namespace ?? "", service: o?.name ?? "", env: o ? o.environment : undefined }));
              }}
              aria-label={a.filterService}
            >
              <option value="-1">{a.allServices}</option>
              {serviceOptions.map((o, i) => {
                const tag = distinguishText(o, t.ui.services);
                return (
                  <option key={`${i}`} value={String(i)}>
                    {fill(tag ? a.optionTagged : a.option, { name: o.name, tag, calls: o.calls })}
                  </option>
                );
              })}
            </select>
            <select className="input sel" value={filter.model} onChange={(e) => setFilter((f) => ({ ...f, model: e.target.value }))} aria-label={a.filterModel}>
              <option value="">{a.allModels}</option>
              {(uses.data?.models ?? []).map((o) => (
                <option key={o.name} value={o.name}>{fill(a.option, { name: o.name, calls: o.calls })}</option>
              ))}
            </select>
          </div>
        }
      />
      {uses.data ? (
        <>
          <UsesOverview uses={uses.data} />
          {uses.data.instrumented ? <UsesTable uses={uses.data} /> : <NotInstrumented />}
          {/* 旧版主控不给这一项（前端先更新的那一会儿）：不出这一栏 */}
          {uses.data.tools && <ToolsTable uses={uses.data} />}
        </>
      ) : (
        <section className="card c12">
          <QueryBlock query={uses} requireCluster>
            {() => null}
          </QueryBlock>
        </section>
      )}
      <BudgetCard budgets={budgets} />
      <CallsCard calls={calls} />
      <p className="c12 xs mut2">{a.source}</p>
    </main>
  );
}
