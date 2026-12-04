"use client";

/**
 * 「最近的代码改动」：这段时间前后的发布各带进来哪些提交；镜像标签里没有提交号时，按时间列出仓库的提交；
 * 列不出来时说明原因。怎么找、找哪个仓库都由后端定（code.read），这里只展示。
 */
import { useQuery } from "@tanstack/react-query";
import type { CodeChangesParams, CodeCommit } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { codeChangesQuery } from "@/queries/code";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Card, Empty } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";

/** 镜像只留标签（team/web:dev-2c6be38 → dev-2c6be38） */
const tagOf = (image: string) => image.slice(image.lastIndexOf(":") + 1);

export function CommitList({ commits }: { commits: CodeCommit[] }) {
  const now = useNow(60_000);
  return (
    <ul className="code-commits">
      {commits.map((c) => (
        <li key={c.sha}>
          {c.url ? (
            <a className="mono" href={c.url} target="_blank" rel="noreferrer">
              {c.sha}
            </a>
          ) : (
            <span className="mono">{c.sha}</span>
          )}
          <span className="code-title">{c.title}</span>
          <span className="xs mut2">
            {c.author} · {shortDateTime(c.at, now)}
          </span>
        </li>
      ))}
    </ul>
  );
}

export function CodeChangesCard({ params, aside }: { params: CodeChangesParams; aside?: string }) {
  const { t } = useI18n();
  const x = t.ui.code;
  const can = useCan()("code.read");
  const { clusterId } = useCurrentCluster();
  const q = useQuery(codeChangesQuery(clusterId, params, can));
  const now = useNow(60_000);
  const d = q.data;
  let body;
  if (!can) body = <Locked need="code.read" />;
  else if (q.isError) body = <Empty>{x.failed}</Empty>;
  else if (!d) body = <Empty>{x.loading}</Empty>;
  else if (d.method === "none") body = <Empty>{x.reasons[d.reason] ?? x.failed}</Empty>;
  else if (d.method === "time_window")
    body = (
      <>
        <p className="xs mut2">{fill(x.byTime, { repo: d.repo })}</p>
        {d.commits.length === 0 ? <Empty>{x.noCommits}</Empty> : <CommitList commits={d.commits} />}
      </>
    );
  else
    body = d.releases.map((r) => (
      <div key={`${r.at}-${r.workload}-${r.container}`} className="code-release">
        <p className="xs">
          {fill(x.release, { time: shortDateTime(r.at, now), container: r.container, from: tagOf(r.fromImage), to: tagOf(r.toImage) })}
        </p>
        {r.commits.length === 0 ? <p className="xs mut2">{x.noCommits}</p> : <CommitList commits={r.commits} />}
        {r.truncated && <p className="xs mut2">{x.truncated}</p>}
      </div>
    ));
  return (
    <Card title={x.title} aside={<span>{d?.repo || aside || x.aside}</span>}>
      {body}
    </Card>
  );
}
