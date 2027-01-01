"use client";

/**
 * 一次调用的几张卡：这次和平时比、token 用在哪一轮、提示词和回答（要 genai.content.read，点了才取、记审计）。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { GenAICall } from "@/api/genai";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { genaiContentQuery } from "@/queries/genai";
import { compactNumber, grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { Btn, Meter } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { Card, CardBody } from "@/ui/primitives/layout";
import { LockedAction } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useGenAIText } from "./text";

/** 轮数、token、耗时，各写平时是多少；之前没有同一用途的调用时只写这次的 */
export function UsualCard({ call }: { call: GenAICall }) {
  const text = useGenAIText();
  const u = text.a.call.usual;
  const usual = call.usual;
  return (
    <Card title={u.title} aside={<span>{usual ? fill(u.aside, { n: usual.basis }) : u.none}</span>}>
      <div className="pm-t three">
        <div>
          <span>{u.duration}</span>
          <strong>{text.duration(call.durationMs)}</strong>
          <p>{usual && fill(u.usualDuration, { d: text.duration(usual.durationMs) })}</p>
        </div>
        <div>
          <span>{u.tokens}</span>
          <strong>{grouped(call.tokens.total)}</strong>
          <p>{usual && fill(u.usualTokens, { n: compactNumber(usual.tokens) })}</p>
        </div>
        <div>
          <span>{u.rounds}</span>
          <strong>
            {call.rounds}
            <small>{fill(u.roundsUnit, { n: call.rounds })}</small>
          </strong>
          <p>{usual && fill(u.usualRounds, { n: usual.rounds })}</p>
        </div>
      </div>
    </Card>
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

/** 提示词和回答：服务没采集时只写一句；有采集时点了才取（每次查看都记审计） */
export function ContentCard({ call }: { call: GenAICall }) {
  const text = useGenAIText();
  const ct = text.a.call.content;
  const can = useCan();
  const { clusterId } = useCurrentCluster();
  const [revealed, setRevealed] = useState(false);
  const content = useQuery(genaiContentQuery(clusterId, call.traceId, call.spanId, call.use.service, revealed && can("genai.content.read")));
  if (!call.contentCaptured) return <p className="c12 xs mut2">{ct.notCaptured}</p>;
  return (
    <Card className="c12" title={ct.title} pad>
      {!revealed ? (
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
    </Card>
  );
}
