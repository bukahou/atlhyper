"use client";

/** 哪里不对，一样一行，要紧的在前（后端排）。没有不对时只有一句：正常，或为什么没有它自己的数、最近一次收到是什么时候 */
import type { MiddlewareSystem } from "@/api/middleware";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { toneOf } from "@/ui/middleware/SystemsTable";
import { findingNote, statusText } from "@/ui/middleware/texts";
import { paths } from "@/lib/paths";
import { Dot, UiLink } from "@/ui/primitives/basic";
import { AiLine, Card } from "@/ui/primitives/layout";
import { NeedText } from "@/ui/states/Locked";

export function SystemFindings({ system: x, addressHidden }: { system: MiddlewareSystem; addressHidden: boolean }) {
  const { t } = useI18n();
  const s = t.ui.middleware;
  const now = useNow();
  if (x.tracesOnly) {
    const { why, candidates } = x.tracesOnly;
    return (
      <AiLine className="c12">
        <b>{s.status.only_in_traces}{t.ui.join.sentence}</b>
        {s.traces.whyMore[why]}
        {candidates.map((c, i) => <span key={c.id}>{i > 0 && t.ui.join.list}<UiLink href={paths.middleware(c.id)}>{`${c.kindLabel} ${c.namespace}/${c.name}`}</UiLink></span>)}
        {addressHidden && why !== "no_address" && why !== "own_machine" && <>{t.ui.join.sentence}<NeedText need="traces.read" text={s.traces.addressHidden} /></>}
      </AiLine>
    );
  }
  if (x.findings.length === 0) {
    const lost = x.status.tone !== "ok";
    const more = [s.statusMore[x.status.code], lost && x.lastSeenAt ? fill(s.page.lastSeen, { at: shortDateTime(x.lastSeenAt, now) }) : ""].filter(Boolean);
    return (
      <AiLine className="c12">
        <b>{lost ? statusText(x.status.code, s) : s.page.fine}</b>
        {more.length > 0 && t.ui.join.sentence + more.join(t.ui.join.sentence)}
      </AiLine>
    );
  }
  return (
    <Card title={s.page.wrong} className="c12 mw-wrong">
      {x.findings.map((f) => (
        <div key={`${f.code}/${f.pod}`} className="inc">
          <Dot tone={toneOf(f.tone)} />
          <b>{statusText(f.code, s)}</b>
          <span>{findingNote(f, s, t.ui.what.middleware)}</span>
        </div>
      ))}
    </Card>
  );
}
