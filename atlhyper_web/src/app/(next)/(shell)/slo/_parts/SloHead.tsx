"use client";

/** SLO 页最上面一行：几个网址达标、哪个没有（后端给的那一句），和「？」里这些数怎么算的 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { sloInsightQuery } from "@/queries/insight";
import { fill } from "@/lib/format/template";
import { InsightLine } from "@/ui/insight/InsightLine";
import { Popover, PopoverButton } from "@/ui/overlays/Popover";
import type { Tone } from "@/types/tone";
import { Dot } from "@/ui/primitives/basic";
import { targetSpanText } from "@/ui/slo/budget";

const TONE: Record<string, Tone> = { ok: "ok", warn: "warn", crit: "crit" };

export function SloHead({ envGroup, windowDays }: { envGroup: string | null; windowDays: number }) {
  const { t } = useI18n();
  const s = t.ui.slo;
  const { clusterId } = useCurrentCluster();
  const insight = useQuery(sloInsightQuery(clusterId, envGroup));
  return (
    <div className="c12 log-head slo-head">
      <h1>{s.title}</h1>
      <PopoverButton
        className="icbtn help"
        ariaLabel={s.help.open}
        title={s.help.open}
        content={(close, anchor) => (
          <Popover anchor={anchor} onClose={close}>
            <h3>{s.help.open}</h3>
            {s.help.lines.map((line) => <p key={line} className="sm">{fill(line, { target: targetSpanText(windowDays, s.targetSpan) })}</p>)}
          </Popover>
        )}
      >
        ?
      </PopoverButton>
      {insight.data && <Dot tone={TONE[insight.data.tone] ?? ""} />}
      <InsightLine query={insight} className="" />
    </div>
  );
}
