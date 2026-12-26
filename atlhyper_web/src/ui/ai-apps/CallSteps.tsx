"use client";

/**
 * 一次调用的左半边：每一步花了多久（瀑布图，点一步看右边的详情）与「这次和平时比」。
 * 位置与宽度（startPct / widthPct）、轮次、平时都由后端算好。
 */
import type { GenAICall, GenAIStep } from "@/api/genai";
import { compactNumber, grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { Card } from "@/ui/primitives/layout";
import { useGenAIText } from "./text";
import { pickable } from "@/ui/primitives/pickable";

export function stepLabel(step: GenAIStep, t: ReturnType<typeof useGenAIText>): string {
  const c = t.a.call;
  switch (step.kind) {
    case "agent":
      return step.name ? (t.a.kinds[step.name] ?? step.name) : c.kinds.agent;
    case "chat":
      return fill(c.steps.round, { n: step.round, model: step.model || "—" });
  }
  // 工具那一步失败时把原因写在这一步上（退回给模型的也写，标明是退回）
  if (step.kind === "tool" && step.failed) {
    const why = c.toolError[step.errorType] ?? (step.errorType || t.reason(step.reason || "other"));
    return `${step.name} · ${step.returned ? `${c.selected.returned}${t.join.colon}${why}` : why}`;
  }
  return step.name;
}

export function StepsCard({ call, selected, onSelect }: { call: GenAICall; selected: string; onSelect: (spanId: string) => void }) {
  const text = useGenAIText();
  const c = text.a.call;
  const quarters = [0, 0.25, 0.5, 0.75, 1].map((q) => text.duration(call.durationMs * q));
  return (
    <Card
      title={c.steps.title}
      aside={
        <div className="legend">
          <span>
            <i className="s2" />
            {c.steps.waiting}
          </span>
          <span>
            <i className="s1" />
            {c.steps.tool}
          </span>
        </div>
      }
    >
      <div className="ruler">
        {quarters.map((q, i) => (
          <span key={i}>{q}</span>
        ))}
      </div>
      <div className="wf wfull" role="group" aria-label={c.steps.title}>
        {call.steps.map((s) => {
          const cls = [s.kind === "chat" ? "llm" : "", s.failed && !s.returned ? "slow" : "", s.spanId === selected ? "sel" : ""].filter(Boolean).join(" ");
          return (
            <div key={s.spanId} className={cls} {...pickable(() => onSelect(s.spanId), s.spanId === selected)} style={{ cursor: "pointer" }} title={stepLabel(s, text)}>
              <span style={{ paddingLeft: s.depth * 14 }}>{stepLabel(s, text)}</span>
              <i>
                <u style={{ left: `${s.startPct}%`, width: `${Math.max(s.widthPct, 0.3)}%` }} />
              </i>
              <em>{text.duration(s.durationMs)}</em>
            </div>
          );
        })}
      </div>
      {call.stepsTruncated && <div className="card-ft">{c.steps.truncated}</div>}
    </Card>
  );
}

export function UsualCard({ call }: { call: GenAICall }) {
  const text = useGenAIText();
  const u = text.a.call.usual;
  const usual = call.usual;
  return (
    <Card title={u.title} aside={usual && <span>{fill(u.aside, { n: usual.basis })}</span>}>
      {!usual ? (
        <div className="empty">{u.none}</div>
      ) : (
        <div className="pm-t three">
          <div>
            <span>{u.rounds}</span>
            <strong>
              {call.rounds}
              <small>{fill(u.roundsUnit, { n: call.rounds })}</small>
            </strong>
            <p>{fill(u.usualRounds, { n: usual.rounds })}</p>
          </div>
          <div>
            <span>{u.tokens}</span>
            <strong>{grouped(call.tokens.total)}</strong>
            <p>{fill(u.usualTokens, { n: compactNumber(usual.tokens) })}</p>
          </div>
          <div>
            <span>{u.duration}</span>
            <strong>{text.duration(call.durationMs)}</strong>
            <p>{fill(u.usualDuration, { d: text.duration(usual.durationMs) })}</p>
          </div>
        </div>
      )}
    </Card>
  );
}
