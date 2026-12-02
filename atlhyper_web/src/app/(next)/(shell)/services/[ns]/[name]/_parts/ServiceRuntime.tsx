"use client";

/**
 * 服务详情「运行时」页签：服务自己上报的运行时指标（各 Pod 合计）。连接池的状态、从什么时候起占满、
 * 在上报的 Pod 数都由后端给；这里只按状态代码选句子、画图。没上报时写明怎么接入。时间范围跟顶栏。
 */
import { useQuery } from "@tanstack/react-query";
import type { RuntimePoint, ServiceRuntime, ServiceRuntimePool } from "@/api/runtime";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { formatBytes } from "@/lib/format";
import { serviceRuntimeQuery } from "@/queries/runtime";
import { ChartCard, TimeChart } from "@/ui/charts/TimeChart";
import type { TimePoint } from "@/ui/charts/timechart";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime, spanText } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { useUiRange } from "@/ui/hooks/useUiRange";
import { windowRangeOf } from "@/ui/hooks/windowRange";
import { MeterValue, Tag } from "@/ui/primitives/basic";
import { AiLine, Card, CardBody, Kv } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";

const pts = (points: RuntimePoint[]): TimePoint[] => points.map((p) => ({ t: Date.parse(p.at), v: p.value }));
const lastOf = (points: RuntimePoint[]) => (points.length > 0 ? points[points.length - 1].value : undefined);
const STATE_TONE: Record<string, "crit" | "warn" | ""> = { saturated: "crit", busy: "warn" };

export function ServiceRuntimeTab({ namespace, name }: { namespace: string; name: string }) {
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const query = useQuery(serviceRuntimeQuery(clusterId, namespace, name, windowRangeOf(range)));
  if (!query.data) {
    return (
      <Card className="c12">
        <QueryBlock query={query} requireCluster>
          {() => null}
        </QueryBlock>
      </Card>
    );
  }
  return query.data.instrumented ? <RuntimeView data={query.data} /> : <NotInstrumented />;
}

function useRuntimeText() {
  const { t } = useI18n();
  const r = t.ui.services.runtime;
  const count = (v: number) => `${Math.round(v)}${r.charts.unitCount}`;
  const poolName = (p: ServiceRuntimePool) => p.name || r.pools.unnamed;
  return { t, r, count, poolName, ms: (v: number) => msText(v, t.ui.services.units) };
}

function RuntimeView({ data: d }: { data: ServiceRuntime }) {
  const { r, count, poolName, ms } = useRuntimeText();
  const now = useNow(60_000);
  const c = r.charts;
  const saturated = d.anomalies.find((a) => a.code === "runtime.pool_saturated");
  const satPool = saturated ? d.pools.find((p) => p.name === saturated.pool) : undefined;
  const busy = d.pools.find((p) => p.state === "busy");
  const goroutinesNow = lastOf(d.goroutines);
  let line: React.ReactNode;
  if (satPool) {
    line = (
      <>
        <b>{fill(r.lineSaturated, { pool: poolName(satPool), pending: Math.round(satPool.pending ?? 0) })}</b>
        {saturated?.since && fill(r.lineSaturatedSince, { since: shortDateTime(saturated.since, now) })}
      </>
    );
  } else if (busy) {
    line = <b>{fill(r.lineBusy, { pool: poolName(busy), used: Math.round(busy.used ?? 0), max: Math.round(busy.max ?? 0) })}</b>;
  } else {
    line = (
      <>
        <b>{r.lineOk}</b>
        {fill(r.lineOkDetail, { goroutines: goroutinesNow === undefined ? "—" : Math.round(goroutinesNow), pools: d.pools.length === 0 ? r.poolsNone : r.poolsOk })}
      </>
    );
  }
  const chartPool = satPool ?? d.pools[0];
  const jvm = d.language === "jvm";
  return (
    <>
      <AiLine className="c12">{line}</AiLine>
      {chartPool && (
        <ChartCard
          className="c6"
          title={fill(c.pool, { pool: poolName(chartPool) })}
          sub={`${c.used} · ${c.poolSub}`}
          value={chartPool.used === null ? undefined : `${Math.round(chartPool.used)}${chartPool.max === null ? "" : ` / ${Math.round(chartPool.max)}`}`}
        >
          {/* 在用的连接为主线，在排队的为细线，上限为虚线（没报上限时不画） */}
          <TimeChart
            points={pts(chartPool.usedSeries)}
            format={count}
            label={c.used}
            empty={c.empty}
            extra={[{ label: c.pending, points: pts(chartPool.pendingSeries) }]}
            refLine={chartPool.max === null ? undefined : { value: chartPool.max, label: fill(c.poolMax, { n: Math.round(chartPool.max) }) }}
          />
        </ChartCard>
      )}
      <ChartCard className="c6" title={jvm ? c.threads : c.goroutines} sub={c.goroutinesSub} value={goroutinesNow === undefined ? undefined : count(goroutinesNow)}>
        <TimeChart points={pts(d.goroutines)} format={count} label={jvm ? c.threads : c.goroutines} empty={c.empty} />
      </ChartCard>
      <ChartCard className="c6" title={c.heap} sub={jvm ? c.heapSubJvm : c.heapSubGo} value={lastOf(d.heapBytes) === undefined ? undefined : formatBytes(lastOf(d.heapBytes) ?? 0, 1)}>
        <TimeChart points={pts(d.heapBytes)} format={(v) => formatBytes(v, 0)} label={c.heap} empty={c.empty} />
      </ChartCard>
      <ChartCard className="c6" title={c.gc} sub={c.gcSub} value={d.gcPauseP99Ms === null ? undefined : ms(d.gcPauseP99Ms)}>
        {d.gcPauseP99Ms === null && <div className="empty">{c.gcNone}</div>}
      </ChartCard>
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
            { key: "name", header: p.colName, width: "minmax(150px,1.3fr)" },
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
            [s.step, step],
            [s.language, s.languages[d.language] ?? d.language],
            [s.pods, d.pods.total > 0 ? fill(s.podsValue, { reporting: d.pods.reporting, total: d.pods.total }) : fill(s.podsValueNoTotal, { reporting: d.pods.reporting })],
            [s.metrics, d.metrics.map((m) => s.names[m] ?? m).join("、")],
          ]}
        />
      </CardBody>
    </Card>
  );
}

function NotInstrumented() {
  const { r } = useRuntimeText();
  const n = r.none;
  return (
    <Card className="c12" title={n.title}>
      <CardBody>
        <p className="mut">{n.body}</p>
        <Kv rows={[["Go", n.go], ["Java", n.jvm], ["service.name", n.name]]} />
      </CardBody>
    </Card>
  );
}
