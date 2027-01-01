"use client";

/**
 * 「新引入还是旧问题」的判断本身：结论、原因、看的那几行、三个时刻（这几行最后的改动、它随哪次发布上线、这种错误第一次出现）与隔了多久、
 * 第一次出现之前的发布。错误详情的卡与调查报告里存下的那一份共用；判断在后端一处（按码出文字），这里只展示。
 */
import type { CodeOrigin } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime, spanText } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import type { Tone } from "@/types/tone";
import { Tag } from "@/ui/primitives/basic";

const verdictTone: Record<CodeOrigin["verdict"], Tone> = { introduced: "warn", preexisting: "", unknown: "" };

export function OriginMoments({ o }: { o: CodeOrigin }) {
  const { t } = useI18n();
  const x = t.ui.codeLocate.origin;
  const now = useNow(60_000);
  const when = (iso: string) => (iso ? shortDateTime(iso, now) : x.none);
  const live = o.liveSince;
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
              {r.touchedStackFiles.length > 0 && <span className="mut2"> · {fill(x.touched, { files: r.touchedStackFiles.join(t.ui.join.list) })}</span>}
            </span>
          ))}
        </div>
      )}
    </>
  );
}
