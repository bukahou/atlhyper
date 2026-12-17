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
import type { GenAIFilter } from "@/api/genai";
import { genaiCallsQuery, genaiUsesQuery } from "@/queries/genai";
import { windowRangeOf } from "@/ui/hooks/windowRange";
import { UsesOverview } from "@/ui/ai-apps/UsesOverview";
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
  // 服务的下拉（同名服务几个命名空间 / 环境各一项，由后端给）；当前筛的服务这段时间可能没调用，也留在下拉里
  const listed = uses.data?.services ?? [];
  const sameAsFilter = (o: { namespace: string; name: string; environment: string }) => o.namespace === filter.namespace && o.name === filter.service && (filter.env === undefined || o.environment === filter.env);
  const serviceOptions = [...listed, ...(filter.service && !listed.some(sameAsFilter) ? [{ namespace: filter.namespace, name: filter.service, environment: filter.env ?? "", calls: 0 }] : [])];
  const pickedIndex = filter.service ? serviceOptions.findIndex(sameAsFilter) : -1;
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
              {serviceOptions.map((o, i) => (
                <option key={`${i}`} value={String(i)}>{`${o.namespace}/${o.name}${o.environment ? ` · ${o.environment}` : ""}（${o.calls}）`}</option>
              ))}
            </select>
            <select className="input sel" value={filter.model} onChange={(e) => setFilter((f) => ({ ...f, model: e.target.value }))} aria-label={a.filterModel}>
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
          {uses.data.instrumented ? <UsesTable uses={uses.data} /> : <NotInstrumented />}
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
