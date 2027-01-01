"use client";

/** 标题下面一行数：最近 7 天几件、查清几件、多数多久好、最常见的是哪一种。都由后端给，算不出来的不写 */
import type { IncidentsOverview } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { durationLabel } from "@/lib/incident/format";

export function IncidentSummary({ data }: { data: IncidentsOverview | undefined }) {
  const { t } = useI18n();
  const c = t.ui.incidentList.sum;
  if (!data) return null;
  const kind = data.common && t.ui.what.kinds[data.common.kind];
  const parts: [string, Record<string, string | number>][] = [
    [c.total, { n: data.last7d }],
    ...(data.known7d > 0 ? [[c.known, { n: data.known7d }] as [string, Record<string, number>]] : []),
    ...(data.medianSeconds !== null ? [[c.median, { d: durationLabel(data.medianSeconds, t.ui.incidents.duration) }] as [string, Record<string, string>]] : []),
    ...(data.common && kind ? [[c.common, { kind, n: data.common.count }] as [string, Record<string, string | number>]] : []),
  ];
  return (
    <p className="g-sum c12">
      {parts.map(([template, values]) => <span key={template}><Emphasized template={template} values={values} /></span>)}
    </p>
  );
}

/** 句子里第一个数加粗 */
function Emphasized({ template, values }: { template: string; values: Record<string, string | number> }) {
  const at = template.search(/\{\w+\}/);
  const end = template.indexOf("}", at) + 1;
  return (
    <>
      {fill(template.slice(0, at), values)}
      <b>{fill(template.slice(at, end), values)}</b>
      {fill(template.slice(end), values)}
    </>
  );
}
