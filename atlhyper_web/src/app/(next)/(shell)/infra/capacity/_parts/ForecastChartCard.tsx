"use client";

/**
 * 选中那一项的预测图：每天的最大用量 + 照现在的涨法往后推（虚线）+ 可能的范围。数据（含往后推的每一天）由后端给。
 * 主控存着更早的（节点内存、各分区）时接在左边，预测照旧只用最近那一段；太长时先画到占一半，点开看全部。
 * 「重算」按最新的数据重算这一项（capacity.refresh，1 级；后端只改这一项，同一集群一分钟内共用一次查询）。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { CapacityForecast, CapacityForecastDetail, CapacityForecastList } from "@/api/capacity";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { viewErrorCode } from "@/lib/view-error";
import { refreshCapacityForecastMutation } from "@/queries/capacity";
import { fill } from "@/lib/format/template";
import { diskVolumesText, forecastLabel, forecastSub, jumpsText } from "@/ui/capacity/capacity-text";
import { ForecastChart } from "@/ui/charts/ForecastChart";
import { Btn, Skeleton } from "@/ui/primitives/basic";
import { LockedAction } from "@/ui/states/Locked";
import { LoadFailed } from "@/ui/states/LoadFailed";
import type { UseQueryResult } from "@tanstack/react-query";

/** loading：列表还没取到；pending：这一项的详情还在取；failed / detailFailed：列表 / 详情没取到 */
export function ForecastChartCard({
  item,
  list,
  detail: detailQuery,
  loading,
}: {
  item: CapacityForecast | undefined;
  list: UseQueryResult<CapacityForecastList>;
  detail: UseQueryResult<CapacityForecastDetail>;
  loading: boolean;
}) {
  const detail = detailQuery.data;
  const { t } = useI18n();
  const s = t.ui.capacity;
  const c = s.chart;
  const can = useCan();
  const { clusterId } = useCurrentCluster();
  const refresh = useMutation(refreshCapacityForecastMutation(clusterId));
  const [allFor, setAllFor] = useState<string | null>(null); // 点开看全部的是哪一项
  if (list.isError && !list.data) {
    return (
      <section className="card cc c7">
        <LoadFailed query={list} />
      </section>
    );
  }
  if (loading) {
    return (
      <section className="card cc c7">
        <Skeleton width="60%" />
      </section>
    );
  }
  if (!item) {
    return (
      <section className="card cc c7">
        <div className="empty">{s.forecasts.empty}</div>
      </section>
    );
  }
  const name = forecastLabel(item, s);
  // 更早的先画到与「预测用的 + 往后推的」一样长：整年一次画完，往后推的那一段会挤得看不清
  const older = detail?.earlier?.points ?? [];
  const room = detail ? detail.history.length + detail.projection.length : 0;
  const earlier = allFor === item.key ? older : older.slice(-room);
  const onDisk = diskVolumesText(item, s, t.ui.join.list);
  const md = (day: string) => day.slice(5);
  return (
    <section className="card cc c7">
      <div className="cc-hd">
        <div>
          <b>{name}</b>
          <span className="mono">{forecastSub(item, s)}</span>
        </div>
        <strong>
          {Math.round(item.nowPct)}
          <small>{c.used}</small>
        </strong>
      </div>
      <div className="row">
        <span className="xs mut2 grow">
          {fill(c.nowSource[item.nowSource] ?? c.nowSource.daily_max, { pct: Math.round(item.nowPct) })}
          {jumpsText(item, s) && ` · ${jumpsText(item, s)}`}
        </span>
        {can("capacity.refresh") ? (
          <Btn
            small
            title={c.refreshHint}
            disabled={refresh.isPending}
            onClick={() =>
              refresh.mutate(item.key, {
                onSuccess: () => toast(c.refreshed),
                onError: (e) => toast.error(c.refreshFailed[viewErrorCode(e) ?? "other"] ?? c.refreshFailed.other),
              })
            }
          >
            {c.refresh}
          </Btn>
        ) : (
          <LockedAction need="capacity.refresh">{c.refresh}</LockedAction>
        )}
      </div>
      {onDisk && <p className="xs mut2">{onDisk}</p>}
      {detailQuery.isPending ? (
        <div className="chart" style={{ height: 230 }}>
          <Skeleton width="100%" />
        </div>
      ) : !detail ? (
        <LoadFailed query={detailQuery} />
      ) : (
        <ForecastChart
          history={detail.history}
          projection={detail.projection}
          earlier={earlier}
          alertLine={detail.alertLine}
          fullLine={item.fullPct}
          empty={c.empty}
          text={{
            full: item.fullPct < 100 ? fill(c.fullPct, { pct: item.fullPct }) : c.full,
            alert: fill(c.alert, { pct: detail.alertLine }),
            today: c.today,
            actual: c.actual,
            earlier: c.earlier.name,
            usedFrom: c.earlier.usedFrom,
            projected: c.projected,
            range: (low, high) => fill(c.range, { low: Math.round(low), high: Math.round(high) }),
            filled: c.filled,
            fullAt: detail.fullAt ? fill(c.fullAt, { date: md(detail.fullAt) }) : null,
            label: fill(c.aria, { name }),
          }}
        />
      )}
      <div className="legend">
        {earlier.length > 0 && (
          <span>
            <i className="s1" style={{ opacity: 0.45 }} />
            {c.earlier.name}
          </span>
        )}
        <span>
          <i className="s1" />
          {c.legendActual}
        </span>
        <span>
          <i className="dash" />
          {c.legendProjected}
        </span>
        <span>
          <i className="s1" style={{ opacity: 0.25 }} />
          {c.legendRange}
        </span>
      </div>
      {earlier.length > 0 && (
        <div className="row">
          <p className="xs mut2 grow">{fill(c.earlier.note, { days: list.data?.params.historyDays ?? room })}</p>
          {earlier.length < older.length && <Btn small onClick={() => setAllFor(item.key)}>{fill(c.earlier.all, { day: older[0].day })}</Btn>}
        </div>
      )}
      {detail?.earlier?.unread && <p className="xs mut2">{c.earlier.unread}</p>}
      {detail && detail.projection.length === 0 && <p className="xs mut2">{c.noProjection}</p>}
    </section>
  );
}
