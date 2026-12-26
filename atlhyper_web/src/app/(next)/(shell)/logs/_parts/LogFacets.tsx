"use client";

/**
 * 左侧的分布：级别、服务、命名空间、环境，都来自柱图那份统计（与柱图同一个时间窗、同样的筛选条件）。
 * 点级别、服务、命名空间或环境就按它筛（后端一次只接受一个值）；环境只在有两个以上时列出。
 * 服务按（服务，环境）一行，同名的几行靠什么分开由后端给（distinguishBy）。
 */
import type { LogHistogramResult } from "@/types/model/log";
import { useI18n } from "@/i18n/context";
import { grouped, longestNumber } from "@/ui/format/number";
import { Meter, Skeleton, type Tone } from "@/ui/primitives/basic";
import { distinguishText } from "@/ui/services/distinguish";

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
  failed,
  level,
  service,
  namespace,
  env,
  onLevel,
  onService,
  onNamespace,
  onEnv,
  onServiceEnv,
}: {
  /** 没有数据可列时的那一句：没取到（与柱图是同一份，重试在柱图那里），或集群还没上报；空串 = 还在取 */
  failed: string;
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
  /** 同名服务按环境分行时，点一行同时定服务与环境 */
  onServiceEnv: (service: string, env: string | null) => void;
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
  // 数字那一列按整栏里最长的数留宽：几段的条仍上下对齐，位数再多也写得全
  const digits = longestNumber([lvMax, svcMax, nsMax, envMax]);
  // 还没取到时不说「没有」
  const none = histogram ? <p className="sm mut2">{s.facets.none}</p> : failed ? <p className="sm mut2">{failed}</p> : <Skeleton width="60%" />;
  return (
    <section className="card pad c3 facets" style={{ "--digits": digits } as React.CSSProperties}>
      <h3>{s.facets.levels}</h3>
      {lv.length === 0 && none}
      {lv.map(([k, n, tone]) => (
        <Facet key={k} label={s.levels[k]} count={n} max={lvMax} tone={tone} on={level === k} onClick={() => onLevel(level === k ? "" : k)} />
      ))}
      <h3>{s.facets.services}</h3>
      {services.length === 0 && none}
      {services.map((x) => {
        // 同名服务几个环境各一行（后端给 distinguishBy）：这一行按服务 + 环境筛；名字唯一的只按服务筛（与以前一样）
        const byEnv = x.distinguishBy !== "";
        const tag = distinguishText({ ...x, namespace: "" }, t.ui.services);
        const on = service === x.service && (!byEnv || env === x.environment);
        // 从容器收来的日志没有服务名：列出条数（不列的话各行加起来对不上总数），按服务筛不到它们，所以不能点
        if (x.service === "") return <Facet key={`unnamed|${x.environment}`} label={s.facets.unnamed} count={x.count} max={svcMax} />;
        return (
          <Facet
            key={`${x.service}|${x.environment}`}
            label={tag ? `${x.service} · ${tag}` : x.service}
            count={x.count}
            max={svcMax}
            on={on}
            onClick={() => (byEnv ? onServiceEnv(on ? "" : x.service, on ? null : x.environment) : onService(on ? "" : x.service))}
          />
        );
      })}
      <h3>{s.facets.namespaces}</h3>
      {namespaces.length === 0 && none}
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
