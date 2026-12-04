"use client";

/**
 * 一个 K8s 对象最近 30 天的变更（C5：发布、扩缩容、改配置、定时任务、AtlHyper 下发的操作）。资源抽屉与服务详情共用。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { changesQuery } from "@/queries/changes";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Dot } from "@/ui/primitives/basic";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { changeText } from "./change-text";
import { ReleaseCommits } from "@/ui/code/ReleaseCommits";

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
            {d.items.map((c) => {
              const text = changeText(c, s);
              return (
                <div key={c.id} className="inc done">
                  <Dot tone="" />
                  <b>
                    {shortDateTime(c.at, now)} · {text.title}
                  </b>
                  {text.sub.length > 0 && <span>{text.sub.join("；")}</span>}
                  {c.kind === "rollout" && <ReleaseCommits namespace={c.entity.namespace} name={c.entity.name} at={c.at} />}
                </div>
              );
            })}
          </div>
        )}
      </QueryBlock>
    </div>
  );
}
