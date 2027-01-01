"use client";

/**
 * 怎么判断的（默认收起）：靠什么找到的、看了哪些行、要注意的、第一次出错之前与这一回之前的发布、看不到的；
 * 三个展开项：这个提交改了什么、这个文件的修改历史、这一回前后的代码改动。
 */
import { useState } from "react";
import type { ErrorCodeView } from "@/api/code";
import type { ErrorGroupDetail } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { CodeChangesList } from "@/ui/code/CodeChangesList";
import { CommitFiles } from "@/ui/code/CommitFiles";
import { PathHistory } from "@/ui/code/PathHistory";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import type { CodeLayer } from "./MainCard";

type Release = ErrorCodeView["releasesBeforeEpisode"][number];
type Panel = "" | "commit" | "history" | "changes";

export function HowCard({ d, v, code }: { d: ErrorGroupDetail; v: ErrorCodeView; code: CodeLayer }) {
  const { t } = useI18n();
  const x = t.ui.errors.detail.how;
  const loc = t.ui.codeLocate;
  const now = useNow(60_000);
  const [panel, setPanel] = useState<Panel>("");
  const target = { ...code.target, revision: v.source.revision || undefined };
  const o = v.origin;
  const path = o.lines[0]?.path ?? v.primary?.repoPath ?? "";
  const source = d.stack?.source ? x.source[d.stack.source] : "";
  const found = [
    loc.method[v.method],
    source,
    v.source.short && fill(x.runs, { short: v.source.short, basis: v.source.revisionBasis ? t.ui.codeSources.basis[v.source.revisionBasis] : "—" }),
    loc.sampleRevision[v.source.sampleRevision],
  ].filter(Boolean);
  const release = (r: Release) => (
    <li key={`${r.at}-${r.toRevision}`}>
      {fill(r.compared ? x.release : x.notCompared, { at: shortDateTime(r.at, now), from: r.fromRevision, to: r.toRevision, n: r.commits })}
      {r.compared && ` · ${r.touchedStackFiles.length > 0 ? fill(x.touched, { files: r.touchedStackFiles.join(t.ui.join.list) }) : x.untouched}`}
    </li>
  );
  const tab = (p: Exclude<Panel, "">, label: string) => (
    <button type="button" className="btn sm" aria-expanded={panel === p} onClick={() => setPanel(panel === p ? "" : p)}>
      {label}
    </button>
  );
  return (
    <details className="card c12 ed-how">
      <summary>
        {x.title}
        <span>{v.primary ? fill(x.aside, { method: loc.method[v.method] }) : loc.method[v.method]}</span>
      </summary>
      <dl>
        <dt>{x.found}</dt>
        <dd>{found.join(t.ui.join.clause)}</dd>
        {o.lines.length > 0 && (
          <>
            <dt>{x.lines}</dt>
            <dd>
              <ul>{o.lines.map((l) => <li key={`${l.frameIndex}-${l.path}`}>{fill(x.line, { path: l.path, from: l.from, to: l.to })}</li>)}</ul>
            </dd>
          </>
        )}
        {v.reasons.length > 0 && (
          <>
            <dt>{x.notes}</dt>
            <dd>
              <ul>{v.reasons.map((r) => <li key={r}>{loc.reasons[r]}</li>)}</ul>
            </dd>
          </>
        )}
        <dt>{x.before}</dt>
        <dd>{o.releasesBefore.length > 0 ? <ul>{o.releasesBefore.map(release)}</ul> : x.noRelease}</dd>
        {v.releasesBeforeEpisode.length > 0 && (
          <>
            <dt>{x.beforeEpisode}</dt>
            <dd>
              <ul>{v.releasesBeforeEpisode.map(release)}</ul>
            </dd>
          </>
        )}
        <dt>{x.blind}</dt>
        <dd>{loc.origin.limits}</dd>
      </dl>
      <div className="ed-tabs">
        {o.lastChange && tab("commit", x.showCommit)}
        {path && tab("history", x.showHistory)}
        {tab("changes", x.showChanges)}
      </div>
      {panel === "commit" && o.lastChange && <CommitFiles clusterId={code.clusterId} target={target} sha={o.lastChange.sha} />}
      {panel === "history" && path && <PathHistory clusterId={code.clusterId} target={target} path={path} />}
      {panel === "changes" && <CodeChangesList params={{ namespace: d.group.namespace, service: d.group.service, ...d.codeWindow }} />}
    </details>
  );
}
