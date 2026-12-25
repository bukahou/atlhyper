"use client";

/**
 * 一起事件（/incidents/{id}）：标题就是出了什么事；第一排左边「为什么」、右边「怎么办」；下面是能执行的改动、怎么传开的、
 * 最说明问题的一两块证据；经过、怎么查的、以前出过同样的事、影响范围、复盘等默认收起。
 * 数据不完整、归到源头下、计划内转成正常故障这几条提示在标题下面
 */
import { useState } from "react";
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import type { IncidentDetail } from "@/api/aiops";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useI18n } from "@/i18n/context";
import { investigationStateOf, mainKind } from "@/lib/incident/page";
import { incidentChainQuery, incidentDetailQuery, investigationQuery } from "@/queries/aiops";
import { plansQuery } from "@/queries/plans";
import { useNow } from "@/ui/hooks/useNow";
import { isActive } from "@/ui/incidents/format";
import { paths } from "@/ui/paths";
import { Btn } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { isNotFound } from "@/lib/view-error";
import { useCrumbs } from "@/ui/shell/crumbs";
import { BlockBoundary } from "@/ui/states/BlockBoundary";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { EvidenceGapsBar } from "./_parts/EvidenceGapsBar";
import { ExpectedBar } from "./_parts/ExpectedBar";
import { IncidentHead } from "./_parts/IncidentHead";
import { IncidentRootBar } from "./_parts/IncidentRootBar";
import { MoreFolds } from "./_parts/MoreFolds";
import { PlansCard } from "./_parts/PlansCard";
import { ProofCards } from "./_parts/ProofCards";
import { SPREAD_ANCHOR, SpreadCard, useNamedLane } from "./_parts/SpreadCard";
import { TodoCard } from "./_parts/TodoCard";
import { WhyCard } from "./_parts/WhyCard";

export default function IncidentDetailPage() {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const id = decodeURIComponent(useParams<{ id: string }>().id ?? "");
  const query = useQuery(incidentDetailQuery(id));
  const x = query.data;
  useCrumbs([{ label: s.crumb, href: paths.incidents() }, { label: x?.subjectName ?? id }]);
  const notFound = !x && isNotFound(query.error);

  if (notFound) {
    return (
      <main className="content">
        <Card className="c12">
          <Empty>{s.detail.notFound}</Empty>
          <div className="card-bd">
            <Btn small href={paths.incidents()}>{s.title}</Btn>
          </div>
        </Card>
      </main>
    );
  }
  if (!x) {
    return (
      <main className="content">
        <Card className="c12">
          <QueryBlock query={query}>{() => null}</QueryBlock>
        </Card>
      </main>
    );
  }
  return <IncidentBody id={id} x={x} />;
}

function IncidentBody({ id, x }: { id: string; x: IncidentDetail }) {
  const now = useNow(60_000);
  const can = useCan();
  const canRead = can("ai.analyze");
  const ready = useSessionReady();
  const investigation = useQuery(investigationQuery(id, ready && canRead));
  const chain = useQuery(incidentChainQuery(id));
  const allowed = can("commands.read");
  const plans = useQuery({ ...plansQuery(x.clusterId, id), enabled: allowed });
  const kind = mainKind(x, investigationStateOf(investigation.data, x.investigationState), canRead);
  const done = investigation.data?.status === "done" ? investigation.data : undefined;
  const [lane, setLane] = useState<string | null>(useNamedLane());
  const seeLane = (key: string) => {
    setLane(key);
    document.getElementById(SPREAD_ANCHOR)?.scrollIntoView({ block: "start" });
  };
  return (
    <main className="content if-page">
      <IncidentHead x={x} chain={chain.data} chainPending={chain.isPending} now={now} />
      <EvidenceGapsBar detail={x} now={now} />
      <IncidentRootBar detail={x} />
      {kind !== "planned" && <ExpectedBar detail={x} now={now} />}
      <BlockBoundary card="c8"><WhyCard x={x} kind={kind} investigation={investigation} chain={chain.data} now={now} onSeeLane={seeLane} /></BlockBoundary>
      <BlockBoundary card="c4"><TodoCard x={x} kind={kind} investigation={done} plans={allowed ? (plans.data?.plans ?? []) : []} now={now} /></BlockBoundary>
      {allowed && <PlansCard query={plans} recovered={!isActive(x.state)} />}
      <BlockBoundary card="c12"><SpreadCard incidentId={id} clusterId={x.clusterId} query={chain} picked={lane} onPick={setLane} /></BlockBoundary>
      <BlockBoundary card="c12"><ProofCards x={x} chain={chain.data} investigation={done} now={now} /></BlockBoundary>
      <MoreFolds x={x} investigation={investigation.data} chain={chain} now={now} />
    </main>
  );
}
