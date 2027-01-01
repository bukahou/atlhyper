"use client";

/** 它最近出过的事，还没好的在前；点一行进事件页。没有出过、没有查成各写一行 */
import type { MiddlewareIncident } from "@/api/middleware";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { paths } from "@/lib/paths";
import { Dot, UiLink } from "@/ui/primitives/basic";
import { PlainLine } from "@/ui/primitives/FoldCard";
import { Card } from "@/ui/primitives/layout";

export function SystemIncidents({ incidents }: { incidents: MiddlewareIncident[] | null }) {
  const { t } = useI18n();
  const s = t.ui.middleware.incidents;
  const said = t.ui.what.middleware;
  const now = useNow(60_000);
  if (!incidents || incidents.length === 0) return <Card className="c12"><PlainLine title={s.title}>{incidents ? s.none : s.unread}</PlainLine></Card>;
  return (
    <Card title={s.title} className="c12">
      {incidents.map((i) => {
        const from = shortDateTime(i.startedAt, now);
        return (
          <UiLink key={i.id} href={paths.incident(i.id)} className={`inc${i.resolvedAt ? " done" : ""}`}>
            <Dot tone={i.resolvedAt ? "" : "crit"} />
            <b>{said.problems[i.problem] ?? said.unknown}</b>
            <span>{i.resolvedAt ? fill(s.span, { from, to: shortDateTime(i.resolvedAt, now) }) : `${s.active} · ${fill(s.since, { from })}`}</span>
          </UiLink>
        );
      })}
    </Card>
  );
}
