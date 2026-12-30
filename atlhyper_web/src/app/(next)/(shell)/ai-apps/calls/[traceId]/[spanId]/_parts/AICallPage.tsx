"use client";

/**
 * 一次大模型调用（/ai-apps/calls/{traceId}/{spanId}?service=）：样子与一条链路的详情一样 ——
 * 先是和平时比、token 用在哪一轮，再是每一步花了多久（点一行在它下面展开），最后是提示词和回答（服务采集了才有）。要 traces.read。
 */
import { ServiceName } from "@/ui/identity/ServiceName";
import { useParams, useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { genaiCallQuery } from "@/queries/genai";
import { ContentCard, PerRoundCard, UsualCard } from "@/ui/ai-apps/CallCards";
import { StepsCard } from "@/ui/ai-apps/CallSteps";
import { useGenAIText } from "@/ui/ai-apps/text";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Pill, Tag } from "@/ui/primitives/basic";
import { AiLine } from "@/ui/primitives/layout";
import { paths } from "@/ui/paths";
import { isNotFound } from "@/lib/view-error";
import { useCrumbs } from "@/ui/shell/crumbs";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function AICallPage() {
  const { t } = useI18n();
  const text = useGenAIText();
  const c = text.a.call;
  const params = useParams<{ traceId: string; spanId: string }>();
  const traceId = decodeURIComponent(params.traceId ?? "");
  const spanId = decodeURIComponent(params.spanId ?? "");
  const service = useSearchParams().get("service") ?? "";
  const { clusterId } = useCurrentCluster();
  const can = useCan();
  const ready = useSessionReady();
  const now = useNow(60_000);
  const call = useQuery(genaiCallQuery(clusterId, traceId, spanId, service, ready && can("traces.read")));
  useCrumbs([{ label: text.a.crumb, href: paths.aiApps() ?? undefined }, { label: call.data ? text.labelOf(call.data.use) : c.crumb }]);

  if (ready && !can("traces.read")) {
    return (
      <main className="content wide">
        <div className="c12">
          <Locked need="traces.read" note={c.lockNote} />
        </div>
      </main>
    );
  }
  if (!call.data) {
    return (
      <main className="content wide">
        <section className="card c12">
          {isNotFound(call.error) ? (
            <div className="empty">{c.notFound}</div>
          ) : (
            <QueryBlock query={call} requireCluster empty={c.notFound}>
              {() => null}
            </QueryBlock>
          )}
        </section>
      </main>
    );
  }
  const d = call.data;
  const longest = d.longestRound;
  // 多了 / 少了 / 差不多由后端判（roundsVs），这里只按它说
  const vs = d.usual ? (d.usual.roundsVs === "more" ? fill(c.vsMore, { n: d.usual.roundsDiff }) : d.usual.roundsVs === "less" ? fill(c.vsLess, { n: -d.usual.roundsDiff }) : c.vsSame) : "";
  return (
    <main className="content wide">
      <div className="ph c12">
        <div>
          <div className="row wrap">
            <h1>{text.labelOf(d.use)}</h1>
            <Pill tone={d.failed ? "warn" : "ok"}>
              {d.failed ? `${c.failed} · ${text.reason(d.reason || "other")}` : c.ok}
            </Pill>
            {d.toolErrors > 0 && <Tag tone="warn">{fill(text.a.uses.toolErrors, { n: d.toolErrors })}</Tag>}
            {d.toolReturned > 0 && <Tag>{fill(text.a.uses.toolReturned, { n: d.toolReturned })}</Tag>}
            <Tag line>
              <ServiceName name={d.use.service} namespace={d.use.namespace} environment={d.use.environment} small />
            </Tag>
          </div>
          <p>
            {fill(c.meta, { time: shortDateTime(d.startedAt, now), tools: d.tools })}
            {" · "}
            <span className="mono">{d.traceId}</span>
          </p>
        </div>
        <div className="row wrap">
          <Btn small icon="trace" href={paths.trace(d.traceId)}>
            {c.openTrace}
          </Btn>
          {d.incidentId && (
            <Btn small href={paths.incident(d.incidentId)}>
              {c.openIncident}
            </Btn>
          )}
        </div>
      </div>
      {longest && (
        <AiLine className="c12">
          <b>{fill(c.line, { duration: text.duration(d.durationMs), waiting: text.duration(d.waitingModelMs), round: longest.round, longest: text.duration(longest.durationMs) })}</b>
          {t.ui.join.sentence}
          {vs}
        </AiLine>
      )}
      <div className="trace-top c12">
        <UsualCard call={d} />
        <PerRoundCard call={d} />
      </div>
      <StepsCard call={d} />
      <ContentCard call={d} />
    </main>
  );
}
