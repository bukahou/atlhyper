"use client";

/**
 * 服务详情「运行时」页签：服务自己上报的运行时指标（各 Pod 合计）。连接池的状态、从什么时候起占满、
 * 在上报的 Pod 数都由后端给；这里只按状态代码选句子、画图。没上报时先引用接入体检里「运行时指标」那一项，再写怎么接入。时间范围跟顶栏。
 * 协程与内存两张图上的带是平时的范围（服务的基线，后端算好上下沿）；还在学时不画，图头写还在学。
 */
import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import type { RuntimePoint, ServiceRuntime, ServiceRuntimePool } from "@/api/runtime";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { formatBytes } from "@/lib/format";
import { serviceRuntimeQuery } from "@/queries/runtime";
import { PlotTile } from "@/ui/charts/PlotTile";
import { SharedMoment } from "@/ui/charts/shared-moment";
import { drawableBand, type TimePoint } from "@/ui/charts/timechart";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime, spanText } from "@/ui/format/time";
import { useUiRange, useUiRangeSpan } from "@/ui/hooks/useUiRange";
import { windowRangeOf } from "@/ui/hooks/windowRange";
import { Tiles } from "@/ui/infra/Tile";
import { MeterValue, Tag } from "@/ui/primitives/basic";
import { Card, CardBody, Kv } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { InsightView } from "@/ui/insight/InsightLine";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { ConformanceRuntimeLine } from "./ServiceConformance";

const pts = (points: RuntimePoint[]): TimePoint[] => points.map((p) => ({ t: Date.parse(p.at), v: p.value }));
const lastOf = (points: RuntimePoint[]) => (points.length > 0 ? points[points.length - 1].value : undefined);
const STATE_TONE: Record<string, "crit" | "warn" | ""> = { saturated: "crit", busy: "warn" };

/** env：与详情同一个环境（空串 = 未标环境；undefined = 不按环境筛） */
export function ServiceRuntimeTab({ namespace, name, env, color }: { namespace: string; name: string; env?: string; color: number }) {
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const query = useQuery(serviceRuntimeQuery(clusterId, namespace, name, windowRangeOf(range), env));
  if (!query.data) {
    return (
      <Card className="c12">
        <QueryBlock query={query} requireCluster>
          {() => null}
        </QueryBlock>
      </Card>
    );
  }
  return query.data.instrumented ? <RuntimeView data={query.data} color={color} /> : <NotInstrumented namespace={namespace} name={name} env={env} />;
}

function useRuntimeText() {
  const { t } = useI18n();
  const r = t.ui.services.runtime;
  const count = (v: number) => `${Math.round(v)}${r.charts.unitCount}`;
  const poolName = (p: ServiceRuntimePool) => p.name || r.pools.unnamed;
  return { t, r, count, poolName, ms: (v: number) => msText(v, t.ui.services.units) };
}

function RuntimeView({ data: d, color }: { data: ServiceRuntime; color: number }) {
  const { t, r, count, poolName, ms } = useRuntimeText();
  const c = r.charts;
  const span = useUiRangeSpan();
  // 图下面那行：这条线是什么、平时的范围（能画时）、还在学（不画）
  const legendOf = (what: string, range: ServiceRuntime["goroutinesBand"]) => (
    <>
      <span>{what}</span>
      {drawableBand(range) && <span className="usual-key"><i />{c.band}</span>}
      {range?.learning && <span>{fill(t.ui.services.detail.abnormal.learning, { n: range.samples, of: range.learnAfter })}</span>}
    </>
  );
  // 顶上那句与要画的连接池都由后端定：占满的连接池排在最前
  const satPool = d.pools.find((p) => p.state === "saturated");
  const goroutinesNow = lastOf(d.goroutines);
  const chartPool = satPool ?? d.pools[0];
  const heapNow = lastOf(d.heapBytes);
  const jvm = d.language === "jvm";
  const series = useMemo(() => {
    const one = (key: string, points: RuntimePoint[]) => [{ key, points: pts(points) }];
    return { used: one("used", chartPool?.usedSeries ?? []), pending: one("p50", chartPool?.pendingSeries ?? []), goroutines: one("goroutines", d.goroutines), heap: one("heap", d.heapBytes), gc: one("gc", d.gcPauseSeries) };
  }, [chartPool, d]);
  const shared = { span, empty: c.empty };
  return (
    <>
      {d.insight && <InsightView insight={d.insight} />}
      <div className={`c12 mg svc-plots hue${color}`}>
        <SharedMoment>
          <Tiles className="plots">
            {/* 在用的连接为主线，在排队的为细线，上限为虚线（没报上限时不画） */}
            {chartPool && (
              <PlotTile
                {...shared}
                title={fill(c.pool, { pool: poolName(chartPool) })}
                value={chartPool.used === null ? undefined : `${Math.round(chartPool.used)}${chartPool.max === null ? "" : ` / ${Math.round(chartPool.max)}`}`}
                layers={series.used}
                lines={series.pending}
                refValue={chartPool.max ?? undefined}
                format={count}
                legend={
                  <>
                    <span>{`${c.used} · ${c.poolSub}`}</span>
                    <span className="ln-p50"><i />{c.pending}</span>
                    {chartPool.max !== null && <span className="target-key"><i />{fill(c.poolMax, { n: Math.round(chartPool.max) })}</span>}
                  </>
                }
              />
            )}
            <PlotTile {...shared} title={jvm ? c.threads : c.goroutines} value={goroutinesNow === undefined ? undefined : count(goroutinesNow)} layers={series.goroutines} band={drawableBand(d.goroutinesBand)} format={count} legend={legendOf(c.goroutinesSub, d.goroutinesBand)} />
            <PlotTile {...shared} title={c.heap} value={heapNow === undefined ? undefined : formatBytes(heapNow, 1)} layers={series.heap} band={drawableBand(d.heapBytesBand)} scale="binary" format={(v) => formatBytes(v, 0)} legend={legendOf(jvm ? c.heapSubJvm : c.heapSubGo, d.heapBytesBand)} />
            {(jvm || d.gcPauseP99Ms !== null) && (
              <PlotTile {...shared} title={c.gc} value={d.gcPauseP99Ms === null ? undefined : ms(d.gcPauseP99Ms)} layers={series.gc} format={ms} legend={<span className="wrapc">{c.gcSub}</span>} />
            )}
          </Tiles>
        </SharedMoment>
        {/* Go 的约定里没有回收停顿：不占一格，写在图下面 */}
        {!jvm && d.gcPauseP99Ms === null && <p className="mg-no">{c.gcNone}</p>}
      </div>
      <PoolsCard pools={d.pools} />
      <SourceCard data={d} />
    </>
  );
}

