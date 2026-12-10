"use client";

/**
 * 瀑布图：每一段一行，缩进是第几层（后端给 depth），条的位置是从开始过了多久（后端给 offsetMs）占总耗时的比例。
 * 旧版 Agent 没有层级与偏移：按时间列出、条从 0 开始，并写明。
 */
import type { Span } from "@/types/model/apm";
import { useI18n } from "@/i18n/context";
import { msText } from "@/ui/format/number";

export function Waterfall({ spans, totalMs, selected, onSelect }: { spans: Span[]; totalMs: number; selected: string; onSelect: (id: string) => void }) {
  const { t } = useI18n();
  const d = t.ui.traces.detail;
  const units = t.ui.services.units;
  const laidOut = spans.length > 0 && spans[0].offsetMs !== undefined;
  const total = totalMs > 0 ? totalMs : Math.max(1, ...spans.map((s) => s.durationMs));
  const pct = (v: number) => Math.max(0, Math.min(100, (v / total) * 100));
  return (
    <>
      {!laidOut && <p className="sm mut2" style={{ padding: "0 16px" }}>{d.oldAgent}</p>}
      <div className="ruler">
        {[0, 0.25, 0.5, 0.75, 1].map((f) => (
          <span key={f}>{msText(total * f, units)}</span>
        ))}
      </div>
      <div className="wf wfull" style={{ padding: "0 16px 14px" }}>
        {spans.map((s) => {
          const bad = s.statusCode === "Error";
          const left = laidOut ? pct(s.offsetMs ?? 0) : 0;
          return (
            <div
              key={s.spanId}
              className={`${bad ? "slow" : ""}${s.spanId === selected ? " sel" : ""}`}
              role="button"
              tabIndex={0}
              onClick={() => onSelect(s.spanId)}
              onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && onSelect(s.spanId)}
              style={{ cursor: "pointer" }}
            >
              <span style={{ paddingLeft: (s.depth ?? 0) * 14 }}>
                {s.serviceName} · {s.operation || s.spanName}
              </span>
              <i>
                <u style={{ left: `${left}%`, width: `${Math.max(0.4, Math.min(100 - left, pct(s.durationMs)))}%` }} />
              </i>
              <em>{msText(s.durationMs, units)}</em>
            </div>
          );
        })}
      </div>
    </>
  );
}
