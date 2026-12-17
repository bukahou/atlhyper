"use client";

/**
 * 剖析页签里「抓过的」：点一条看那一次（列表与谁抓的由后端给）。
 */
import type { ProfileSummary } from "@/api/profiles";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Card } from "@/ui/primitives/layout";

export function ProfileHistory({
  items,
  current,
  onPick,
  failed,
}: {
  items: ProfileSummary[];
  current: string | null;
  onPick: (id: string) => void;
  failed: boolean;
}) {
  const { t } = useI18n();
  const p = t.ui.profiles;
  const now = useNow(60_000);
  return (
    <Card
      title={p.history}
      aside={<span>{p.historyAside}</span>}
      className="c5"
    >
      {items.length === 0 ? (
        <div className="empty">{failed ? t.ui.states.loadFailed : p.noneYet}</div>
      ) : (
        items.map((x) => (
          <button
            key={x.id}
            type="button"
            className={`inc${x.id === current ? "" : " done"}`}
            onClick={() => onPick(x.id)}
            aria-pressed={x.id === current}
          >
            <i className={`dot${x.id === current ? " acc" : ""}`} />
            <b>
              {[
                shortDateTime(x.capturedAt, now),
                p.kindShort[x.kind] ?? x.kind,
                x.pod,
              ].join(" · ")}
            </b>
            <span>
              {x.requestedBy.kind === "plan"
                ? fill(p.byPlan, { id: x.requestedBy.planId })
                : x.requestedBy.name}
            </span>
          </button>
        ))
      )}
    </Card>
  );
}
