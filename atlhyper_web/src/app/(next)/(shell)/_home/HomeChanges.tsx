"use client";

/** 总览上最近的变更：取前几条，标题旁链到变更页；作业跑成、HPA 自己伸缩这类平常事不列，只有它们时写一句。窗口长短由后端随数据给（window），这里只换成话 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { changesQuery } from "@/queries/changes";
import { fill } from "@/lib/format/template";
import { lastWindowText } from "@/lib/format/window";
import { useNow } from "@/ui/hooks/useNow";
import { paths } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { ChangeRow } from "@/ui/resources/ChangeRow";
import { changesEmptyText } from "@/ui/resources/changes-empty";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function HomeChanges({ clusterId, className, shown }: { clusterId: string; className: string; shown: number }) {
  const { t } = useI18n();
  const h = t.ui.home.changes;
  const now = useNow(60_000);
  const query = useQuery(changesQuery(clusterId, { limit: shown, without_routine: "true" }));
  const total = query.data?.total ?? 0;
  // 不给时间窗：后端取默认的一段（window 写明）
  const win = query.data ? lastWindowText(query.data.window, t.ui.home.win) : "";
  const routineOnly = total > 0 && query.data?.rows.length === 0;
  return (
    <Card title={h.title} aside={!routineOnly && <UiLink href={paths.changes()}>{total > 0 ? fill(h.asideCount, { window: win, n: total }) : h.aside}</UiLink>} className={className}>
      <QueryBlock
        query={query}
        requireCluster
        isEmpty={(d) => d.rows.length === 0}
        empty={routineOnly ? <UiLink href={paths.changes()}>{fill(h.routineOnly, { window: win, n: total })}</UiLink> : changesEmptyText(query.data, fill(h.empty, { window: win }), h.emptySince)}
      >
        {(d) => (
          <div className="chg-list">
            {d.rows.map((c) => (
              <ChangeRow key={c.id} row={c} now={now} showEntity />
            ))}
          </div>
        )}
      </QueryBlock>
    </Card>
  );
}
