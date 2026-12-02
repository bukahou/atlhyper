"use client";

/**
 * SLO（/slo?host=）：四个数、对外入口表（7 天状态条由后端按目标判）、选中入口的错误预算 / 延迟分布 / 响应结果。
 * 统计窗口按顶栏的时间范围贴到最近的预聚合窗口（1h / 24h / 7d）。
 */
import { useRouter, useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { sloDomainsQuery } from "@/queries/observe-slo";
import { sloInsightQuery } from "@/queries/insight";
import { InsightLine } from "@/ui/insight/InsightLine";
import { fill } from "@/ui/format/template";
import { useUiRange, type UiRange } from "@/ui/hooks/useUiRange";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { DomainDetail } from "./_parts/DomainDetail";
import { DomainsTable } from "@/ui/slo/DomainsTable";
import { SloStats } from "./_parts/SloStats";
import { ProbesCard } from "./_parts/ProbesCard";

/** 顶栏范围 → SLO 的预聚合窗口（后端只有这几档） */
function sloWindow(range: UiRange): string {
  if (range.kind === "custom") return "24h";
  return { "15m": "1h", "1h": "1h", "24h": "24h", "7d": "7d" }[range.preset];
}

export default function SloPage() {
  const { t } = useI18n();
  const s = t.ui.slo;
  useCrumbs([{ label: s.crumb }]);
  const router = useRouter();
  const host = useSearchParams().get("host") ?? "";
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const window = sloWindow(range);
  const query = useQuery(sloDomainsQuery(clusterId, window));
  const insight = useQuery(sloInsightQuery(clusterId, window));
  const domains = query.data?.domains ?? [];
  const selected = domains.find((d) => d.domain === host) ?? domains[0];
  return (
    <main className="content">
      <PageHeader className="c12" title={s.title} desc={`${s.desc} ${fill(s.window, { window: s.windows[window] ?? window })}`} />
      <InsightLine query={insight} />
      <SloStats summary={query.data?.summary} failed={query.isError} />
      <Card title={s.table.title} aside={<span>{fill(s.table.hint, { count: domains.length })}</span>} className="c12">
        <QueryBlock signal="slo" query={query} requireCluster isEmpty={(d) => d.domains.length === 0} empty={s.table.empty}>
          {(d) => <DomainsTable domains={d.domains} selected={selected?.domain ?? ""} onSelect={(h) => router.replace(paths.slo(h), { scroll: false })} />}
        </QueryBlock>
      </Card>
      <ProbesCard />
      {selected && <DomainDetail domain={selected} window={window} windowOptions={query.data?.windowOptions ?? []} />}
    </main>
  );
}
