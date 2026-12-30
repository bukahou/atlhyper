"use client";

/**
 * 选中的入口：错误预算的走势（历史接口）、延迟分布（每个耗时区间的请求数）、响应结果（按状态码段的请求数）、出错的请求都在什么时候（SloErrorsCard）。
 * 这三块都是顶栏查看窗口里的数（说明里写明窗口）；达标与否、表里的预算按目标窗口，在上面的表里。
 */
import { ServiceName } from "@/ui/identity/ServiceName";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useCan } from "@/hooks/useCan";
import { Btn, UiLink } from "@/ui/primitives/basic";
import { paths } from "@/ui/paths";
import { LockedAction } from "@/ui/states/Locked";
import { TargetModal } from "./TargetModal";
import { CoverageNotes } from "./CoverageNotes";
import { SloErrorsCard } from "./SloErrorsCard";
import type { DomainSLOV2 } from "@/types/slo";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { sloDomainHistoryQuery, sloLatencyDistributionQuery } from "@/queries/observe-slo";
import { sloDomainInsightQuery } from "@/queries/insight";
import { InsightLine } from "@/ui/insight/InsightLine";
import { barsGeometry } from "@/ui/charts/bars";
import { useMeasuredWidth } from "@/ui/charts/useMeasuredWidth";
import { ChartCard, TimeChart } from "@/ui/charts/TimeChart";
import { grouped, msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { spanText } from "@/ui/format/time";
import { Meter, type Tone } from "@/ui/primitives/basic";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { budgetLeft, budgetLeftText } from "@/ui/slo/budget";

const CODE_TONE: Record<string, Tone> = { "5xx": "crit", "4xx": "warn" };

/** 一桶的上界：超出最后一个边界的那一桶（inf）写成「> 上一个边界」 */
const bound = (b: { le: number; inf?: boolean }, format: (v: number) => string) => (b.inf ? `> ${format(b.le)}` : format(b.le));

function Histogram({ buckets, format }: { buckets: { le: number; count: number; inf?: boolean }[]; format: (v: number) => string }) {
  const H = 134;
  const [box, width] = useMeasuredWidth();
  const g = barsGeometry(buckets.map((b) => ({ n: b.count })), ["n"], width, H);
  if (!g) return null;
  return (
    <div className="chart" ref={box} style={{ height: H + 16 }}>
      <svg width={width} height={H + 16} role="img">
        {g.bars.map((b, i) => (
          <g key={i}>
            <title>{`${bound(buckets[i], format)} · ${grouped(buckets[i].count)}`}</title>
            {b.segs.map((s) => (
              <rect key={s.key} x={b.x} y={s.y} width={b.w} height={Math.max(0.5, s.h)} rx={1.5} style={{ fill: "var(--series)" }} />
            ))}
          </g>
        ))}
        {[0, buckets.length - 1].map((i) => (
          <text key={i} x={i === 0 ? 0 : width} y={H + 13} textAnchor={i === 0 ? "start" : "end"} style={{ fontSize: 11, fill: "var(--fg3)" }}>
            {bound(buckets[i], format)}
          </text>
        ))}
      </svg>
    </div>
  );
}

export function DomainDetail({ id, domain, window, windowOptions }: { id?: string; domain: DomainSLOV2; window: string; windowOptions: number[] }) {
  const { t } = useI18n();
  const can = useCan();
  const [editing, setEditing] = useState(false);
  const s = t.ui.slo.detail;
  const units = t.ui.services.units;
  const { clusterId } = useCurrentCluster();
  const history = useQuery(sloDomainHistoryQuery(clusterId, domain.domain, window));
  const latency = useQuery(sloLatencyDistributionQuery(clusterId, domain.domain, window));
  const insight = useQuery(sloDomainInsightQuery(clusterId, domain.domain, window));
  // 后端说数据还太少、先不下结论时，预算曲线也不画
  const early = domain.partialData?.enough === false && domain.targetSummary !== null;
  const points = (early ? [] : (history.data?.history ?? [])).map((p) => ({ t: Date.parse(p.timestamp), v: p.errorBudget }));
  const last = points.length > 0 ? points[points.length - 1].v : undefined;
  const lastLeft = last === undefined ? undefined : budgetLeft(last, t.ui.slo.budgetExhausted);
  const services = domain.services.map((x) => x.serviceName).filter(Boolean);
  const windowName = t.ui.slo.windows[window] ?? window;
  return (
    <>
      <PageHeader
        id={id}
        className="c12 subh"
        title={<span className="mono">{domain.domain}</span>}
        desc={services.length > 0 ? fill(s.through, { services: services.join(t.ui.join.list) }) : ""}
        actions={
          can("slo.manage") ? (
            <Btn small onClick={() => setEditing(true)}>{t.ui.slo.target.edit}</Btn>
          ) : (
            <LockedAction need="slo.manage">{t.ui.slo.target.edit}</LockedAction>
          )
        }
      />
      <InsightLine query={insight} />
      <CoverageNotes domain={domain} windowName={windowName} />
      {editing && <TargetModal domain={domain} windowOptions={windowOptions} onClose={() => setEditing(false)} />}
      <ChartCard
        className="c5"
        title={s.budget}
        sub={fill(s.budgetSub, { window: windowName, days: history.data?.windowDays ?? domain.target.windowDays, step: spanText(history.data?.stepSeconds ?? 0, t.ui.time.span) })}
        value={lastLeft?.value}
        unit={lastLeft?.unit}
      >
        <QueryBlock signal="slo" query={history} requireCluster>
          {/* 刻度（0 / 50 / 100）照写百分数；超支时的读数（负数）写「已用完」 */}
          {() => <TimeChart points={points} yMax={100} format={(v) => (v < 0 ? budgetLeftText(v, t.ui.slo.budgetExhausted) : `${Math.round(v)}%`)} label={s.budget} empty={early ? t.ui.slo.tooEarly : s.empty} />}
        </QueryBlock>
      </ChartCard>
      <Card title={s.latency} aside={<span>{fill(s.latencySub, { window: windowName })}</span>} className="c4" pad>
        <QueryBlock query={latency} requireCluster isEmpty={(d) => d.buckets.length === 0} empty={s.empty}>
          {(d) => <Histogram buckets={d.buckets} format={(v) => fill(s.le, { ms: msText(v, units) })} />}
        </QueryBlock>
      </Card>
      <Card title={s.codes} aside={<span>{fill(s.codesSub, { window: windowName })}</span>} className="c3" pad>
        <QueryBlock query={latency} requireCluster isEmpty={(d) => d.statusCodes.length === 0} empty={s.empty}>
          {(d) => {
            const from = d.backends.filter((b) => b.errors5xx > 0);
            return (
              <>
                {d.statusCodes.map((c) => (
                  <div key={c.code} className="dep">
                    <span className="mono">{s.code[c.code] ?? c.code}</span>
                    <Meter value={d.totalRequests > 0 ? (c.count / d.totalRequests) * 100 : 0} tone={CODE_TONE[c.code] ?? ""} />
                    <em>{grouped(c.count)}</em>
                  </div>
                ))}
                {from.length > 0 && (
                  <>
                    <div className="mut2 xs">{s.errorsFrom}</div>
                    {from.map((b) => (
                      <div key={`${b.namespace}/${b.service}`} className="dep">
                        <UiLink href={paths.service(b.namespace, b.pageService)} ><ServiceName name={b.service} namespace={b.namespace} small /></UiLink>
                        <Meter value={b.sharePct} tone="crit" />
                        <em title={`${b.sharePct}%`}>{grouped(b.errors5xx)}</em>
                      </div>
                    ))}
                  </>
                )}
              </>
            );
          }}
        </QueryBlock>
      </Card>
      <SloErrorsCard domain={domain.domain} window={window} windowName={windowName} />
    </>
  );
}
