"use client";

/**
 * 多久会用完：每一项现在用了多少、每周涨多少、多久用完（下面是标签）；点一行在左边看它的趋势。顺序由后端排好（最快的在前）。
 */
import type { CapacityForecastList } from "@/api/capacity";
import { useI18n } from "@/i18n/context";
import { etaReason, etaText, forecastLabel, forecastSub, forecastTag, jumpsText, weeklyText } from "@/ui/capacity/capacity-text";
import { MeterValue, Tag } from "@/ui/primitives/basic";
import { useFirstRows } from "@/ui/primitives/MoreRows";
import { Table } from "@/ui/primitives/table";

/** 左边是一张图那么高：先列最快用完的几项。每一项的说明在这里只写一行，选中的那一项在图上写全 */
const SHOWN = 5;

/** 表本身（卡片外壳与标题由页面给） */
export function ForecastsTable({ list, picked, onPick }: { list: CapacityForecastList; picked: string; onPick?: (key: string) => void }) {
  const { t } = useI18n();
  const s = t.ui.capacity;
  const f = s.forecasts;
  const { shown, more } = useFirstRows(list.items, SHOWN);
  return (
    <>
      {list.items.length === 0 ? (
        <div className="empty">{f.empty}</div>
      ) : (
        <Table
          ownPhone
          label={f.title}
          columns={[
            // 卡片只占五列宽：标签放在「多久用完」那一格里（不单独占一列），窄的列允许换行，整张表在卡片里放得下
            { key: "what", header: f.colWhat, width: "minmax(100px,1.8fr)" },
            { key: "now", header: f.colNow, width: "minmax(102px,1fr)" },
            { key: "weekly", header: f.colWeekly, width: "64px", align: "right", wrap: true },
            { key: "eta", header: f.colEta, width: "84px", align: "right", wrap: true },
          ]}
          rows={shown.map((it) => {
            const tag = forecastTag(it);
            const hot = tag.tone === "crit" || tag.tone === "warn";
            // 先不估的（数据不够 / 刚跳上去）只写一句原因，后面几列留空
            const reason = etaReason(it, list.params.minDays, s);
            const jumps = jumpsText(it, s);
            return {
              key: it.key,
              open: it.key === picked,
              onClick: onPick ? () => onPick(it.key) : undefined,
              cells: {
                what: (
                  <span className="two">
                    <b>{forecastLabel(it, s)}</b>
                    <small>{[reason, forecastSub(it, s), jumps].filter(Boolean).join(" · ")}</small>
                  </span>
                ),
                now: (
                  <MeterValue value={it.nowPct} tone={tag.tone}>
                    {Math.round(it.nowPct)}%
                  </MeterValue>
                ),
                weekly: reason ? null : <span className="num">{weeklyText(it, s)}</span>,
                eta: (
                  <span className="fc-eta">
                    {!reason && <span className={`num${hot ? " hot" : ""}`}>{etaText(it, s)}</span>}
                    {(!reason || hot) && <Tag tone={tag.tone}>{f.tags[tag.key]}</Tag>}
                  </span>
                ),
              },
            };
          })}
        />
      )}
      {more}
    </>
  );
}
