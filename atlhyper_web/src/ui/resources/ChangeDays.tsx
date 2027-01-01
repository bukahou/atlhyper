"use client";

/**
 * 变更按天分段：分天、之后变差了的排最前、哪些是平常事都由后端给。
 * 平常事（作业跑成了、定时任务开始、HPA 自己伸缩）收成一行，写明各几条，点开看
 */
import { useState } from "react";
import type { ChangeDay } from "@/api/changes";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { Icon } from "@/ui/primitives/icons";
import { ChangeRow } from "./ChangeRow";
import { dayLabel } from "./day-label";

export function ChangeDays({ days, now }: { days: ChangeDay[]; now: Date }) {
  const { t, language } = useI18n();
  const s = t.ui.resources.changesPage;
  return days.map((d) => (
    <section key={d.date} className="chg-day">
      <h3>
        {dayLabel(d.date, now, s, language)}
        <small>{fill(s.dayCount, { n: d.rows.length + d.routine.length })}</small>
      </h3>
      {d.rows.map((row) => <ChangeRow key={row.id} row={row} now={now} showEntity clockOnly />)}
      {d.routine.length > 0 && <Routine day={d} now={now} />}
    </section>
  ));
}

function Routine({ day, now }: { day: ChangeDay; now: Date }) {
  const { t } = useI18n();
  const s = t.ui.resources.changesPage;
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" className="chg-routine" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
        <span>{fill(s.routine, { n: day.routine.length })}</span>
        <small>{day.routineKinds.map((k) => fill(s.routineKinds[k.kind] ?? `${s.kinds[k.kind] ?? k.kind} {n}`, { n: k.count })).join(t.ui.join.list)}</small>
        <Icon name="right" />
      </button>
      {open && day.routine.map((row) => <ChangeRow key={row.id} row={row} now={now} showEntity clockOnly />)}
    </>
  );
}
