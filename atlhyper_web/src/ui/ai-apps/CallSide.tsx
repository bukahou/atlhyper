"use client";

/**
 * 一次调用的右半边：选中的这一步（模型、用量、为什么停）、提示词和回答（要 genai.content.read，点了才取、记审计）、
 * token 用在哪一轮。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { GenAICall, GenAIStep } from "@/api/genai";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { genaiContentQuery } from "@/queries/genai";
import { compactNumber, grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { Btn, Meter } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { Card, CardBody, Kv } from "@/ui/primitives/layout";
import { LockedAction } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { stepLabel } from "./CallSteps";
import { useGenAIText } from "./text";

export function SelectedStepCard({ call, step }: { call: GenAICall; step: GenAIStep | null }) {
  const text = useGenAIText();
  const c = text.a.call;
  const s = c.selected;
  const rows: [React.ReactNode, React.ReactNode][] = [];
  if (step) {
    rows.push([s.kind, c.kinds[step.kind] ?? step.kind]);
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
  }
  return (
    <Card title={s.title} aside={step && <span>{stepLabel(step, text)}</span>}>
      <CardBody>
        {step ? <Kv rows={rows} /> : <div className="empty">{s.none}</div>}
        <ContentBlock call={call} />
      </CardBody>
    </Card>
  );
}

/** 提示词和回答：服务没采集时只给说明；有采集时点了才取（每次查看都记审计） */
function ContentBlock({ call }: { call: GenAICall }) {
  const text = useGenAIText();
  const ct = text.a.call.content;
  const can = useCan();
  const { clusterId } = useCurrentCluster();
  const [revealed, setRevealed] = useState(false);
  const content = useQuery(genaiContentQuery(clusterId, call.traceId, call.spanId, call.use.service, revealed && can("genai.content.read")));
  return (
    <>
      <h3 className="sub3">{ct.title}</h3>
      {!call.contentCaptured ? (
        <p className="xs mut2">{ct.notCaptured}</p>
      ) : !revealed ? (
        can("genai.content.read") ? (
          <Btn small icon="lock" onClick={() => setRevealed(true)}>
            {ct.show}
          </Btn>
        ) : (
          <LockedAction need="genai.content.read">{ct.show}</LockedAction>
        )
      ) : (
        <QueryBlock query={content} need="genai.content.read">
          {(data) => (
            <>
              {data.steps.map((st) => (
                <div key={st.spanId}>
                  <h3 className="sub3">{fill(ct.round, { n: st.round })}</h3>
                  {st.systemInstructions && <div className="codeblk wrapblk">{`${ct.system}\n${st.systemInstructions}`}</div>}
                  <div className="codeblk wrapblk">{`${ct.input}\n${st.inputMessages || ct.empty}`}</div>
                  <div className="codeblk wrapblk">{`${ct.output}\n${st.outputMessages || ct.empty}`}</div>
                </div>
              ))}
              {data.truncated && <p className="xs mut2">{ct.truncated}</p>}
            </>
          )}
        </QueryBlock>
      )}
      <p className="xs mut2" style={{ marginTop: 8 }}>
        <Icon name="lock" /> {ct.note}
      </p>
    </>
  );
}

export function PerRoundCard({ call }: { call: GenAICall }) {
  const { a } = useGenAIText();
  const p = a.call.perRound;
  const most = Math.max(1, ...call.perRound.map((r) => r.tokens));
  return (
    <Card title={p.title} aside={<span>{fill(p.aside, { n: grouped(call.tokens.total), cache: grouped(call.tokens.cacheRead) })}</span>}>
      <CardBody>
        {call.perRound.map((r) => (
          <div className="dep" key={r.round}>
            <span>{fill(p.round, { n: r.round })}</span>
            <Meter value={(r.tokens / most) * 100} />
            <em>{compactNumber(r.tokens)}</em>
          </div>
        ))}
        <p className="xs mut2" style={{ marginTop: 10 }}>
          {p.note}
        </p>
      </CardBody>
    </Card>
  );
}
