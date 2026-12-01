"use client";

/**
 * AI 应用（/next/ai-apps）：集群里哪些服务在调用大模型，包括 AtlHyper 自己。
 * 汇总与按用途是聚合（访客可看）；最近的调用要 traces.read；AtlHyper 自己的预算要 ai.settings.read。时间范围跟顶栏。
 */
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
  const uses = useQuery(genaiUsesQuery(clusterId, win));
  const calls = useQuery(genaiCallsQuery(clusterId, win, "", "", ready && can("traces.read")));
  const budgets = useQuery(aiBudgetsQuery(ready && can("ai.settings.read")));
  return (
    <main className="content">
      <PageHeader className="c12" title={a.title} desc={a.desc} />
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
