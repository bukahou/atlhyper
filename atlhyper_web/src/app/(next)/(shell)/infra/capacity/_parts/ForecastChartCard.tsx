"use client";

/**
 * 选中那一项的预测图：每天的最大用量 + 照现在的涨法往后推（虚线）+ 可能的范围。数据（含往后推的每一天）由后端给。
 * 「重算」按最新的数据重算这一项（capacity.refresh，1 级；后端只改这一项，同一集群一分钟内共用一次查询）。
 */
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { CapacityForecast, CapacityForecastDetail, CapacityForecastList } from "@/api/capacity";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { viewErrorCode } from "@/lib/view-error";
import { refreshCapacityForecastMutation } from "@/queries/capacity";
import { fill } from "@/ui/format/template";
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
          alertLine={detail.alertLine}
          fullLine={item.fullPct}
          empty={c.empty}
          text={{
            full: item.fullPct < 100 ? fill(c.fullPct, { pct: item.fullPct }) : c.full,
            alert: fill(c.alert, { pct: detail.alertLine }),
            today: c.today,
            actual: c.actual,
            projected: c.projected,
            range: (low, high) => fill(c.range, { low: Math.round(low), high: Math.round(high) }),
            filled: c.filled,
            fullAt: detail.fullAt ? fill(c.fullAt, { date: md(detail.fullAt) }) : null,
            label: fill(c.aria, { name }),
          }}
        />
      )}
      <div className="legend">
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
      {detail && detail.projection.length === 0 && <p className="xs mut2">{c.noProjection}</p>}
    </section>
  );
}
