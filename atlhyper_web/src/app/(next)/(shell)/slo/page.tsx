"use client";

/**
 * SLO（/slo?host=）：四个数、对外入口表（7 天状态条由后端按目标判）、选中入口的错误预算 / 延迟分布 / 响应结果。
 * 没点名时选预算最紧的入口；点表里一行后滚到它的详情。
 * 四个数与表里和目标比的数按各入口的目标窗口（后端算，不随顶栏变）；曲线与分布按顶栏的查看窗口（后端按时间范围选预先算好的一档，
 * 对不上时页头写明显示的是哪一档；页面其余 SLO 查询都用这一档）。页头把两个窗口都写明。
 */
import { useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { DomainSLOV2 } from "@/types/slo";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { sloDomainsForRangeQuery } from "@/queries/observe-slo";
import { sloInsightQuery } from "@/queries/insight";
import { MissingReason } from "@/ui/environment/MissingReason";
import { InsightLine } from "@/ui/insight/InsightLine";
import { fill } from "@/ui/format/template";
import { useEnvGroup } from "@/ui/hooks/useEnvGroup";
import { uiRangeParams, useUiRange } from "@/ui/hooks/useUiRange";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { selectedDomain, targetSpanText } from "@/ui/slo/budget";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { DomainDetail } from "./_parts/DomainDetail";
import { DomainsTable } from "@/ui/slo/DomainsTable";
import { splitQuiet } from "@/ui/slo/quiet";
import { SloStats } from "./_parts/SloStats";
import { ProbesCard } from "./_parts/ProbesCard";
import { BlockBoundary } from "@/ui/states/BlockBoundary";

/** 选中入口的详情从这里开始（点表里一行后滚到这里） */
const DETAIL_ID = "slo-domain-detail";

export default function SloPage() {
  const { t } = useI18n();
  const s = t.ui.slo;
  useCrumbs([{ label: s.crumb }]);
  const router = useRouter();
  const host = useSearchParams().get("host") ?? "";
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const envGroup = useEnvGroup();
  const query = useQuery(sloDomainsForRangeQuery(clusterId, uiRangeParams(range), envGroup));
  const window = query.data?.window ?? "";
  const note = query.data?.windowNote ? s.windowNote[query.data.windowNote] : "";
  const windowName = s.windows[window] ?? window;
  const insight = useQuery(sloInsightQuery(clusterId, envGroup));
  const domains = query.data?.domains ?? [];
  // 没点名时默认选预算最紧的（后端在有数据的入口里挑）
  const selected = selectedDomain(domains, host, query.data?.summary.tightestBudget?.host);
  const windowDays = query.data?.summary.windowDays ?? 0;
  const basis = query.data ? fill(s.basis, { target: targetSpanText(windowDays, s.targetSpan) }) : "";
  return (
    <main className="content">
      <PageHeader
        className="c12"
        title={s.title}
        desc={`${s.desc}${window ? ` ${basis}${t.ui.join.sentence}${fill(s.window, { window: windowName })}${note}` : ""}`}
      />
      <InsightLine query={insight} />
      <BlockBoundary card="c12"><SloStats summary={query.data?.summary} error={query.error} /></BlockBoundary>
      <Card title={s.table.title} aside={query.data && <span>{fill(s.table.hint, { count: domains.length })}</span>} className="c12">
        <QueryBlock signal="slo" query={query} requireCluster isEmpty={(d) => d.domains.length === 0} empty={s.table.empty}>
          {(d) => (
            <>
              <MissingReason page="slo" />
              <EntryRows
                domains={d.domains}
                windowDays={d.summary.windowDays}
                selected={selected?.domain ?? ""}
                onSelect={(h) => {
                  router.replace(paths.slo(h), { scroll: false });
                  // 详情在表（与探测表）下面：点了就滚过去
                  requestAnimationFrame(() => document.getElementById(DETAIL_ID)?.scrollIntoView({ behavior: "smooth", block: "start" }));
                }}
              />
            </>
          )}
        </QueryBlock>
      </Card>
      <ProbesCard envGroup={envGroup ?? ""} />
      {selected && <DomainDetail id={DETAIL_ID} domain={selected} window={window} windowOptions={query.data?.windowOptions ?? []} />}
    </main>
  );
}

/** 入口表：顺序由后端给（没达标的在最前）；没有请求的收成最后一行，点开才列。选中的正好是没有请求的就一直列着 */
function EntryRows({ domains, windowDays, ...table }: { domains: DomainSLOV2[]; windowDays: number; selected: string; onSelect: (host: string) => void }) {
  const { t } = useI18n();
  const s = t.ui.slo;
  const [open, setOpen] = useState(false);
  const { busy, quiet } = splitQuiet(domains);
  const all = open || busy.length === 0 || quiet.some((d) => d.domain === table.selected);
  return (
    <>
      <DomainsTable {...table} domains={all ? [...busy, ...quiet] : busy} windowDays={windowDays} />
      {!all && quiet.length > 0 && (
        <button type="button" className="more-rows" aria-expanded={false} onClick={() => setOpen(true)}>
          {fill(s.table.quiet, { n: quiet.length, target: targetSpanText(windowDays, s.targetSpan) })}
        </button>
      )}
    </>
  );
}
