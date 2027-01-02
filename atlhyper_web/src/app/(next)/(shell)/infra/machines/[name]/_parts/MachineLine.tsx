"use client";

/** 没有数据时说清楚：多久了、最近一次在什么时候、可能是什么、磁盘上一次用了多少；有数据时写要看的脚本与容器、系统里不对的，都好时不占地方 */
import type { Machine, MachineDetail, MachineList } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { attentionText } from "@/ui/machines/attention-text";
import { silentSpan } from "@/ui/machines/state-text";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { AiLine } from "@/ui/primitives/layout";

export function MachineLine({ machine: m, intake, detail }: { machine: Machine; intake: MachineList["intake"]; detail: MachineDetail | undefined }) {
  const { t } = useI18n();
  const s = t.ui.machines;
  const now = useNow();
  const phrase = usePhraseText();
  const attention = attentionText(detail, t);
  const notes = (detail?.notes ?? []).map(phrase);
  const values = { span: silentSpan(m, now, t), at: shortDateTime(m.lastSeenAt, now) };
  const lastDisk = m.diskPct === null ? "" : fill(s.page.lastDisk, { pct: Math.round(m.diskPct) });
  const said = {
    ok: [attention && notes.length > 0 ? attention + t.ui.join.stop : attention, ...notes].filter(Boolean).join(t.ui.join.sentence),
    unknown: s.intake[intake],
    waiting: s.intake[intake] || s.page.waiting,
    silent: [fill(s.page.silent, values), lastDisk].filter(Boolean).join(t.ui.join.sentence),
    off: [fill(s.page.off, values), lastDisk].filter(Boolean).join(t.ui.join.sentence),
  }[m.state];
  return said ? <AiLine className="c12">{said}</AiLine> : null;
}
