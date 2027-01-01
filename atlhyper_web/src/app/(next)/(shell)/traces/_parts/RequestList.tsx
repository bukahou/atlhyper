"use client";

/** 一个接口的几次请求，一次一行，点了进那条链路。耗时是这个接口自己那一段的，不是整条链路的 */
import type { OperationRequest } from "@/api/observe-apm";
import { useI18n } from "@/i18n/context";
import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { rowTime } from "@/lib/format/time";
import { paths } from "@/lib/paths";
import { Tag, UiLink } from "@/ui/primitives/basic";

export function RequestList({ rows, withDate }: { rows: OperationRequest[]; withDate: boolean }) {
  const { t } = useI18n();
  const s = t.ui.traces.spread;
  return (
    <ul className="op-requests">
      {rows.map((r) => (
        <li key={`${r.traceId}${r.timestamp}`}>
          <UiLink href={paths.trace(r.traceId)}>
            <span className="num">{rowTime(r.timestamp, withDate)}</span>
            <span className="num">{msText(r.durationMs, t.ui.services.units)}</span>
            <span>{r.failed ? <Tag tone="crit">{r.status ? fill(s.failStatus, { status: r.status }) : s.fail}</Tag> : r.slow && <Tag tone="warn">{s.slow}</Tag>}</span>
            <em>{s.open}</em>
          </UiLink>
        </li>
      ))}
    </ul>
  );
}
