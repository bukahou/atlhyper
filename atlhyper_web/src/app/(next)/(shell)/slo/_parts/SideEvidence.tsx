"use client";

/** 右边「依据」：还能错多少的走势、耗时分布、响应结果。都是顶栏所选那一段里的（上面写着是哪一段）；点开才取 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { sloDomainHistoryQuery, sloLatencyDistributionQuery } from "@/queries/observe-slo";
import type { DomainSLOV2 } from "@/types/slo";
import { barsGeometry } from "@/ui/charts/bars";
import { TimeChart } from "@/ui/charts/TimeChart";
import { useMeasuredWidth } from "@/ui/charts/useMeasuredWidth";
import { grouped, msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { spanText } from "@/lib/format/time";
import { ServiceName } from "@/ui/identity/ServiceName";
import { paths } from "@/lib/paths";
import type { Tone } from "@/types/tone";
import { Meter, UiLink } from "@/ui/primitives/basic";
import { budgetLeftText } from "@/ui/slo/budget";
import { isStoredWindow } from "@/ui/slo/view-window";
import { QueryBlock } from "@/ui/states/QueryBlock";

const CODE_TONE: Record<string, Tone> = { "5xx": "crit", "4xx": "warn" };

export function SideEvidence({ domain, window }: { domain: DomainSLOV2; window: string }) {
  const { t } = useI18n();
  const s = t.ui.slo.detail;
  const units = t.ui.services.units;
  const { clusterId } = useCurrentCluster();
  const history = useQuery(sloDomainHistoryQuery(clusterId, domain.domain, window));
  const latency = useQuery(sloLatencyDistributionQuery(clusterId, domain.domain, window));
  // 后端说数据还太少、先不下结论时，走势也不画
  const early = domain.outlook.code === "too_early";
  const points = (early ? [] : (history.data?.history ?? [])).map((p) => ({ t: Date.parse(p.timestamp), v: p.errorBudget }));
  return (
    <>
      <section>
        <h3>{s.budget}</h3>
        <QueryBlock signal="slo" query={history} requireCluster>
          {/* 刻度（0 / 50 / 100）照写百分数；超支时的读数（负数）写「已用完」 */}
          {(h) => (
            <>
              <TimeChart points={points} yMax={100} breakMs={isStoredWindow(window) ? h.stepSeconds * 1500 : undefined} format={(v) => (v < 0 ? budgetLeftText(v, t.ui.slo.budgetExhausted) : `${Math.round(v)}%`)} label={s.budget} empty={early ? t.ui.slo.tooEarly : s.empty} />
              <p className="xs mut2">{fill(s.budgetSub, { days: h.windowDays, step: spanText(h.stepSeconds, t.ui.time.span) })}</p>
            </>
          )}
        </QueryBlock>
      </section>
      <section>
        <h3>{s.latency}</h3>
        <QueryBlock query={latency} requireCluster isEmpty={(d) => d.buckets.length === 0} empty={s.empty}>
          {(d) => <Histogram buckets={d.buckets} format={(v) => fill(s.le, { ms: msText(v, units) })} />}
        </QueryBlock>
      </section>
      <section>
        <h3>{s.codes}</h3>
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
                {from.length > 0 && <div className="mut2 xs">{s.errorsFrom}</div>}
                {from.map((b) => (
                  <div key={`${b.namespace}/${b.service}`} className="dep">
                    <UiLink href={paths.service(b.namespace, b.pageService)}><ServiceName name={b.service} namespace={b.namespace} small /></UiLink>
                    <Meter value={b.sharePct} tone="crit" />
                    <em title={`${b.sharePct}%`}>{grouped(b.errors5xx)}</em>
                  </div>
                ))}
              </>
            );
          }}
        </QueryBlock>
      </section>
    </>
  );
}

/** 一桶的上界：超出最后一个边界的那一桶（inf）写成「> 上一个边界」 */
const bound = (b: { le: number; inf?: boolean }, format: (v: number) => string) => (b.inf ? `> ${format(b.le)}` : format(b.le));

function Histogram({ buckets, format }: { buckets: { le: number; count: number; inf?: boolean }[]; format: (v: number) => string }) {
  const H = 110;
  const [box, width] = useMeasuredWidth();
  const g = barsGeometry(buckets.map((b) => ({ n: b.count })), ["n"], width, H);
  return (
    <div className="chart" ref={box} style={{ height: H + 16 }}>
      {g && (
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
      )}
    </div>
  );
}
