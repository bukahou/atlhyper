"use client";

/**
 * 一个 K8s 对象最近 30 天的变更（C5：发布、扩缩容、改配置、定时任务、AtlHyper 下发的操作）。资源抽屉与服务详情共用。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { changesQuery } from "@/queries/changes";
import { useNow } from "@/ui/hooks/useNow";
import { UiLink } from "@/ui/primitives/basic";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { paths } from "@/ui/paths";
import { ChangeRow } from "./ChangeRow";

export function RecentChanges({ target, title = true }: { target: { kind: string; namespace: string; name: string }; title?: boolean }) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const now = useNow(60_000);
  const { clusterId } = useCurrentCluster();
  const entity = `${target.namespace || "_cluster"}/${target.kind}/${target.name}`;
  const query = useQuery(changesQuery(clusterId, { entity, limit: 20 }));
  return (
    <div>
      {title && <h2>{s.drawer.changes}</h2>}
      <QueryBlock query={query} requireCluster isEmpty={(d) => d.items.length === 0} empty={s.drawer.noChanges}>
        {(d) => (
          <div>
            {d.items.map((c) => (
              <ChangeRow key={c.id} item={c} now={now} />
            ))}
          </div>
        )}
      </QueryBlock>
      <p className="sm">
        <UiLink href={paths.changes({ entity })}>{s.changesPage.allOf}</UiLink>
      </p>
    </div>
  );
}
