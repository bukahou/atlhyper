"use client";

/**
 * 归并关系卡的「被连带」一栏：被这一起连带、自己没开事件的对象（对象、经哪条路、失败次数、峰值错误率、证据来源、首次与最近）。
 * 一类证据都没取到过时写「没取到调用数据」，不写成「没有」。说法全由后端给码
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { affectedLimitText, affectedRowText, affectedUncheckedText } from "@/lib/incident/affected";
import { fillTemplate } from "@/lib/incident/view-format";
import { Tag } from "@/ui/primitives/basic";
import { rowTime } from "@/lib/format/time";

export function IncidentAffectedList({ detail }: { detail: IncidentDetail }) {
  const { t } = useI18n();
  const g = t.aiops.grouping;
  if (detail.impactsStatus === "no_data") {
    return <p className="sm mut2">{g.affectedNoData}</p>;
  }
  const unchecked = affectedUncheckedText(detail.impactsUnchecked, g);
  const limit = affectedLimitText(detail.impactsLimit, g);
  return (
    <>
      {detail.impacts.map((a) => {
        const row = affectedRowText(a, g);
        return (
          <div key={row.key} className="inc">
            <Tag>{row.kind}</Tag>
            <b className="mono">{row.name}</b>
            <span>{row.via}</span>
            <span>{row.failed}</span>
            {row.peak && <span>{row.peak}</span>}
            <span className="mut2">{row.source}</span>
            <span className="mut2">{fillTemplate(g.affectedSeen, { first: rowTime(a.firstSeen, true), last: rowTime(a.lastSeen, true) })}</span>
          </div>
        );
      })}
      {limit && <p className="sm mut2">{limit}</p>}
      {unchecked && <p className="sm mut2">{unchecked}</p>}
    </>
  );
}
