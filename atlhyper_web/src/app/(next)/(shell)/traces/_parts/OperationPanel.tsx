"use client";

/** 点开的一个接口：左边每次花了多久（点一根柱子看那一段的），右边最慢的与失败的几次；慢的差在哪要点了才查 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { OperationLatency, TraceOperation } from "@/api/observe-apm";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useI18n } from "@/i18n/context";
import type { TimeRangeParams } from "@/lib/time-range";
import { operationLatencyQuery, operationRequestsQuery } from "@/queries/observe-apm";
import { grouped, msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { crossesDays } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { type UiRange, uiRangeWindow } from "@/ui/hooks/useUiRange";
import { Btn } from "@/ui/primitives/basic";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LatencySpread } from "./LatencySpread";
import { OperationCompare } from "./OperationCompare";
import { RequestList } from "./RequestList";

interface OperationPanelProps {
  clusterId: string;
  operation: TraceOperation;
  params: TimeRangeParams;
  range: UiRange;
}

export function OperationPanel({ clusterId, operation, params, range }: OperationPanelProps) {
  const { t } = useI18n();
  const s = t.ui.traces.spread;
  const units = t.ui.services.units;
  const can = useCan();
  const ready = useSessionReady();
  const canRead = can("traces.read");
  const [bar, setBar] = useState<OperationLatency["bars"][number] | null>(null);
  const [comparing, setComparing] = useState(false);
  const latency = useQuery(operationLatencyQuery(clusterId, operation, params));
  const requests = useQuery(operationRequestsQuery(clusterId, operation, bar, params, ready && canRead));
  const withDate = crossesDays(...uiRangeWindow(range, useNow(60_000).getTime()));
  return (
    <div className="op-open">
      <div>
        <QueryBlock query={latency} range={range} requireCluster isEmpty={(d) => d.bars.length === 0} empty={s.empty}>
          {(d) => <LatencySpread data={d} p95Ms={operation.p95Ms} picked={bar} onPick={setBar} />}
        </QueryBlock>
        {canRead && !comparing && <Btn small onClick={() => setComparing(true)}>{t.ui.traces.compare.open}</Btn>}
        {comparing && <OperationCompare clusterId={clusterId} operation={operation} params={params} />}
      </div>
      <div>
        {!canRead ? (
          <Locked need="traces.read" />
        ) : (
          <QueryBlock query={requests} range={range} requireCluster isEmpty={(d) => d.slowest.length === 0 && d.failed.length === 0} empty={s.empty}>
            {(d) => (
              <>
                <h3>
                  {bar ? fill(d.slowest.length < bar.count ? s.sliceCut : s.slice, { from: msText(bar.fromMs, units), to: msText(bar.toMs, units), n: grouped(bar.count), shown: d.slowest.length }) : s.slowest}
                  {bar && <button type="button" onClick={() => setBar(null)}>{s.clear}</button>}
                </h3>
                <RequestList rows={d.slowest} withDate={withDate} />
                {d.failed.length > 0 && <h3>{s.failed}</h3>}
                {d.failed.length > 0 && <RequestList rows={d.failed} withDate={withDate} />}
              </>
            )}
          </QueryBlock>
        )}
      </div>
    </div>
  );
}
