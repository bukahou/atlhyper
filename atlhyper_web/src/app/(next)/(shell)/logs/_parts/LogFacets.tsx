"use client";

/**
 * 左侧的分布：级别、服务、命名空间、环境，都来自柱图那份统计（与柱图同一个时间窗、同样的筛选条件）。
 * 点级别、服务、命名空间或环境就按它筛（后端一次只接受一个值）；环境只在有两个以上时列出。
 */
import type { LogHistogramResult } from "@/types/model/log";
import { useI18n } from "@/i18n/context";
import { grouped } from "@/ui/format/number";
import { Meter, type Tone } from "@/ui/primitives/basic";

/** 级别在后端的写法（筛选参数用）；「其他」= 不属于前三类的（后端按类别表排除） */
export const LEVEL_PARAM: Record<string, string> = { error: "ERROR", warn: "WARN", info: "INFO", other: "other" };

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
  histogram,
  level,
  service,
  namespace,
  env,
  onLevel,
  onService,
  onNamespace,
  onEnv,
}: {
  histogram?: LogHistogramResult;
  level: string;
  service: string;
  namespace: string;
  /** null = 全部环境，空串 = 未标环境 */
  env: string | null;
  onLevel: (v: string) => void;
  onService: (v: string) => void;
  onNamespace: (v: string) => void;
  onEnv: (v: string | null) => void;
}) {
  const { t } = useI18n();
  const s = t.ui.logs;
  const levels = histogram?.levels;
  const lv: [string, number, Tone][] = levels ? [["error", levels.error, "crit"], ["warn", levels.warn, "warn"], ["info", levels.info, ""], ["other", levels.other, ""]] : [];
  const lvMax = Math.max(0, ...lv.map((x) => x[1]));
  const services = histogram?.services ?? [];
  const svcMax = Math.max(0, ...services.map((x) => x.count));
  const namespaces = histogram?.namespaces ?? [];
  const nsMax = Math.max(0, ...namespaces.map((x) => x.count));
  const envs = histogram?.environments ?? [];
  const envMax = Math.max(0, ...envs.map((x) => x.count));
  const se = t.ui.services.env;
  return (
    <section className="card pad c3 facets">
      <h3>{s.facets.levels}</h3>
      {lv.length === 0 && <p className="sm mut2">{s.facets.none}</p>}
      {lv.map(([k, n, tone]) => (
        <Facet key={k} label={s.levels[k]} count={n} max={lvMax} tone={tone} on={level === k} onClick={() => onLevel(level === k ? "" : k)} />
      ))}
      <h3>{s.facets.services}</h3>
      {services.length === 0 && <p className="sm mut2">{s.facets.none}</p>}
      {services.map((x) => (
        <Facet key={x.service} label={x.service} count={x.count} max={svcMax} on={service === x.service} onClick={() => onService(service === x.service ? "" : x.service)} />
      ))}
      <h3>{s.facets.namespaces}</h3>
      {namespaces.length === 0 && <p className="sm mut2">{s.facets.none}</p>}
      {namespaces.map((x) => (
        <Facet key={x.namespace} label={x.namespace} count={x.count} max={nsMax} on={namespace === x.namespace} onClick={() => onNamespace(namespace === x.namespace ? "" : x.namespace)} />
      ))}
      {envs.length > 1 && (
        <>
          <h3>{se.switchLabel}</h3>
          {envs.map((x) => (
            <Facet key={`env:${x.environment}`} label={x.environment || se.unlabeled} count={x.count} max={envMax} on={env === x.environment} onClick={() => onEnv(env === x.environment ? null : x.environment)} />
          ))}
        </>
      )}
    </section>
  );
}
