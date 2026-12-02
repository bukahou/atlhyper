"use client";

/**
 * 左侧的分布：级别（这个时间窗，来自直方图的 levels）、服务与命名空间（快照里最近 5 分钟，来自日志摘要）。
 * 点级别、服务或命名空间就按它筛（后端一次只接受一个值）。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { LogsSummary } from "@/api/observe-logs";
import type { LogLevelCounts } from "@/types/model/log";
import { useI18n } from "@/i18n/context";
import { grouped } from "@/ui/format/number";
import { Meter, type Tone } from "@/ui/primitives/basic";

/** 级别在后端的写法（筛选参数用） */
export const LEVEL_PARAM: Record<string, string> = { error: "ERROR", warn: "WARN", info: "INFO" };

function Facet({ label, count, max, tone = "", on, onClick }: { label: string; count: number; max: number; tone?: Tone; on?: boolean; onClick?: () => void }) {
  const body = (
    <>
      <span>{label}</span>
      <Meter value={max > 0 ? (count / max) * 100 : 0} tone={tone} />
      <em>{grouped(count)}</em>
    </>
  );
  return onClick ? (
    <button type="button" className={`dep facet${on ? " on" : ""}`} onClick={onClick} aria-pressed={on}>
      {body}
    </button>
  ) : (
    <div className="dep facet">{body}</div>
  );
}

export function LogFacets({
  levels,
  summary,
  level,
  service,
  namespace,
  onLevel,
  onService,
  onNamespace,
}: {
  levels?: LogLevelCounts;
  summary: UseQueryResult<LogsSummary>;
  level: string;
  service: string;
  namespace: string;
  onLevel: (v: string) => void;
  onService: (v: string) => void;
  onNamespace: (v: string) => void;
}) {
  const { t } = useI18n();
  const s = t.ui.logs;
  const lv: [string, number, Tone][] = levels ? [["error", levels.error, "crit"], ["warn", levels.warn, "warn"], ["info", levels.info, ""]] : [];
  const lvMax = Math.max(0, ...lv.map((x) => x[1]));
  const services = summary.data?.topServices ?? [];
  const svcMax = Math.max(0, ...services.map((x) => x.count));
  const namespaces = summary.data?.byNamespace ?? [];
  const nsMax = Math.max(0, ...namespaces.map((x) => x.count));
  return (
    <section className="card pad c3 facets">
      <h3>{s.facets.levels}</h3>
      {lv.length === 0 && <p className="sm mut2">{s.facets.none}</p>}
      {lv.map(([k, n, tone]) => (
        <Facet key={k} label={s.levels[k]} count={n} max={lvMax} tone={tone} on={level === k} onClick={() => onLevel(level === k ? "" : k)} />
      ))}
      <h3>
        {s.facets.services} · <span className="mut2">{s.facets.window5m}</span>
      </h3>
      {services.length === 0 && <p className="sm mut2">{s.facets.none}</p>}
      {services.map((x) => (
        <Facet key={x.service} label={x.service} count={x.count} max={svcMax} on={service === x.service} onClick={() => onService(service === x.service ? "" : x.service)} />
      ))}
      <h3>
        {s.facets.namespaces} · <span className="mut2">{s.facets.window5m}</span>
      </h3>
      {namespaces.length === 0 && <p className="sm mut2">{s.facets.none}</p>}
      {namespaces.map((x) => (
        <Facet key={x.namespace} label={x.namespace} count={x.count} max={nsMax} on={namespace === x.namespace} onClick={() => onNamespace(namespace === x.namespace ? "" : x.namespace)} />
      ))}
    </section>
  );
}
