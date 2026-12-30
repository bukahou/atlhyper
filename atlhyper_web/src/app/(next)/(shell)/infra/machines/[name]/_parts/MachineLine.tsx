"use client";

/** 没有数据时说清楚：多久了、最近一次在什么时候、可能是什么、磁盘上一次用了多少；有数据时不占地方 */
import type { Machine, MachineList } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { silentSpan } from "@/ui/machines/state-text";
import { AiLine } from "@/ui/primitives/layout";

export function MachineLine({ machine: m, intake }: { machine: Machine; intake: MachineList["intake"] }) {
  const { t } = useI18n();
  const s = t.ui.machines;
  const now = useNow();
  const values = { span: silentSpan(m, now, t), at: shortDateTime(m.lastSeenAt, now) };
  const lastDisk = m.diskPct === null ? "" : fill(s.page.lastDisk, { pct: Math.round(m.diskPct) });
  const said = {
    ok: "",
    unknown: s.intake[intake],
    waiting: s.intake[intake] || s.page.waiting,
    silent: [fill(s.page.silent, values), lastDisk].filter(Boolean).join(t.ui.join.sentence),
    off: [fill(s.page.off, values), lastDisk].filter(Boolean).join(t.ui.join.sentence),
  }[m.state];
  return said ? <AiLine className="c12">{said}</AiLine> : null;
}
