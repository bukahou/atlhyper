"use client";

/**
 * 「新引入还是旧问题」：结论、看的那几行、三个时刻（这几行最后的改动、它随哪次发布上线、这种错误第一次出现）与上线到第一次出现隔了多久，
 * 第一次出现之前的发布带进来的改动；可展开看那个提交改了什么、这个文件的修改历史。判断在后端一处（按码出文字），这里只展示。
 */
import { useState } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { CodeOrigin, CodeTarget, ErrorCodeView } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { CommitFiles } from "@/ui/code/CommitFiles";
import { PathHistory } from "@/ui/code/PathHistory";
import { fill } from "@/ui/format/template";
import { shortDateTime, spanText } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Tag, type Tone } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";

const verdictTone: Record<CodeOrigin["verdict"], Tone> = { introduced: "warn", preexisting: "", unknown: "" };

type Props = { query: UseQueryResult<ErrorCodeView>; canRead: boolean; contentLocked: boolean; clusterId: string; target: CodeTarget };

export function CodeOriginCard({ query, canRead, contentLocked, clusterId, target }: Props) {
  const { t } = useI18n();
  const x = t.ui.codeLocate.origin;
  const head = { title: x.title, aside: <span>{x.aside}</span> };
  if (!canRead || contentLocked) {
    return (
      <Card {...head}>
        <div className="card-bd">
          <Locked need={canRead ? "traces.read" : "code.read"} />
        </div>
      </Card>
    );
  }
  if (query.isPending || query.isError || !query.data) {
    return (
      <Card {...head}>
        <div className="code-how">{query.isPending ? t.ui.codeLocate.loading : t.ui.codeLocate.failed}</div>
      </Card>
    );
  }
  const v = query.data;
  return (
    <Card {...head}>
      <OriginBody o={v.origin} clusterId={clusterId} target={{ ...target, revision: v.source.revision || undefined }} />
    </Card>
  );
}

function OriginBody({ o, clusterId, target }: { o: CodeOrigin; clusterId: string; target: CodeTarget }) {
  const { t } = useI18n();
  const x = t.ui.codeLocate.origin;
  const now = useNow(60_000);
  const [open, setOpen] = useState<"" | "commit" | "history">("");
  const when = (iso: string) => (iso ? shortDateTime(iso, now) : x.none);
  const live = o.liveSince;
  const path = o.lines[0]?.path ?? "";
  return (
    <>
      <div className="code-how">
        <span>
          <Tag tone={verdictTone[o.verdict]} strong={o.verdict !== "unknown"}>{x.verdict[o.verdict]}</Tag>
        </span>
        {o.reasons.map((r) => <span key={r}>{x.reasons[r]}</span>)}
        {o.lines.map((l) => <span key={`${l.frameIndex}-${l.path}`} className="mono xs mut2">{fill(x.lines, { path: l.path, from: l.from, to: l.to })}</span>)}
      </div>
      <dl className="code-moments">
        <div>
          <dt>{x.lastChange}</dt>
          <dd>
            {o.lastChange ? (
              <>
                <a className="mono" href={o.lastChange.url} target="_blank" rel="noreferrer">{o.lastChange.short}</a> {o.lastChange.title}
                <span className="xs mut2"> · {o.lastChange.author} · {when(o.lastChange.at)}</span>
              </>
            ) : x.none}
          </dd>
        </div>
        <div>
          <dt>{x.liveSince}</dt>
          <dd>
            {!live ? x.none : live.basis === "history" ? `${when(live.at)} · ${live.revision}`
              : live.basis === "before_history" ? fill(x.beforeHistory, { from: when(live.historyFrom) }) : x.notInHistory}
          </dd>
        </div>
        <div>
          <dt>{x.firstSeen}</dt>
          <dd>
            {o.firstSeen ? `${when(o.firstSeen.at)}${o.firstSeen.basis === "retention_floor" ? x.floor : ""}` : x.none}
            {o.gapSeconds !== null && <span className="xs mut2"> · {fill(x.gap, { gap: spanText(o.gapSeconds, t.ui.time.span) })}</span>}
          </dd>
        </div>
      </dl>
      {o.releasesBefore.length > 0 && (
        <div className="code-how">
          <span>{x.releasesBefore}</span>
          {o.releasesBefore.map((r) => (
            <span key={`${r.at}-${r.toRevision}`} className="xs">
              <span className="mono">{fill(r.compared ? x.release : x.notCompared, { at: when(r.at), from: r.fromRevision, to: r.toRevision, n: r.commits })}</span>
              {r.touchedStackFiles.length > 0 && <span className="mut2"> · {fill(x.touched, { files: r.touchedStackFiles.join("、") })}</span>}
            </span>
          ))}
        </div>
      )}
      <div className="code-snip-ft">
        {o.lastChange && <Btn small onClick={() => setOpen(open === "commit" ? "" : "commit")}>{open === "commit" ? x.hide : x.showCommit}</Btn>}
        {path && <Btn small onClick={() => setOpen(open === "history" ? "" : "history")}>{open === "history" ? x.hide : x.showHistory}</Btn>}
      </div>
      {open === "commit" && o.lastChange && <CommitFiles clusterId={clusterId} target={target} sha={o.lastChange.sha} />}
      {open === "history" && path && <PathHistory clusterId={clusterId} target={target} path={path} />}
      <div className="code-snip-ft">{x.limits}</div>
    </>
  );
}
