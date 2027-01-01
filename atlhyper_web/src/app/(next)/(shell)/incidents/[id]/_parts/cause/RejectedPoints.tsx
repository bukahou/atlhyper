"use client";

/**
 * 被退回的各处（报告都被退回而没查完、这一次的各步已不在时，后端随没查完那一条存下的）：第几轮、在参数里的位置、为什么不行。
 * 没有时不占位
 */
import type { IncidentInvestigation } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { rejectedPointLines } from "@/ui/incidents/investigation-failure";

export function RejectedPoints({ points, open }: { points: IncidentInvestigation["rejections"]; open?: boolean }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  if (points.length === 0) return null;
  return (
    <details className="inv-steps" open={open}>
      <summary>{fill(s.rejectedList, { n: points.length })}</summary>
      <div className="inv-submit">
        {rejectedPointLines(points, s).map((line, i) => (
          <div key={i} className="rej xs">
            <span className="mono">{line.label}</span>
            {line.detail}
          </div>
        ))}
      </div>
    </details>
  );
}
