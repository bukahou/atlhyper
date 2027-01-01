"use client";

/**
 * 一起事件（/incidents/{id}）：标题就是出了什么事；左边「为什么」「怎么传开的」，右边要人做的 —— 等批准的方案、「怎么办」。
 * 右边没有内容时不占地方，左边铺满；窄屏上下排，有方案在等人时它排在「为什么」前面。
 * 下面是最说明问题的一两块证据；经过、怎么查的、以前出过同样的事、影响范围、复盘等默认收起。
 * 数据不完整、归到源头下、计划内转成正常故障这几条提示在标题下面
 */
import { subjectNameOf } from "@/lib/incident/object-name";
import { useState } from "react";
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import type { IncidentDetail } from "@/api/aiops";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useI18n } from "@/i18n/context";
import { investigationStateOf, mainKind } from "@/lib/incident/page";
import { todoOf, waitingPlans } from "@/lib/incident/todo";
import { incidentChainQuery, incidentDetailQuery, investigationQuery } from "@/queries/aiops";
import { plansQuery } from "@/queries/plans";
import { useNow } from "@/ui/hooks/useNow";
import { isActive } from "@/lib/incident/format";
import { paths } from "@/lib/paths";
import { Btn } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { isNotFound } from "@/lib/view-error";
import { useCrumbs } from "@/ui/shell/crumbs";
import { BlockBoundary } from "@/ui/states/BlockBoundary";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { EvidenceGapsBar } from "./EvidenceGapsBar";
import { ExpectedBar } from "./ExpectedBar";
import { IncidentHead } from "./IncidentHead";
import { IncidentRootBar } from "./spread/IncidentRootBar";
import { MoreFolds } from "./MoreFolds";
import { hasPlans, needsEyes, PlansCard } from "./plans/PlansCard";
import { ProofCards } from "./cause/ProofCards";
import { SPREAD_ANCHOR, SpreadCard, useNamedLane } from "./spread/SpreadCard";
import { TodoCard } from "./plans/TodoCard";
import { WhyCard } from "./cause/WhyCard";

export function IncidentDetailPage() {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const id = decodeURIComponent(useParams<{ id: string }>().id ?? "");
  const query = useQuery(incidentDetailQuery(id));
  const x = query.data;
  useCrumbs([{ label: s.crumb, href: paths.incidents() }, { label: x ? subjectNameOf(x, t.ui.what) : id }]);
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
  const listed = plans.data?.plans ?? [];
  const todo = todoOf(x, done, listed);
  const planned = allowed && hasPlans(plans);
  // 要人看、要人批的方案整张展开，很高；只剩做完了的几行时横着放，不占右边一栏
  const tall = planned && (plans.isError || listed.some(needsEyes) || (plans.data?.leftover.length ?? 0) > 0);
  const acts = planned || !todo.empty;
  const layout = ["if-lay c12", acts ? "acts" : "", tall || !todo.empty ? "split" : "", tall ? "tall" : "", waitingPlans(listed).length > 0 ? "waiting" : ""].filter(Boolean).join(" ");
  const [lane, setLane] = useState<string | null>(useNamedLane());
  const seeLane = (key: string) => {
    setLane(key);
    document.getElementById(SPREAD_ANCHOR)?.scrollIntoView({ block: "start" });
  };
  return (
    <main className="content">
      <IncidentHead x={x} chain={chain.data} now={now} />
      <EvidenceGapsBar detail={x} now={now} />
      <IncidentRootBar detail={x} />
      {kind !== "planned" && <ExpectedBar detail={x} now={now} />}
      <div className={layout}>
        <div className="if-a"><BlockBoundary><WhyCard x={x} kind={kind} investigation={investigation} chain={chain.data} now={now} nothingToDo={!acts} onSeeLane={seeLane} /></BlockBoundary></div>
        {acts && (
          <div className="if-b">
            {planned && <PlansCard query={plans} recovered={!isActive(x.state)} />}
            <BlockBoundary><TodoCard x={x} todo={todo} investigation={done} now={now} /></BlockBoundary>
          </div>
        )}
        <div className="if-c"><BlockBoundary><SpreadCard incidentId={id} clusterId={x.clusterId} query={chain} picked={lane} onPick={setLane} /></BlockBoundary></div>
      </div>
      <div className="if-proof c12"><BlockBoundary><ProofCards x={x} chain={chain.data} investigation={done} now={now} /></BlockBoundary></div>
      <MoreFolds x={x} investigation={investigation.data} chain={chain} now={now} />
    </main>
  );
}
