"use client";

/** 左侧的分布：级别，与从哪来的（系统日志的单元、容器、文件）。都来自第一页带着的那份统计；从哪来的不受它自己的筛选影响，点了还能换 */
import type { CSSProperties } from "react";
import type { MachineLogEntry, MachineLogPage } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { longestNumber } from "@/ui/format/number";
import { Facet } from "@/ui/logs/Facet";
import { logLevelTone } from "@/ui/logs/log-level";
import { Skeleton } from "@/ui/primitives/basic";
import { useFirstRows } from "@/ui/primitives/MoreRows";

/** origin 为空 = 这一种来源的全部 */
export type Origin = { source: MachineLogEntry["source"]; origin: string };

const LEVELS = ["error", "warn", "info", "other"] as const;
const SOURCES = ["journal", "container", "file"] as const;

export function MachineLogFacets({ page, level, origin, onLevel, onOrigin }: {
  page: MachineLogPage | undefined;
  level: MachineLogEntry["level"] | "";
  origin: Origin | null;
  onLevel: (v: MachineLogEntry["level"] | "") => void;
  onOrigin: (v: Origin | null) => void;
}) {
  const { t } = useI18n();
  const s = t.ui.logs;
  const counts = LEVELS.map((k) => page?.levels[k] ?? 0);
  const digits = longestNumber([...counts, ...(page?.origins ?? []).map((o) => o.count)]);
  return (
    <section className="card pad c3 facets" style={{ "--digits": digits } as CSSProperties}>
      <h3>{s.facets.levels}</h3>
      {!page && <Skeleton width="60%" />}
      {page && LEVELS.map((k, i) => <Facet key={k} label={s.levels[k]} count={counts[i]} max={Math.max(...counts)} tone={logLevelTone(k)} on={level === k} onClick={() => onLevel(level === k ? "" : k)} />)}
      {page && SOURCES.map((source) => <Origins key={source} source={source} page={page} origin={origin} onOrigin={onOrigin} />)}
      {page && page.origins.length === 0 && <p className="sm mut2">{s.facets.none}</p>}
    </section>
  );
}

function Origins({ source, page, origin, onOrigin }: { source: Origin["source"]; page: MachineLogPage; origin: Origin | null; onOrigin: (v: Origin | null) => void }) {
  const { t } = useI18n();
  const rows = page.origins.filter((o) => o.source === source);
  const { shown, more } = useFirstRows(rows, 8);
  if (rows.length === 0) return null;
  const max = Math.max(...page.origins.map((o) => o.count));
  return (
    <>
      <h3>{t.ui.machines.logs.sources[source]}</h3>
      {shown.map((o) => {
        const on = origin?.source === source && origin.origin === o.origin;
        return <Facet key={o.origin} label={o.origin || t.ui.machines.noReading} count={o.count} max={max} on={on} onClick={() => onOrigin(on ? null : { source, origin: o.origin })} />;
      })}
      {more}
    </>
  );
}
