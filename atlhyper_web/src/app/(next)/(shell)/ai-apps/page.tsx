"use client";

/**
 * AI 应用（/ai-apps）：集群里哪些服务在调用大模型，包括 AtlHyper 自己。
 * 汇总与按用途是聚合（访客可看）；最近的调用要 traces.read；AtlHyper 自己的预算要 ai.settings.read。时间范围跟顶栏。
 */
import { useState } from "react";
import { deviceTimeZone } from "@/ui/format/time";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { aiBudgetsQuery } from "@/queries/ai-settings";
import { genaiCallsQuery, genaiUsesQuery } from "@/queries/genai";
import { windowRangeOf } from "@/ui/hooks/windowRange";
import { UsesOverview } from "@/ui/ai-apps/UsesOverview";
import { BudgetCard, CallsCard, UsesTable } from "@/ui/ai-apps/UsesTables";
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
  // 筛选：服务、模型（可选项随接口给，不受筛选影响）；「最近的调用」跟着服务筛
  const [service, setService] = useState("");
  const [model, setModel] = useState("");
  const [tz] = useState(deviceTimeZone);
  const uses = useQuery(genaiUsesQuery(clusterId, win, { service, model }, tz));
  const calls = useQuery(genaiCallsQuery(clusterId, win, service, "", ready && can("traces.read")));
  const budgets = useQuery(aiBudgetsQuery(ready && can("ai.settings.read")));
  return (
    <main className="content">
      <PageHeader
        className="c12"
        title={a.title}
        desc={a.desc}
        actions={
          <div className="row wrap">
            <select className="input sel" value={service} onChange={(e) => setService(e.target.value)} aria-label={a.filterService}>
              <option value="">{a.allServices}</option>
              {(uses.data?.services ?? []).map((o) => (
                <option key={o.name} value={o.name}>{`${o.name}（${o.calls}）`}</option>
              ))}
            </select>
            <select className="input sel" value={model} onChange={(e) => setModel(e.target.value)} aria-label={a.filterModel}>
              <option value="">{a.allModels}</option>
              {(uses.data?.models ?? []).map((o) => (
                <option key={o.name} value={o.name}>{`${o.name}（${o.calls}）`}</option>
              ))}
            </select>
          </div>
        }
      />
      {uses.data ? (
        <>
          <UsesOverview uses={uses.data} />
          <UsesTable uses={uses.data} />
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
