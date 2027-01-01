"use client";

/**
 * 一个提交改了什么：说明、改了的文件与每个文件的改动（后端已截短、已替换疑似凭据；凭据类文件不给改动）。要 code.read。
 */
import { useQuery } from "@tanstack/react-query";
import type { CodeTarget } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { codeCommitQuery } from "@/queries/code";
import { fill } from "@/lib/format/template";
import { LoadFailed } from "@/ui/states/LoadFailed";

export function CommitFiles({ clusterId, target, sha }: { clusterId: string; target: CodeTarget; sha: string }) {
  const { t } = useI18n();
  const x = t.ui.codeLocate.commit;
  const q = useQuery(codeCommitQuery(clusterId, target, sha));
  if (q.isPending) return <div className="code-how">{x.loading}</div>;
  if (q.isError || !q.data) return <div className="code-how"><LoadFailed query={q} line what={x.failed} /></div>;
  const c = q.data;
  return (
    <div className="code-how">
      <a className="mono" href={c.url} target="_blank" rel="noreferrer">
        {c.short} · {c.title}
      </a>
      <span className="xs mut2">
        {c.filesTotal === null ? fill(x.filesClipped, { shown: c.filesShown }) : fill(x.files, { shown: c.filesShown, total: c.filesTotal })}
      </span>
      {c.files.map((f) => (
        <div key={f.path}>
          <span className="mono">{f.path}</span>
          <span className="xs mut2"> · {f.status} +{f.additions} −{f.deletions}</span>
          {f.withheld ? <div className="xs mut2">{x.withheld}</div> : f.patch && <pre className="code-patch">{f.patch}</pre>}
          {f.patchClipped && <div className="xs mut2">{x.patchClipped}</div>}
        </div>
      ))}
    </div>
  );
}
