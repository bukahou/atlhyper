"use client";

/** 一套的曲线，跟着顶栏的时间：一样一张，一个实例一条（主在前，画成面积，其余画线）；指着哪一刻几张一起看那一刻 */
import { useMemo } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { MiddlewareHistory } from "@/api/middleware";
import { useI18n } from "@/i18n/context";
import { PlotTile } from "@/ui/charts/PlotTile";
import { SharedMoment, useMoment } from "@/ui/charts/shared-moment";
import { valueAt } from "@/ui/charts/area";
import { fill } from "@/ui/format/template";
import { useUiRangeSpan } from "@/ui/hooks/useUiRange";
import { Tiles } from "@/ui/infra/Tile";
import { curveCharts, type CurveChart } from "@/ui/middleware/curves";
import { amountText } from "@/ui/middleware/texts";
import { PlainLine } from "@/ui/primitives/FoldCard";
import { Card } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { StaleMark } from "@/ui/states/Stale";

export function SystemCharts({ history }: { history: UseQueryResult<MiddlewareHistory["curves"]> }) {
  const { t } = useI18n();
  const s = t.ui.middleware.charts;
  const { charts, quiet } = useMemo(() => curveCharts(history.data ?? []), [history.data]);
  if (!history.data) {
    return <Card title={s.title} className="c12"><QueryBlock query={history}>{() => null}</QueryBlock></Card>;
  }
  if (charts.length === 0) return <Card className="c12"><PlainLine title={s.title}>{s.empty}</PlainLine></Card>;
  return (
    <div className="c12 mg mw-plots">
      <StaleMark signal="metrics">
        <SharedMoment>
          <Tiles className="plots">{charts.map((c) => <CurvePlot key={`${c.key}/${c.role}`} chart={c} />)}</Tiles>
        </SharedMoment>
      </StaleMark>
      {quiet.length > 0 && <p className="mg-no">{fill(s.quiet, { what: quiet.map((k) => s.names[k] ?? k).join(t.ui.join.list) })}</p>}
    </div>
  );
}

function CurvePlot({ chart: c }: { chart: CurveChart }) {
  const { t } = useI18n();
  const s = t.ui.middleware;
  const span = useUiRangeSpan();
  const { at } = useMoment();
  const format = (v: number) => amountText(c.key, v, t.ui.services.units);
  const [first, ...rest] = c.curves;
  const layers = useMemo(() => [first.layer], [first]);
  const lines = useMemo(() => rest.map((x) => x.layer), [rest]);
  const say = (points: (typeof first)["layer"]["points"]) => {
    const v = valueAt(points, at);
    return v === undefined ? "—" : format(v);
  };
  const name = s.charts.names[c.key] ?? c.key;
  return (
    <PlotTile
      title={c.role ? `${name} · ${s.instances.roles[c.role] ?? c.role}` : name}
      value={c.curves.length === 1 ? say(first.layer.points) : undefined}
      layers={layers}
      lines={lines}
      format={format}
      span={span}
      yMax={c.key === "hitPct" ? 100 : undefined}
      scale={c.key === "memory" || c.key === "storage" ? "binary" : undefined}
      empty={s.charts.empty}
      legend={c.curves.length === 1 ? <span>{first.pod}</span> : c.curves.map((x) => <span key={x.pod} className={`lay-${x.layer.key}`}><i />{x.pod} <em>{say(x.layer.points)}</em></span>)}
    />
  );
}
