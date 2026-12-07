/**
 * 同一对象前后另开的那一起（恢复后稳定够久又出问题）写成一句（纯函数）：起止与稳定了多久都是后端给的，这里只填模板。
 */
import type { IncidentNeighbor } from "@/types/incident-view";
import type { IncidentDetailTranslations } from "@/types/i18n-incident";
import { shortDateTime } from "@/ui/format/time";
import { durationLabel } from "@/ui/incidents/format";
import { fillTemplate } from "./view-format";

type DurationUnits = { s: string; m: string; h: string; d: string };

export interface NeighborLine {
  id: string;
  text: string;
}

/** 前一起 / 后一起各一句；没有的为 null */
export function neighborLines(
  x: { previous: IncidentNeighbor | null; next: IncidentNeighbor | null },
  texts: IncidentDetailTranslations,
  units: DurationUnits,
  now: Date,
): { previous: NeighborLine | null; next: NeighborLine | null } {
  const line = (n: IncidentNeighbor | null, t: { text: string; gapUnknown: string }): NeighborLine | null => {
    if (!n) return null;
    const values = { start: shortDateTime(n.startedAt, now), end: shortDateTime(n.endedAt, now), gap: n.gapSeconds === null ? "" : durationLabel(n.gapSeconds, units) };
    const known = n.gapSeconds !== null && (t === texts.nextIncident || n.endedAt !== null);
    return { id: n.id, text: fillTemplate(known ? t.text : t.gapUnknown, values) };
  };
  return { previous: line(x.previous, texts.previousIncident), next: line(x.next, texts.nextIncident) };
}

/** 时间线 followed_by 那一条 */
export function followedByText(f: { stableSeconds: number; recurWithinSeconds: number }, texts: IncidentDetailTranslations, units: DurationUnits): string {
  return fillTemplate(texts.timelineFollowedBy, { stable: durationLabel(f.stableSeconds, units), within: durationLabel(f.recurWithinSeconds, units) });
}
