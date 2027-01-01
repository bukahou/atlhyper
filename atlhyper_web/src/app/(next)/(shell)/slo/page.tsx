"use client";

/**
 * SLO（/slo?host=）：一句话说几个网址达标，下面一张表，最紧的在前（后端排）；点一行，右边当场换成它。
 * 没点名时右边是第一个；窄屏时右边那一块从下面滑上来，只在点过之后。
 * 表里的数按各网址的目标窗口，不随顶栏变；右边的图按顶栏的时间（后端换成算好的一档，点开的地方写明是哪一档）。
 * 最长看 90 天：更早的由主控存着的各小时合出来，只合这两档（30 天、90 天）。
 */
import { useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { DomainSLOV2 } from "@/types/slo";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { sloDomainsForRangeQuery } from "@/queries/observe-slo";
import { MissingReason } from "@/ui/environment/MissingReason";
import { fill } from "@/lib/format/template";
import { useEnvGroup } from "@/ui/hooks/useEnvGroup";
import { longRangeParams, useLongUiRange } from "@/ui/hooks/useUiRange";
import { paths } from "@/lib/paths";
import { Card } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { DomainsTable } from "@/ui/slo/DomainsTable";
import { splitQuiet } from "@/ui/slo/quiet";
import { BlockBoundary } from "@/ui/states/BlockBoundary";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { SloHead } from "./_parts/SloHead";
import { SloSide } from "./_parts/SloSide";

export default function SloPage() {
  const s = useI18n().t.ui.slo;
  useCrumbs([{ label: s.crumb }]);
  const router = useRouter();
  const host = useSearchParams().get("host") ?? "";
  const { clusterId } = useCurrentCluster();
  const range = useLongUiRange(true, "90d");
  const envGroup = useEnvGroup();
  const query = useQuery(sloDomainsForRangeQuery(clusterId, longRangeParams(range), envGroup));
  const page = query.data;
  const named = page?.domains.find((d) => d.domain === host);
  const selected = named ?? page?.domains[0];
  const show = (h?: string) => router.replace(paths.slo(h), { scroll: false });
  return (
    <main className="content">
      <SloHead envGroup={envGroup} windowDays={page?.summary.windowDays ?? 0} />
      <div className={`c12 slo-grid${selected ? "" : " alone"}`}>
        <Card className="slo-table">
          <QueryBlock signal="slo" query={query} requireCluster isEmpty={(d) => d.domains.length === 0} empty={s.table.empty}>
            {(d) => (
              <>
                <MissingReason page="slo" />
                <Entries domains={d.domains} selected={selected?.domain ?? ""} onSelect={show} />
              </>
            )}
          </QueryBlock>
        </Card>
        {page && selected && (
          <BlockBoundary card="slo-side-lost">
            <SloSide page={page} domain={selected} picked={named !== undefined} onClose={() => show()} />
          </BlockBoundary>
        )}
      </div>
    </main>
  );
}

/** 没有请求、也没有探测的收成最后一行，点开才列；选中的正好是其中一个就一直列着 */
function Entries({ domains, selected, onSelect }: { domains: DomainSLOV2[]; selected: string; onSelect: (host: string) => void }) {
  const s = useI18n().t.ui.slo;
  const [open, setOpen] = useState(false);
  const { busy, quiet } = splitQuiet(domains);
  const all = open || busy.length === 0 || quiet.some((d) => d.domain === selected);
  return (
    <>
      <DomainsTable domains={all ? domains : busy} selected={selected} onSelect={onSelect} />
      {!all && quiet.length > 0 && (
        <button type="button" className="more-rows" aria-expanded={false} onClick={() => setOpen(true)}>
          {fill(s.table.quiet, { n: quiet.length })}
        </button>
      )}
    </>
  );
}
