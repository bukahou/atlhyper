"use client";

/**
 * 变更时间线里的一次发布：点开看它带进来的提交（按两版镜像的提交号；列不出来时说明原因）。按这次发布的工作负载问，
 * 仓库由后端按服务名对应规则反查。要 code.read，没有权限时不显示。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { codeChangesQuery } from "@/queries/code";
import { Btn } from "@/ui/primitives/basic";
import { CommitList } from "./CodeChangesList";
import { LoadFailed } from "@/ui/states/LoadFailed";

export function ReleaseCommits({ workload, at, defaultOpen = false }: { workload: string; at: string; /** 一开始就列出来（从那一行上点进来的） */ defaultOpen?: boolean }) {
  const { t } = useI18n();
  const x = t.ui.code;
  const can = useCan()("code.read");
  const [open, setOpen] = useState(defaultOpen);
  const { clusterId } = useCurrentCluster();
  const t0 = Date.parse(at);
  const params = { workload, from: new Date(t0 - 1000).toISOString(), to: new Date(t0 + 1000).toISOString(), releaseOnly: true };
  const q = useQuery(codeChangesQuery(clusterId, params, can && open));
  if (!can) return null;
  if (!open)
    return (
      <Btn small onClick={() => setOpen(true)}>
        {x.showCommits}
      </Btn>
    );
  const d = q.data;
  if (q.isError) return <p className="xs mut2"><LoadFailed query={q} line what={x.failed} /></p>;
  if (!d) return <p className="xs mut2">{x.loading}</p>;
  if (d.method === "none") return <p className="xs mut2">{x.reasons[d.reason] ?? x.failed}</p>;
  const commits = d.releases.flatMap((r) => r.commits);
  if (commits.length === 0) return <p className="xs mut2">{x.noCommits}</p>;
  return (
    <>
      <CommitList commits={commits} />
      {d.releases.some((r) => r.truncated) && <p className="xs mut2">{x.truncated}</p>}
    </>
  );
}
