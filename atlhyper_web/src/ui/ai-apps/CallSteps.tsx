"use client";

/**
 * 一次调用的每一步：样子与一条链路的一样（等模型与工具各一种颜色，最长的一轮标黄、真的失败标红），点一行在它下面展开这一步的详情。
 * 位置与宽度（startPct / widthPct）、轮次、哪一轮最长都由后端算好。
 */
import { useState, type CSSProperties } from "react";
import type { GenAICall, GenAIStep } from "@/api/genai";
import { grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { Tag } from "@/ui/primitives/basic";
import { Kv } from "@/ui/primitives/layout";
import { useGenAIText } from "./text";

function stepLabel(step: GenAIStep, t: ReturnType<typeof useGenAIText>): string {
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

export function StepsCard({ call }: { call: GenAICall }) {
  const text = useGenAIText();
  const c = text.a.call;
  const [picked, setPicked] = useState("");
  return (
    <section className="card c12 call-steps" aria-label={c.steps.title}>
      <div className="steps-hd">
        <div>
          <h2>{c.steps.title}</h2>
          <span className="legend">
            <span><i className="s2" />{c.steps.waiting}</span>
            <span><i className="s1" />{c.steps.tool}</span>
          </span>
        </div>
        <div className="steps-ruler" aria-hidden="true">
          {[0, 0.5, 1].map((f) => <span key={f}>{text.duration(call.durationMs * f)}</span>)}
        </div>
      </div>
      {call.steps.map((s) => {
        const open = picked === s.spanId;
        const broken = s.failed && !s.returned;
        return (
          <div key={s.spanId} className={`trace-step${broken ? " failed" : ""}${open ? " open" : ""}`}>
            <button type="button" className={s.kind} aria-expanded={open} onClick={() => setPicked(open ? "" : s.spanId)} title={stepLabel(s, text)}>
              <span className="step-name" style={{ "--depth": s.depth } as CSSProperties}>
                <small>{stepLabel(s, text)}</small>
              </span>
              <span className="step-track">
                <u style={{ left: `${s.startPct}%`, width: `${Math.max(s.widthPct, 0.35)}%` }} />
              </span>
              <span className="step-ms">
                {broken && <Tag tone="crit">{c.failed}</Tag>}
                {s.spanId === call.longestRound?.spanId && <Tag tone="warn">{c.steps.longest}</Tag>}
                <i>{text.duration(s.durationMs)}</i>
              </span>
            </button>
            {open && <div className="step-detail"><StepFacts step={s} /></div>}
          </div>
        );
      })}
      {call.stepsTruncated && <div className="card-ft">{c.steps.truncated}</div>}
    </section>
  );
}

/** 这一步的模型、用量、为什么停 */
function StepFacts({ step }: { step: GenAIStep }) {
  const text = useGenAIText();
  const c = text.a.call;
  const s = c.selected;
  const rows: [React.ReactNode, React.ReactNode][] = [[s.kind, c.kinds[step.kind] ?? step.kind]];
  if (step.model) rows.push([s.model, <span key="m" className="mono">{step.model}</span>]);
  if (step.tokens) {
    rows.push([s.input, fill(s.inputVal, { n: grouped(step.tokens.input), cache: grouped(step.tokens.cacheRead) })]);
    rows.push([s.output, step.tokens.reasoning > 0 ? fill(s.outputVal, { n: grouped(step.tokens.output), r: grouped(step.tokens.reasoning) }) : fill(s.outputPlain, { n: grouped(step.tokens.output) })]);
  }
  rows.push([s.duration, <b key="d">{text.duration(step.durationMs)}</b>]);
  // 首个 token 时间：服务在段上记了第一块回答的时刻才有
  if (step.firstTokenMs !== null) rows.push([s.firstToken, text.duration(step.firstTokenMs)]);
  if (step.finishReason) rows.push([s.finish, c.finish[step.finishReason] ?? step.finishReason]);
  if (step.failed && step.returned) rows.push([s.returned, `${c.toolError[step.errorType] ?? step.errorType} · ${s.returnedNote}`]);
  else if (step.failed) rows.push([s.reason, step.errorType ? (c.toolError[step.errorType] ?? text.reason(step.reason || "other")) : text.reason(step.reason || "other")]);
  return <Kv rows={rows} />;
}