function PoolsCard({ pools }: { pools: ServiceRuntimePool[] }) {
  const { r, poolName, ms } = useRuntimeText();
  const p = r.pools;
  return (
    <Card className="c7" title={p.title} aside={<span>{p.aside}</span>}>
      {pools.length === 0 ? (
        <div className="empty">{p.none}</div>
      ) : (
        <Table
          label={p.title}
          columns={[
            { key: "name", header: p.colName, width: "minmax(120px,1.3fr)" },
            { key: "used", header: p.colUsed, width: "minmax(140px,1.3fr)" },
            { key: "pending", header: p.colPending, width: "64px", align: "right" },
            { key: "wait", header: p.colWait, width: "150px", align: "right" },
            { key: "state", header: "", width: "84px", align: "right" },
          ]}
          rows={pools.map((pool) => {
            const tone = STATE_TONE[pool.state] ?? "";
            const used = pool.used === null ? "—" : String(Math.round(pool.used));
            const max = pool.max === null ? "—" : String(Math.round(pool.max));
            return {
              key: pool.name || "_",
              cells: {
                name: poolName(pool),
                used: (
                  <MeterValue value={pool.used !== null && pool.max ? (pool.used / pool.max) * 100 : 0} tone={tone}>
                    {`${used} / ${max}`}
                  </MeterValue>
                ),
                pending: <span className={`num${tone ? " hot" : ""}`}>{pool.pending === null ? "—" : Math.round(pool.pending)}</span>,
                wait: <span className="num">{pool.waitP95Ms === null ? "—" : ms(pool.waitP95Ms)}</span>,
                state: <Tag tone={tone}>{p.states[pool.state] ?? pool.state}</Tag>,
              },
            };
          })}
        />
      )}
    </Card>
  );
}

function SourceCard({ data: d }: { data: ServiceRuntime }) {
  const { t, r } = useRuntimeText();
  const s = r.source;
  const dur = t.ui.notify.duration;
  const step = d.stepSeconds < 60 ? fill(dur.seconds, { n: d.stepSeconds }) : spanText(d.stepSeconds, dur);
  return (
    <Card className="c5" title={s.title}>
      <CardBody>
        <Kv
          rows={[
            [s.from, s.fromValue],
            [s.step, fill(s.stepValue, { step })],
            ...(d.truncatedFrom ? [[s.truncated, fill(s.truncatedValue, { at: shortDateTime(d.truncatedFrom, new Date()) })] as [string, string]] : []),
            [s.language, s.languages[d.language] ?? d.language],
            [s.pods, d.pods.total > 0 ? fill(s.podsValue, { reporting: d.pods.reporting, total: d.pods.total }) : fill(s.podsValueNoTotal, { reporting: d.pods.reporting })],
            [s.metrics, d.metrics.map((m) => s.names[m] ?? m).join(t.ui.join.list)],
          ]}
        />
      </CardBody>
    </Card>
  );
}

/** 没上报：先引用接入体检里「运行时指标」那一项（收到了什么、类型对不对），再写接入办法 */
function NotInstrumented({ namespace, name, env }: { namespace: string; name: string; env?: string }) {
  const { r } = useRuntimeText();
  const n = r.none;
  return (
    <Card className="c12" title={n.title}>
      <CardBody>
        <ConformanceRuntimeLine namespace={namespace} name={name} env={env} />
        <p className="mut">{n.body}</p>
        <Kv rows={[["Go", n.go], ["Java", n.jvm], ["service.name", n.name]]} />
      </CardBody>
    </Card>
  );
}
