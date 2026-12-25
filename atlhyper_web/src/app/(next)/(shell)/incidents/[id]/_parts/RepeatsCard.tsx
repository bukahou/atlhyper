"use client";

/** 以前几次的时刻：一次一行，红点是那一天里出事的时刻；同一时刻反复的一眼看得出来。几次与各次的起止由后端给 */
import type { IncidentChain, IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { ownSpan } from "@/lib/incident/facts";
import { fill } from "@/ui/format/template";
import { clockText, shortDateTime } from "@/ui/format/time";
import { durationLabel } from "@/ui/incidents/format";
import { paths } from "@/ui/paths";
import { UiLink } from "@/ui/primitives/basic";
import { summaryText } from "./IncidentSimilarCard";
import { Card } from "@/ui/primitives/layout";

const DAY_MINUTES = 24 * 60;

export function RepeatsCard({ x, chain, now }: { x: IncidentDetail; chain: IncidentChain | undefined; now: Date }) {
  const { t, language } = useI18n();
  const c = t.ui.glance.proof;
  const past = x.similar;
  if (!past) return null;
  const own = ownSpan(x, chain);
  const rows = [
    ...past.recent.map((r) => ({ id: r.id, startedAt: r.startedAt, seconds: r.durationS, unknown: r.endUnknown, self: false })),
    { id: x.id, startedAt: own.from, seconds: x.episodes > 1 ? x.activeSeconds : ((own.to ? Date.parse(own.to) : now.getTime()) - Date.parse(own.from)) / 1000, unknown: x.endUnknown, self: true },
  ].sort((a, b) => Date.parse(a.startedAt) - Date.parse(b.startedAt));
  const weekday = new Intl.DateTimeFormat(language, { weekday: "short" });
  return (
    <Card title={c.repeats} aside={<span>{fill(c.repeatsAside, { days: past.windowDays, n: past.count })}</span>} className="c12">
      <div className="card-bd g-repeats">
        <p className="sm mut">{summaryText(past, t.ui.incidents.similar, (sec) => durationLabel(sec, t.ui.incidents.duration))}</p>
        {rows.map((r) => {
          const at = new Date(r.startedAt);
          const left = ((at.getHours() * 60 + at.getMinutes()) / DAY_MINUTES) * 100;
          const time = clockText(at.getTime(), false);
          return (
            <div key={r.id}>
              <span className="num">{`${shortDateTime(r.startedAt, now).slice(0, -6)} ${weekday.format(at)}`}</span>
              <span className="bar"><i className="dot crit" style={{ left: `${left}%` }} /></span>
              <span className="mut2 xs">
                {r.unknown ? fill(c.repeatUnknown, { time }) : fill(c.repeat, { time, d: durationLabel(Math.min(r.seconds, Math.max(0, (now.getTime() - at.getTime()) / 1000)), t.ui.incidents.duration) })}{" "}
                {r.self ? `· ${c.thisOne}` : <UiLink className="ed-link" href={paths.incident(r.id)}>{t.ui.incidentPage.side.view}</UiLink>}
              </span>
            </div>
          );
        })}
      </div>
    </Card>
  );
}
