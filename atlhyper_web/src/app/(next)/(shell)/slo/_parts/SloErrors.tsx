"use client";

/**
 * 右边「失败的请求」：都在什么时候。5xx 按格的个数（查看窗口那一档的格，后端给），4xx 单独一条（调用方的问题，不算失败）；
 * 看 30 天、90 天时一天一格，照时刻摆，没有数的日子空着。
 * 默认选中 5xx 最多的那一格，点一根柱子换一格，下面给带着那一段时间跳到错误页 / 链路页的链接（SloErrorsDrill）。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { SLODomainErrors } from "@/api/slo";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { sloDomainErrorsQuery } from "@/queries/observe-slo";
import { StackedBars } from "@/ui/charts/StackedBars";
import { grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { rangeText } from "@/lib/format/time";
import { errorSlots } from "@/ui/slo/view-window";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { SloErrorsDrill, targetNote } from "./SloErrorsDrill";

export function SloErrors({ domain, window }: { domain: string; window: string }) {
  const { t } = useI18n();
  const e = t.ui.slo.errors;
  const { clusterId } = useCurrentCluster();
  const errors = useQuery(sloDomainErrorsQuery(clusterId, domain, window));
  return (
    <section>
      <h3>{e.title}</h3>
      <QueryBlock query={errors} requireCluster isEmpty={(d) => !d.collected || d.buckets.length === 0} empty={t.ui.slo.detail.empty}>
        {(d) => <ErrorsBody key={`${d.host}|${d.window}`} d={d} />}
      </QueryBlock>
    </section>
  );
}

function ErrorsBody({ d }: { d: SLODomainErrors }) {
  const { t } = useI18n();
  const e = t.ui.slo.errors;
  const peak = d.peaks[0];
  // 按格的开头记选中的那一格：刷新后格往后挪，按下标记会换成另一段
  const [pickedFrom, setPickedFrom] = useState<string | null>(peak?.from ?? null);
  const slots = errorSlots(d.buckets, d.stepSeconds);
  const found = slots.findIndex((x) => x.bucket?.from === pickedFrom);
  const picked = found >= 0 ? found : null;
  const setPicked = (i: number) => setPickedFrom(slots[i]?.from ?? null);
  const times = slots.map((x) => x.from);
  const missing = { at: slots.map((x) => x.bucket === null), text: e.noDay };
  const unit = (v: number) => fill(e.unit, { n: grouped(v) });
  const bucket = picked === null ? undefined : slots[picked].bucket;
  const note = targetNote(d, e);
  return (
    <div className="stack">
      {peak ? (
        <>
          <p className="sm">{fill(e.summary, { n: grouped(d.total5xx), range: rangeText(peak.from, peak.to), count: grouped(peak.errors5xx), pct: peak.sharePct })}</p>
          <StackedBars
            points={slots.map((x) => ({ n5: x.bucket?.errors5xx ?? 0 }))}
            layers={[{ key: "n5", label: e.label5xx, color: "var(--crit)" }]}
            times={times}
            label={e.label5xx}
            empty={e.none5xx}
            format={unit}
            picked={picked}
            onPick={setPicked}
            missing={missing}
          />
        </>
      ) : (
        <div className="empty">{e.none5xx}</div>
      )}
      {d.total4xx > 0 ? (
        <>
          <p className="xs mut2">{fill(e.note4xx, { n: grouped(d.total4xx) })}</p>
          <StackedBars
            points={slots.map((x) => ({ n4: x.bucket?.errors4xx ?? 0 }))}
            layers={[{ key: "n4", label: e.label4xx, color: "var(--warn-fill)" }]}
            times={times}
            label={e.label4xx}
            empty={e.none4xx}
            format={unit}
            height={56}
            picked={picked}
            onPick={setPicked}
            missing={missing}
          />
        </>
      ) : (
        <p className="xs mut2">{e.none4xx}</p>
      )}
      {note && <p className="xs mut2">{note}</p>}
      {bucket && <SloErrorsDrill bucket={bucket} backends={d.backends} />}
    </div>
  );
}
