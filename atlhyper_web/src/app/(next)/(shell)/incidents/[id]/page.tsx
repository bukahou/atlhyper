"use client";

/**
 * 一起事件（/incidents/{id}）：第一屏是主卡（原因、怎么改、接下来做什么）与侧卡（恢复没有、影响、处理人）；
 * 下面是故障链（先列有问题的几环，点一环看证据）、查到了什么、时间线；复盘、调查过程、证据等默认收起。
 * 数据不完整、归到源头下、计划内转成正常故障这几条提示在最上面
 */
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import type { IncidentDetail } from "@/api/aiops";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useI18n } from "@/i18n/context";
import { investigationStateOf, isTall, mainKind } from "@/lib/incident/page";
import { incidentChainQuery, incidentDetailQuery, investigationQuery } from "@/queries/aiops";
import { useNow } from "@/ui/hooks/useNow";
import { isActive, isPlanned } from "@/ui/incidents/format";
import { paths } from "@/ui/paths";
import { Btn } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { isNotFound } from "@/lib/view-error";
import { useCrumbs } from "@/ui/shell/crumbs";
import { BlockBoundary } from "@/ui/states/BlockBoundary";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { EvidenceGapsBar } from "./_parts/EvidenceGapsBar";
import { ExpectedBar } from "./_parts/ExpectedBar";
import { FoundCard } from "./_parts/FoundCard";
import { IncidentChainCard } from "./_parts/IncidentChainCard";
import { IncidentHead } from "./_parts/IncidentHead";
import { IncidentRootBar } from "./_parts/IncidentRootBar";
import { IncidentTimelineCard } from "./_parts/IncidentTimelineCard";
import { MainCard } from "./_parts/MainCard";
import { MoreFolds } from "./_parts/MoreFolds";
import { MemoryFillingCard } from "./_parts/MemoryFillingCard";
import { NewUsualBar } from "./_parts/NewUsualBar";
import { SideCard } from "./_parts/SideCard";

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
  const canRead = useCan()("ai.analyze");
  const ready = useSessionReady();
  const investigation = useQuery(investigationQuery(id, ready && canRead));
  const chain = useQuery(incidentChainQuery(id));
  const kind = mainKind(x, investigationStateOf(investigation.data, x.investigationState), canRead);
  const findings = investigation.data?.status === "done" && investigation.data.structured ? investigation.data.findings : null;
  // 没有结论的主卡比侧卡矮：时间线接在它下面，不留一大片空白
  const short = !isTall(kind) && !findings;
  const timeline = (className: string) => <IncidentTimelineCard query={chain} own={x.timelineView} planned={isPlanned(x)} now={now} className={className} />;
  return (
    <main className="content if-page">
      <IncidentHead x={x} now={now} />
      <EvidenceGapsBar detail={x} now={now} />
      <IncidentRootBar detail={x} />
      <NewUsualBar x={x} now={now} />
      {kind !== "planned" && <ExpectedBar detail={x} now={now} />}
      {/* 单独一行：侧卡随滚动停住时只在这一行里，不压到下面各段 */}
      <div className="if-row">
        <div className="if-left">
          <BlockBoundary card="">
            <MainCard x={x} kind={kind} investigation={investigation} chain={chain.data} now={now} />
          </BlockBoundary>
          {short && timeline("if-after")}
        </div>
        <BlockBoundary card="ed-side if-side">
          <SideCard x={x} chain={chain} now={now} />
        </BlockBoundary>
      </div>
      <MemoryFillingCard x={x} now={now} />
      <IncidentChainCard id={id} live={isActive(x.state) && !x.clearing} />
      {findings && <FoundCard f={findings} />}
      {!short && timeline("c12")}
      <MoreFolds x={x} investigation={investigation.data} now={now} />
    </main>
  );
}
