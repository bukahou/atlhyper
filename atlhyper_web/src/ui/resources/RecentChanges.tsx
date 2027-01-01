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
import { paths } from "@/lib/paths";
import { ChangeRow } from "./ChangeRow";
import { changesEmptyText } from "./changes-empty";

/** 放在卡片里（旁边是一张差不多高的表）时列几行，其余点「全部变更」看 */
const CARD_ROWS = 12;

/** entity 对象的实体键：服务详情用后端给的（工作负载在落点的 K8s 命名空间里），资源抽屉用对象自己的 */
export function RecentChanges({ entity, inCard = false }: { entity: string; /** 放在卡片里：标题由卡片给，底下的链接放卡片的底栏 */ inCard?: boolean }) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const now = useNow(60_000);
  const { clusterId } = useCurrentCluster();
  const query = useQuery(changesQuery(clusterId, { entity, limit: inCard ? CARD_ROWS : 20 }));
  return (
    <div>
      {!inCard && <h2>{s.drawer.changes}</h2>}
      <QueryBlock query={query} requireCluster isEmpty={(d) => d.rows.length === 0} empty={changesEmptyText(query.data, s.drawer.noChanges, t.ui.home.changes.emptySince)}>
        {(d) => (
          <div className="chg-list">
            {d.rows.map((c) => (
              <ChangeRow key={c.id} row={c} now={now} />
            ))}
          </div>
        )}
      </QueryBlock>
      <p className={inCard ? "card-ft" : "sm"}>
        <UiLink href={paths.changes({ entity })}>{s.changesPage.allOf}</UiLink>
      </p>
    </div>
  );
}
