"use client";

/**
 * 入口详情：出错的请求都在什么时候。5xx 按格的个数（查看窗口那一档的格，后端给），4xx 单独一条（调用方的问题，不算进错误预算）；
 * 默认选中 5xx 最多的那一格，点一根柱子换一格，下面给带着那一段时间跳到错误页 / 链路页的链接（SloErrorsDrill）。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { SLODomainErrors } from "@/api/slo";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { sloDomainErrorsQuery } from "@/queries/observe-slo";
import { StackedBars } from "@/ui/charts/StackedBars";
import { grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { rangeText, spanText } from "@/ui/format/time";
import { Card, CardBody } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { SloErrorsDrill, targetNote } from "./SloErrorsDrill";

export function SloErrorsCard({ domain, window, windowName }: { domain: string; window: string; windowName: string }) {
  const { t } = useI18n();
  const e = t.ui.slo.errors;
  const { clusterId } = useCurrentCluster();
  const errors = useQuery(sloDomainErrorsQuery(clusterId, domain, window));
  const step = errors.data?.stepSeconds ?? 0;
  return (
    <Card title={e.title} aside={step > 0 ? <span>{fill(e.sub, { window: windowName, step: spanText(step, t.ui.time.span) })}</span> : undefined} className="c12">
      <CardBody>
        <QueryBlock query={errors} requireCluster isEmpty={(d) => !d.collected || d.buckets.length === 0} empty={t.ui.slo.detail.empty}>
          {(d) => <ErrorsBody key={`${d.host}|${d.window}`} d={d} />}
        </QueryBlock>
      </CardBody>
    </Card>
  );
}

function ErrorsBody({ d }: { d: SLODomainErrors }) {
  const { t } = useI18n();
  const e = t.ui.slo.errors;
  const peak = d.peaks[0];
  // 按格的开头记选中的那一格：刷新后格往后挪，按下标记会换成另一段
  const [pickedFrom, setPickedFrom] = useState<string | null>(peak?.from ?? null);
  const found = d.buckets.findIndex((b) => b.from === pickedFrom);
  const picked = found >= 0 ? found : null;
  const setPicked = (i: number) => setPickedFrom(d.buckets[i]?.from ?? null);
  const times = d.buckets.map((b) => b.from);
  const unit = (v: number) => fill(e.unit, { n: grouped(v) });
  const bucket = picked === null ? undefined : d.buckets[picked];
  const note = targetNote(d, e);
  return (
    <div className="stack">
      {peak ? (
        <>
          <p className="sm">{fill(e.summary, { n: grouped(d.total5xx), range: rangeText(peak.from, peak.to), count: grouped(peak.errors5xx), pct: peak.sharePct })}</p>
          <StackedBars
            points={d.buckets.map((b) => ({ n5: b.errors5xx }))}
            layers={[{ key: "n5", label: e.label5xx, color: "var(--crit)" }]}
            times={times}
            label={e.label5xx}
            empty={e.none5xx}
            format={unit}
            picked={picked}
            onPick={setPicked}
          />
        </>
      ) : (
        <div className="empty">{e.none5xx}</div>
      )}
      {d.total4xx > 0 ? (
        <>
          <p className="xs mut2">{fill(e.note4xx, { n: grouped(d.total4xx) })}</p>
          <StackedBars
            points={d.buckets.map((b) => ({ n4: b.errors4xx }))}
            layers={[{ key: "n4", label: e.label4xx, color: "var(--warn)" }]}
            times={times}
            label={e.label4xx}
            empty={e.none4xx}
            format={unit}
            height={56}
            picked={picked}
            onPick={setPicked}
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
