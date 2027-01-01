"use client";

/**
 * 左侧的分布：服务、来源、命名空间，都来自柱图那份统计（与柱图同一个时间窗、同样的筛选条件）。
 * 点一项就按它筛（后端一次只接受一个值）。命名空间只在有两个以上时列出。
 * 服务按（服务，环境）一行，同名的几行靠什么分开由后端给（distinguishBy）。
 */
import type { LogHistogramResult } from "@/types/model/log";
import { useI18n } from "@/i18n/context";
import { longestNumber } from "@/lib/format/number";
import { Facet } from "@/ui/logs/Facet";
import { Skeleton } from "@/ui/primitives/basic";
import { ServiceName } from "@/ui/identity/ServiceName";
import { namespaceText } from "@/ui/services/outside";

/** 来源：应用自己报的 / 容器输出；空串 = 都看 */
export type LogSource = "" | "app" | "container";

/** 级别在后端的写法（筛选参数用）；「其他」= 不属于前三类的（后端按类别表排除） */
export const LEVEL_PARAM: Record<string, string> = { error: "ERROR", warn: "WARN", info: "INFO", other: "other" };

export function LogFacets({
  histogram,
  failed,
  kind,
  service,
  namespace,
  env,
  onKind,
  onService,
  onNamespace,
  onServiceEnv,
}: {
  /** 没有数据可列时的那一句：没取到（与柱图是同一份，重试在柱图那里），或集群还没上报；空串 = 还在取 */
  failed: string;
  histogram?: LogHistogramResult;
  /** 只看哪一种来源；空串 = 都看 */
  kind: LogSource;
  service: string;
  namespace: string;
  /** 同名服务按环境分行时点的是哪一行（空串 = 没有写环境）；null = 没点 */
  env: string | null;
  onKind: (v: LogSource) => void;
  onService: (v: string) => void;
  onNamespace: (v: string) => void;
  /** 同名服务按环境分行时，点一行同时定服务与环境 */
  onServiceEnv: (service: string, env: string | null) => void;
}) {
  const { t } = useI18n();
  const s = t.ui.logs;
  const sources = ([["app", histogram?.sources?.app], ["container", histogram?.sources?.container]] as const).filter(([k, n]) => (n ?? 0) > 0 || kind === k || (kind !== "" && n === null));
  const srcMax = Math.max(0, ...sources.map(([, n]) => n ?? 0));
  // 从容器收来的没有服务名，算在「来源」里
  const services = (histogram?.services ?? []).filter((x) => x.service !== "");
  const svcMax = Math.max(0, ...services.map((x) => x.count));
  const namespaces = histogram?.namespaces ?? [];
  const nsMax = Math.max(0, ...namespaces.map((x) => x.count));
  // 数字那一列按整栏里最长的数留宽：几段的条仍上下对齐，位数再多也写得全
  const digits = longestNumber([srcMax, svcMax, nsMax]);
  // 还没取到时不说「没有」
  const none = histogram ? <p className="sm mut2">{s.facets.none}</p> : failed ? <p className="sm mut2">{failed}</p> : <Skeleton width="60%" />;
  return (
    <section className="card pad c3 facets" style={{ "--digits": digits } as React.CSSProperties}>
      <h3>{s.facets.services}</h3>
      {services.length === 0 && none}
      {services.map((x) => {
        // 同名服务几个环境各一行（后端给 distinguishBy）：这一行按服务 + 环境筛；名字唯一的只按服务筛（与以前一样）
        const byEnv = x.distinguishBy !== "";
        const on = service === x.service && (!byEnv || env === x.environment);
        return (
          <Facet
            key={`${x.service}|${x.environment}`}
            label={<ServiceName name={x.service} environment={x.environment} withEnv={byEnv} small />}
            count={x.count}
            max={svcMax}
            on={on}
            onClick={() => (byEnv ? onServiceEnv(on ? "" : x.service, on ? null : x.environment) : onService(on ? "" : x.service))}
          />
        );
      })}
      {sources.length > 0 && <h3>{s.facets.sources}</h3>}
      {sources.map(([k, n]) => (
        <Facet key={k} label={s.sources[k]} count={n ?? null} max={srcMax} on={kind === k} onClick={() => onKind(kind === k ? "" : k)} />
      ))}
      {(namespaces.length > 1 || namespace !== "") && <h3>{s.facets.namespaces}</h3>}
      {(namespaces.length > 1 || namespace !== "") && namespaces.map((x) => (
        <Facet key={x.namespace} label={namespaceText(x.namespace, t.ui.services)} count={x.count} max={nsMax} on={namespace === x.namespace} onClick={() => onNamespace(namespace === x.namespace ? "" : x.namespace)} />
      ))}
    </section>
  );
}
