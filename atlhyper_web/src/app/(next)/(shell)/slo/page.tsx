"use client";

/**
 * SLO（/slo?host=）：四个数、对外入口表（7 天状态条由后端按目标判）、选中入口的错误预算 / 延迟分布 / 响应结果。
 * 四个数与表里和目标比的数按各入口的目标窗口（后端算，不随顶栏变）；曲线与分布按顶栏的查看窗口（后端按时间范围选预先算好的一档，
 * 对不上时页头写明显示的是哪一档；页面其余 SLO 查询都用这一档）。页头把两个窗口都写明。
 */
import { useRouter, useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { sloDomainsForRangeQuery } from "@/queries/observe-slo";
import { sloInsightQuery } from "@/queries/insight";
import { InsightLine } from "@/ui/insight/InsightLine";
import { fill } from "@/ui/format/template";
import { uiRangeParams, useUiRange } from "@/ui/hooks/useUiRange";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { targetSpanText } from "@/ui/slo/budget";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { DomainDetail } from "./_parts/DomainDetail";
import { DomainsTable } from "@/ui/slo/DomainsTable";
import { SloStats } from "./_parts/SloStats";
import { ProbesCard } from "./_parts/ProbesCard";

export default function SloPage() {
  const { t } = useI18n();
  const s = t.ui.slo;
  useCrumbs([{ label: s.crumb }]);
  const router = useRouter();
  const host = useSearchParams().get("host") ?? "";
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const query = useQuery(sloDomainsForRangeQuery(clusterId, uiRangeParams(range)));
  const window = query.data?.window ?? "";
  const note = query.data?.windowNote ? s.windowNote[query.data.windowNote] : "";
  const windowName = s.windows[window] ?? window;
  const insight = useQuery(sloInsightQuery(clusterId, window));
  const domains = query.data?.domains ?? [];
  const selected = domains.find((d) => d.domain === host) ?? domains[0];
  const windowDays = query.data?.summary.windowDays ?? 0;
  const basis = query.data ? fill(s.basis, { target: targetSpanText(windowDays, s.targetSpan) }) : "";
  return (
    <main className="content">
      <PageHeader
        className="c12"
        title={s.title}
        desc={`${s.desc}${window ? ` ${basis}${fill(s.window, { window: windowName })}${note}` : ""}`}
      />
      <InsightLine query={insight} />
      <SloStats summary={query.data?.summary} failed={query.isError} />
      <Card title={s.table.title} aside={<span>{fill(s.table.hint, { count: domains.length })}</span>} className="c12">
        <QueryBlock signal="slo" query={query} requireCluster isEmpty={(d) => d.domains.length === 0} empty={s.table.empty}>
          {(d) => (
            <DomainsTable
              domains={d.domains}
              windowDays={d.summary.windowDays}
              selected={selected?.domain ?? ""}
              onSelect={(h) => router.replace(paths.slo(h), { scroll: false })}
            />
          )}
        </QueryBlock>
      </Card>
      <ProbesCard />
      {selected && <DomainDetail domain={selected} window={window} windowOptions={query.data?.windowOptions ?? []} />}
    </main>
  );
}
