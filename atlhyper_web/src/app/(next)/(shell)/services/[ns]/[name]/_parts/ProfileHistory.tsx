"use client";

/**
 * 剖析页签里「抓过的」：点一条看那一次（列表与谁抓的由后端给）。
 */
import type { ProfileSummary } from "@/api/profiles";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Card, Empty } from "@/ui/primitives/layout";
import { LoadFailed } from "@/ui/states/LoadFailed";
import type { UseQueryResult } from "@tanstack/react-query";

export function ProfileHistory({
  query,
  current,
  onPick,
}: {
  query: UseQueryResult<{ items: ProfileSummary[] }>;
  current: string | null;
  onPick: (id: string) => void;
}) {
  const items = query.data?.items ?? [];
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
        query.isError ? <LoadFailed query={query} /> : <Empty>{query.isPending ? t.ui.states.loading : p.noneYet}</Empty>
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
