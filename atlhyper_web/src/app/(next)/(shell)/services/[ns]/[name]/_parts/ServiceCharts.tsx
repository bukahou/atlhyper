"use client";

/**
 * 三张图：请求、失败、耗时（P95 为主，P50 / P99 为细线，目标为虚线）。数据是详情接口给的、与顶栏同一个时间窗的分桶曲线；
 * 标题里的数是整段时间的，与顶上那句、清单里的同一个数，指着哪一刻三张一起换成那一刻的。横带是平时的范围（延迟的基线里只有 P99），
 * 还在学时不画、写还在学。目标取转到这个服务的域名里最紧的 P95 目标。都由后端算好。
 */
import { useMemo, type ReactNode } from "react";
import type { ServiceDetailView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { AreaChart, type AreaLayer } from "@/ui/charts/AreaChart";
import { valueAt } from "@/ui/charts/area";
import type { MergedMarkText, TimeMark } from "@/ui/charts/marks";
import { SharedMoment, useMoment } from "@/ui/charts/shared-moment";
import { drawableBand } from "@/ui/charts/timechart";
import { msText, percentText, rpsText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { windowText } from "@/ui/format/time";
import { useUiRangeSpan } from "@/ui/hooks/useUiRange";
import { useIdentity } from "@/ui/identity/useIdentity";
import { Tile, Tiles } from "@/ui/infra/Tile";
import { usualRangeText } from "@/ui/services/usual-range";
import { NoTelemetry, useNoTelemetry } from "@/ui/states/NoTelemetry";
import { StaleMark } from "@/ui/states/Stale";

type Band = ServiceDetailView["series"]["p99Band"];

/** marks：三张图上同一组竖标记（发布），挤在一起的合成一条，字由 mergedMark 给；foot：图下面的一行（发布、平时的范围） */
export function ServiceCharts({ detail, marks, mergedMark, foot }: { detail: ServiceDetailView; marks: TimeMark[]; mergedMark: MergedMarkText; foot?: ReactNode }) {
  const { series, latencyTarget, service } = detail;
  const { t } = useI18n();
  const s = t.ui.services;
  const c = s.detail.charts;
  const noTelemetry = useNoTelemetry();
  const { color } = useIdentity()(service);
  const lines = useMemo(() => {
    const at = series.at.map((x) => Date.parse(x));
    const of = (key: string, values: number[]): AreaLayer => ({ key, points: values.map((v, i) => ({ t: at[i], v })) });
    return { rps: [of("rps", series.rps)], error: [of("error", series.errorPct)], p95: [of("p95", series.p95Ms)], others: [of("p50", series.p50Ms), of("p99", series.p99Ms)] };
  }, [series]);
  const ms = (v: number) => msText(v, s.units);
  const shared = { marks, mergedMark };
  return (
    <div className={`c12 mg svc-plots hue${color}`}>
      {noTelemetry ? <NoTelemetry /> : (
        <StaleMark signal="traces">
          <SharedMoment>
            <Tiles className="plots">
              <Plot {...shared} name="rps" title={c.rps} whole={service.rps} layers={lines.rps} band={series.rpsBand} format={(v) => rpsText(v, s.units.perSec)} />
              <Plot {...shared} name={service.errorPct > 0 ? "error" : "none"} title={c.error} whole={service.errorPct} layers={lines.error} band={series.errorBand} format={(v) => `${percentText(v, 2)}%`} />
              <Plot {...shared} name="latency" title={c.latency} whole={service.p95Ms} layers={lines.p95} others={lines.others} band={series.p99Band} bandOf="P99" target={latencyTarget?.p95Ms} format={ms} />
            </Tiles>
          </SharedMoment>
        </StaleMark>
      )}
      <p className="mg-no">{fill(c.step, { step: windowText(series.stepSeconds, t.ui.time.span) })}</p>
      {foot}
    </div>
  );
}

interface PlotProps {
  /** 决定颜色：失败过的是红的，其余是这个服务的颜色 */
  name: string;
  title: string;
  /** 整段时间的那个数 */
  whole: number;
  layers: AreaLayer[];
  /** 另画的细线，键就是图例里的名字（p50、p99） */
  others?: AreaLayer[];
  band: Band;
  /** 平时的范围说的不是主线时，写明是哪一个的 */
  bandOf?: string;
  target?: number;
  format: (v: number) => string;
  marks: TimeMark[];
  mergedMark: MergedMarkText;
}

function Plot({ name, title, whole, layers, others, band, bandOf, target, format, marks, mergedMark }: PlotProps) {
  const { t } = useI18n();
  const s = t.ui.services;
  const c = s.detail.charts;
  const span = useUiRangeSpan();
  const { at } = useMoment();
  const now = at === null ? undefined : valueAt(layers[0].points, at);
  const usual = band && !band.learning ? usualRangeText(band, s.detail.abnormal, s.units) : "";
  return (
    <Tile
      className={`plot svc-${name}`}
      title={title}
      aside={<><strong>{format(now ?? whole)}</strong>{now === undefined && <span>{c.overall}</span>}</>}
    >
      <p className="lg">
        {others?.map((o) => {
          const v = valueAt(o.points, at);
          return <span key={o.key} className={`ln-${o.key}`}><i />{o.key.toUpperCase()} <em>{v === undefined ? "—" : format(v)}</em></span>;
        })}
        {usual && <span className="usual-key"><i />{bandOf ? `${bandOf} ${usual}` : usual}</span>}
        {band?.learning && <span>{fill(s.detail.abnormal.learning, { n: band.samples, of: band.learnAfter })}</span>}
        {target !== undefined && <span className="target-key"><i />{fill(c.target, { ms: format(target) })}</span>}
      </p>
      <AreaChart layers={layers} lines={others} label={title} format={format} span={span} band={drawableBand(band)} refValue={target} marks={marks} mergedMark={mergedMark} height={160} empty={c.empty} />
    </Tile>
  );
}
