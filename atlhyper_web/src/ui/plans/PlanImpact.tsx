"use client";

/**
 * 批准前看「会发生什么」：动几个 Pod、改完的 Pod 放不放得下、哪些节点放不下、改完后上限是否低于申请。
 * 数都由后端按现在的快照算好（只给待批准的方案），这里只做展示。
 */
import type { ActionPlan } from "@/api/plans";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format";
import { fill } from "@/ui/format/template";
import { Tag, type Tone } from "@/ui/primitives/basic";

type Impact = NonNullable<ActionPlan["impact"]>;

const FITS_TONE: Record<Impact["fits"], Tone> = { yes: "ok", no: "crit", unknown: "" };

const cpuText = (milli: number) => (milli % 1000 === 0 ? `${milli / 1000}` : `${milli}m`);

export function PlanImpact({ impact }: { impact: Impact }) {
  const { t } = useI18n();
  const s = t.ui.incidents.plans.impact;
  const moves = [
    impact.recreate > 0 && fill(s.recreate, { n: impact.recreate }),
    impact.add > 0 && fill(s.add, { n: impact.add }),
    impact.remove > 0 && fill(s.remove, { n: impact.remove }),
    impact.need > 0 && impact.recreate > 0 && fill(s.surge, { n: impact.need }),
  ].filter(Boolean);
  return (
    <div className="plan-impact stack">
      <p className="row wrap">
        <Tag tone={FITS_TONE[impact.fits]}>{s.fits[impact.fits]}</Tag>
        <span>{moves.join(s.sep) || s.nothing}</span>
      </p>
      <p className="xs mut2">
        {fill(s.podRequest, { cpu: cpuText(impact.podCpuMilli), memory: formatBytes(impact.podMemoryBytes, 0) })}
        {impact.room.length > 0 &&
          ` ${s.roomLead}${impact.room
            .map((r) => fill(s.room, { node: r.node, cpu: cpuText(r.cpuFreeMilli), memory: formatBytes(r.memoryFreeBytes, 0), n: r.fits < 0 ? s.unlimited : r.fits }))
            .join(s.sep)}`}
      </p>
      {impact.short.length > 0 && <p className="xs">{fill(s.short, { nodes: impact.short.join(s.sep) })}</p>}
      {impact.warnings.map((w, i) => (
        <p key={i} className="xs plan-impact-warn">
          {fill(s.warnings[w.code] ?? w.code, { key: s.keys[String(w.params.key)] ?? String(w.params.key), request: String(w.params.request), limit: String(w.params.limit) })}
        </p>
      ))}
    </div>
  );
}
