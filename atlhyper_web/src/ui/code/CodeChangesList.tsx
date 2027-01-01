"use client";

/**
 * 这一回前后的代码改动：这段时间前后的发布各带进来哪些提交；按两版的提交号比不出来时写明原因，按时间列出仓库的提交；
 * 列不出来时说明原因。怎么找、找哪个仓库都由后端定，这里只展示。要 code.read（调用方已经判过）。
 */
import { useQuery } from "@tanstack/react-query";
import type { CodeChangesParams, CodeCommit } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { codeChangesQuery } from "@/queries/code";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { UiLink } from "@/ui/primitives/basic";
import { paths } from "@/lib/paths";
import { LoadFailed } from "@/ui/states/LoadFailed";

/** 镜像只留标签（team/web:dev-2c6be38 → dev-2c6be38；按摘要钉住的 team/web:1.0-2c6be38@sha256:… → 1.0-2c6be38） */
export const tagOf = (image: string) => {
  const ref = image.split("@")[0];
  return ref.slice(ref.lastIndexOf(":") + 1);
};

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

export function CodeChangesList({ params }: { params: CodeChangesParams }) {
  const { t } = useI18n();
  const x = t.ui.code;
  const { clusterId } = useCurrentCluster();
  const q = useQuery(codeChangesQuery(clusterId, params));
  const now = useNow(60_000);
  const d = q.data;
  if (q.isError) return <div className="code-how"><LoadFailed query={q} line what={x.failed} /></div>;
  if (!d) return <div className="code-how">{x.loading}</div>;
  if (d.method === "none") {
    return (
      <div className="code-how">
        <span>
          {x.reasons[d.reason] ?? x.failed}
          {d.reason === "no_repo" && params.service && (
            <>
              {" "}
              <UiLink href={paths.codeSettings(undefined, { namespace: params.namespace ?? "", name: params.service, env: params.env ?? "" })}>{x.toRegister}</UiLink>
            </>
          )}
        </span>
      </div>
    );
  }
  if (d.method === "time_window") {
    return (
      <div className="code-how">
        <p>
          {fill(d.revision ? x.byTimeFromLive : x.byTime, {
            why: x.byTimeWhy[d.reason] ?? "", repo: d.repo, revision: d.revision.slice(0, 7), basis: d.revisionBasis ? t.ui.codeSources.basis[d.revisionBasis] : "",
          })}
        </p>
        {d.commits.length === 0 ? <p>{x.noCommits}</p> : <CommitList commits={d.commits} />}
      </div>
    );
  }
  return (
    <div className="code-how">
      {d.releases.map((r) => (
        <div key={`${r.at}-${r.workload}-${r.container}`} className="code-release">
          <p>{fill(x.release, { time: shortDateTime(r.at, now), container: r.container, from: tagOf(r.fromImage), to: tagOf(r.toImage) })}</p>
          {r.commits.length === 0 ? <p className="xs mut2">{x.noCommits}</p> : <CommitList commits={r.commits} />}
          {r.truncated && <p className="xs mut2">{x.truncated}</p>}
        </div>
      ))}
    </div>
  );
}
