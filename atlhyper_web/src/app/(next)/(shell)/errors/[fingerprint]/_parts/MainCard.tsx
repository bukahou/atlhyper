"use client";

/**
 * 主卡：一句结论（新引入还是旧问题、依据是什么）、改这几行的提交、来龙去脉的几个时刻、出错那一行的代码（报错写在它下面）。
 * 没定位到行时写为什么没有、怎么才能有；没有权限时写要什么权限。判断都在后端，这里只展示。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { CodeTarget, ErrorCodeView } from "@/api/code";
import type { ErrorGroupDetail } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { atLine, headlineView, locationOf, momentsView, notLocatedView, shortFunction } from "@/ui/errors/detail";
import { ErrorLines } from "@/ui/errors/ErrorLines";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useLockText } from "@/ui/hooks/useLockText";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { useNow } from "@/ui/hooks/useNow";
import { AccessPending } from "@/ui/states/Connection";
import { useSessionReady } from "@/hooks/useSessionReady";
import { paths } from "@/lib/paths";
import { Btn, UiLink } from "@/ui/primitives/basic";
import { LoadFailed } from "@/ui/states/LoadFailed";

export interface CodeLayer {
  query: UseQueryResult<ErrorCodeView>;
  /** 有 code.read 与 traces.read（没有时不发请求） */
  canRead: boolean;
  clusterId: string;
  target: CodeTarget;
}

export function MainCard({ d, code }: { d: ErrorGroupDetail; code: CodeLayer }) {
  const { t } = useI18n();
  const x = t.ui.errors.detail.main;
  if (!code.canRead) return <LockedMain contentLocked={d.locks.content} />;
  const v = code.query.data;
  return (
    <section className="card ed-main" aria-busy={code.query.isPending}>
      {!v ? (
        code.query.isPending ? <p className="ed-wait">{x.loading}</p> : <LoadFailed query={code.query} what={x.failed} />
      ) : v.primary ? (
        <Located v={v} primary={v.primary} message={d.sampleCommon.message || d.group.sampleMessage} calm={d.group.class === "client"} code={code} />
      ) : (
        <NotLocated v={v} logAt={d.codeLocation} />
      )}
    </section>
  );
}

function Located({ v, primary, message, calm, code }: { v: ErrorCodeView; primary: NonNullable<ErrorCodeView["primary"]>; message: string; /** 调用方的问题（4xx）：不标红 */ calm: boolean; code: CodeLayer }) {
  const { t } = useI18n();
  const x = t.ui.errors.detail.main;
  const loc = t.ui.codeLocate;
  const now = useNow(60_000);
  const h = headlineView(v, { main: x, reasons: loc.origin.reasons, span: t.ui.time.span }, now);
  const moments = momentsView(v, x, t.ui.time.span, now, calm);
  const change = v.origin.lastChange;
  const { file, dir } = locationOf(primary.repoPath, primary.line);
  return (
    <>
      <div className="ed-verdict">
        <h2>
          <em className={h.warn ? "warn" : undefined}>{h.lead}</em>
          {h.rest && `${t.ui.join.colon}${h.rest}`}
        </h2>
        {change && (
          <p>
            {v.origin.verdict !== "introduced" && `${x.commitLast} `}
            <a className="mono" href={change.url} target="_blank" rel="noreferrer">{change.short}</a> {change.title} · {change.author}
            {moments.length < 2 && ` · ${shortDateTime(change.at, now)}`}
          </p>
        )}
        {moments.length > 1 && (
          <ol className="ed-line">
            {moments.map((m) => (
              <li key={m.kind} className={m.tone || undefined}>
                <b>{m.time}</b>
                {m.label}
                {m.gap && <u>{m.gap}</u>}
              </li>
            ))}
          </ol>
        )}
      </div>
      <div className="ed-src">
        <div>
          <b>{file}</b>
          <span title={primary.function || undefined}>{[dir, primary.function && shortFunction(primary.function, primary.repoPath)].filter(Boolean).join(" · ")}</span>
        </div>
        <a className="ed-link" href={primary.url} target="_blank" rel="noreferrer">{loc.openFile}</a>
      </div>
      {v.method !== "stack" && <p className="ed-note">{loc.method[v.method]}</p>}
      {primary.line > 0 ? (
        <ErrorLines clusterId={code.clusterId} target={{ ...code.target, revision: v.source.revision || undefined }} path={primary.repoPath} line={primary.line} exact={v.method === "stack"} message={v.method === "stack" ? message : ""} />
      ) : (
        <p className="ed-note">{x.functionOnly}</p>
      )}
    </>
  );
}

function NotLocated({ v, logAt }: { v: ErrorCodeView; logAt: ErrorGroupDetail["codeLocation"] }) {
  const { t } = useI18n();
  const x = t.ui.errors.detail.miss;
  const m = notLocatedView(v, x, t.ui.codeLocate.reasons);
  return (
    <div className="ed-none">
      <h2>{x.title}</h2>
      <p>{m.why}</p>
      {logAt && <p className="mono brk">{fill(x.logAt, { at: atLine(logAt.file, logAt.line) })}</p>}
      {m.lead && <p>{m.lead}</p>}
      {m.candidates.length > 0 && (
        <ul className="ed-cand">
          {m.candidates.map((c) => (
            <li key={c.at}>
              <a href={c.url} target="_blank" rel="noreferrer">{c.at}</a>
              <span>{c.via}</span>
            </li>
          ))}
        </ul>
      )}
      {m.how && <p>{m.how}</p>}
      {m.toSources && <UiLink className="ed-link" href={paths.codeSettings()}>{x.toSources}</UiLink>}
    </div>
  );
}

/** 没有权限：代码、调用栈、样例一处说清，不在每张卡上各锁一次 */
function LockedMain({ contentLocked }: { contentLocked: boolean }) {
  const { t } = useI18n();
  const x = t.ui.errors.detail.locked;
  const lock = useLockText(contentLocked ? "traces.read" : "code.read", "see");
  const ready = useSessionReady();
  const login = useLoginHref();
  return (
    <section className="card ed-main" aria-busy={!ready}>
      {!ready ? (
        <AccessPending />
      ) : (
        <div className="ed-none">
          <h2>{x.title}</h2>
          <p>{x.body}</p>
          <p>{`${lock.title}${t.ui.errors.detail.locked.sep}${lock.hint}`}</p>
          {!lock.loggedIn && <Btn small href={login}>{t.ui.common.login}</Btn>}
        </div>
      )}
    </section>
  );
}
