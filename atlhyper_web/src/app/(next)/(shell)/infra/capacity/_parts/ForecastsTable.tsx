"use client";

/**
 * 多久会用完：每一项现在用了多少、每周涨多少、多久用完、标签；点一行在左边看它的趋势。顺序由后端排好（最快的在前）。
 */
import type { CapacityForecastList } from "@/api/capacity";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { etaText, forecastLabel, forecastSub, forecastTag, weeklyText } from "@/ui/capacity/capacity-text";
import { MeterValue, Tag } from "@/ui/primitives/basic";
import { Table } from "@/ui/primitives/table";

/** 表本身（卡片外壳与标题由页面给） */
export function ForecastsTable({ list, picked, onPick }: { list: CapacityForecastList; picked: string; onPick?: (key: string) => void }) {
  const { t } = useI18n();
  const s = t.ui.capacity;
  const f = s.forecasts;
  return (
    <>
      {list.items.length === 0 ? (
        <div className="empty">{f.empty}</div>
      ) : (
        <Table
          label={f.title}
          columns={[
            { key: "what", header: f.colWhat, width: "minmax(140px,1.4fr)", wrap: true },
            { key: "now", header: f.colNow, width: "minmax(110px,1fr)" },
            { key: "weekly", header: f.colWeekly, width: "64px", align: "right" },
            { key: "eta", header: f.colEta, width: "84px", align: "right" },
            { key: "tag", header: "", width: "minmax(64px,auto)", align: "right" },
          ]}
          rows={list.items.map((it) => {
            const tag = forecastTag(it);
            const hot = tag.tone === "crit" || tag.tone === "warn";
            return {
              key: it.key,
              open: it.key === picked,
              onClick: onPick ? () => onPick(it.key) : undefined,
              cells: {
                what: (
                  <span className="two">
                    <b>{forecastLabel(it, s)}</b>
                    <small className="mono">{forecastSub(it, s)}</small>
                  </span>
                ),
                now: (
                  <MeterValue value={it.nowPct} tone={tag.tone}>
                    {Math.round(it.nowPct)}%
                  </MeterValue>
                ),
                weekly: <span className="num">{weeklyText(it, s)}</span>,
                eta: (
                  <span className={`num${hot ? " hot" : ""}`} title={it.eta.state === "insufficient_data" ? fill(f.insufficientNote, { n: it.days, min: list.params.minDays }) : undefined}>
                    {etaText(it, s)}
                  </span>
                ),
                tag: <Tag tone={tag.tone}>{f.tags[tag.key]}</Tag>,
              },
            };
          })}
        />
      )}
    </>
  );
}
