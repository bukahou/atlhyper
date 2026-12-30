"use client";

/**
 * 装着一张面积图的一格：标题、右上角的数、图例，图铺到格子边上。指着哪一刻，右上角换成那一刻的（几张图一起，见 SharedMoment）。
 * 服务的请求 / 失败 / 耗时、Pod 的 CPU / 内存、运行时那几张共用；颜色由外面的 --m 定。
 */
import type { ReactNode } from "react";
import { Tile } from "@/ui/infra/Tile";
import { AreaChart, type AreaChartProps } from "./AreaChart";
import { valueAt } from "./area";
import { useMoment } from "./shared-moment";

export const PLOT_HEIGHT = 160;

interface PlotTileProps extends Omit<AreaChartProps, "label"> {
  className?: string;
  title: string;
  /** 没有指着图时的那个数；没有数据时不给 */
  value?: ReactNode;
  /** 那个数是什么（如「整段时间」），指着图时不写 */
  valueNote?: string;
  /** 标题下面的一句或图例 */
  legend?: ReactNode;
  /** 图下面的几句 */
  children?: ReactNode;
}

/** 右上角的数：指着图时是那一刻的，只有一层时才换 */
export function PlotValue({ layers, format, value, note }: Pick<PlotTileProps, "layers" | "format" | "value"> & { note?: string }) {
  const { at } = useMoment();
  const now = at === null || layers.length !== 1 ? undefined : valueAt(layers[0].points, at);
  const shown = now === undefined ? value : format(now);
  if (shown === undefined) return null;
  return <><strong>{shown}</strong>{now === undefined && note && <span>{note}</span>}</>;
}

export function PlotTile({ className, title, value, valueNote, legend, children, ...chart }: PlotTileProps) {
  return (
    <Tile className={`plot${className ? ` ${className}` : ""}`} title={title} aside={<PlotValue layers={chart.layers} format={chart.format} value={value} note={valueNote} />}>
      <p className="lg">{legend}</p>
      <AreaChart height={PLOT_HEIGHT} {...chart} label={title} />
      {children}
    </Tile>
  );
}
