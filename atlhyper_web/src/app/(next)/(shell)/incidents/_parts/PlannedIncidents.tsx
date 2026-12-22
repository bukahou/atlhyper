"use client";

/**
 * 事件列表上方那条「计划内的中断 N 起」：直接写最近一次是什么、带出几起、断了多久、现在怎样；右边的按钮换到只列计划内的那张表。
 * 已经在只列计划内时照样写（列着的二十几行往往是一次带出来的），按钮回到全部事件。N 为 0 时不出（页面判断）。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { expectedRoundText } from "@/lib/incident/expected-round";
import { incidentPageQuery } from "@/queries/aiops";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";

interface Props {
  clusterId: string;
  count: number;
  /** 取几起：与只列计划内那张表的第一页相同，换过去不用再等 */
  page: number;
  /** 正在只列计划内的 */
  showing: boolean;
  onToggle: () => void;
}

export function PlannedIncidents({ clusterId, count, page, showing, onToggle }: Props) {
  const { t } = useI18n();
  const s = t.ui.expected.list;
  const now = useNow(60_000);
  const latest = useQuery(incidentPageQuery(clusterId, page, "all", "only")).data?.latestExpected;
  return (
    <div className="inc-planned">
      <Icon name="clock" />
      <p>
        <b>{fill(s.count, { n: count })}</b>
        {latest && <span>{expectedRoundText(latest, t.ui.expected, t.ui.incidents.duration, (iso) => shortDateTime(iso, now))}</span>}
        <small>{s.hint}</small>
      </p>
      <Btn small variant={showing ? "" : "primary"} onClick={onToggle}>{showing ? s.back : s.open}</Btn>
    </div>
  );
}
