"use client";

/**
 * AI 应用页的几张表：按用途（有没做完的在前）、最近的调用（要 traces.read）、AtlHyper 自己的预算（要 ai.settings.read，平时收成一行）。
 */
import { ServiceName } from "@/ui/identity/ServiceName";
import type { UseQueryResult } from "@tanstack/react-query";
import type { GenAICallList, GenAIUse, GenAIUses } from "@/api/genai";
import type { RoleBudget } from "@/api/ai-provider";
import { useI18n } from "@/i18n/context";
import { Sparkline } from "@/ui/charts/Sparkline";
import { compactNumber, grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { MeterValue, Tag, UiLink } from "@/ui/primitives/basic";
import { FoldCard } from "@/ui/primitives/FoldCard";
import { Card, Kv } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { paths } from "@/lib/paths";
import { useGenAIText } from "./text";

/** 最近 7 天集群里没有服务上报大模型段（后端判 instrumented: false）：写明缺什么、怎么接 */
export function NotInstrumented() {
  const { a } = useGenAIText();
  const n = a.notInstrumented;
  return (
    <Card className="c12" title={n.title}>
      <div className="card-bd">
        <p className="mut">{n.body}</p>
        <Kv rows={[[n.spansLabel, n.spans], [n.agentLabel, n.agent], ["service.name", n.name]]} />
      </div>
    </Card>
  );
}

/** 一种用途：哪个服务的、哪种用途（两张表同一个写法） */
function UseName({ use }: { use: GenAIUse }) {
  const { labelOf } = useGenAIText();
  return (
    <span className="use-name">
      <ServiceName name={use.service} namespace={use.namespace} environment={use.environment} withEnv small />
      <span>{labelOf(use)}</span>
    </span>
  );
}

export function UsesTable({ uses }: { uses: GenAIUses }) {
  const { a, noteOf, reason, duration } = useGenAIText();
  const u = a.uses;
  return (
    <Card className="c12 uses-list" title={u.title} aside={<span>{u.aside}</span>}>
      <Table
        ownPhone
        label={u.title}
        columns={[
          { key: "use", header: u.colUse, width: "minmax(190px,1.5fr)", wrap: true },
          { key: "model", header: u.colModel, width: "minmax(150px,1.1fr)" },
          { key: "calls", header: u.colCalls, width: "minmax(130px,1.2fr)" },
          { key: "rounds", header: u.colRounds, width: "96px", align: "right" },
          { key: "tokens", header: u.colTokens, width: "84px", align: "right" },
          { key: "p95", header: u.colP95, width: "72px", align: "right" },
          { key: "errors", header: u.colErrors, width: "56px", align: "right" },
          { key: "tag", header: "", width: "minmax(84px,auto)", align: "right" },
        ]}
        rows={uses.items.map((it) => ({
          key: `${it.use.namespace}/${it.use.service}@${it.use.environment}|${it.use.key}`,
          href: paths.aiCall(it.last.traceId, it.last.spanId, it.last.service),
          cells: {
            use: (
              <span className="two">
                <UseName use={it.use} />
                {noteOf(it.use) && <small>{noteOf(it.use)}</small>}
              </span>
            ),
            model: <span className="mono mut">{it.models.join(", ") || "—"}</span>,
            calls: (
              <span className="sp">
                <Sparkline values={it.callsSeries} />
                <em>{fill(u.times, { n: it.calls })}</em>
              </span>
            ),
            rounds: <span className="num">{fill(u.rounds, { n: it.roundsAvg })}</span>,
            tokens: <span className="num">{grouped(it.tokensPerCall)}<i>{u.colTokens}</i></span>,
            p95: <span className="num">{duration(it.p95Ms)}<i>{u.colP95}</i></span>,
            errors: <span className="num">{`${it.errorPct}%`}</span>,
            // 出错只看最终没完成的调用；工具退回给模型（设计里的一步）不上色，工具真的出错标黄，都不算进出错率
            tag:
              it.reasons.length > 0 ? (
                <Tag tone="warn">{`${reason(it.reasons[0].code)} ${it.reasons[0].count}`}</Tag>
              ) : it.toolErrors > 0 ? (
                <Tag tone="warn">{fill(u.toolErrors, { n: it.toolErrors })}</Tag>
              ) : it.toolReturned > 0 ? (
                <Tag>{fill(u.toolReturned, { n: it.toolReturned })}</Tag>
              ) : (
                <Tag>{u.ok}</Tag>
              ),
          },
        }))}
      />
    </Card>
  );
}

/** AtlHyper 自己的预算：本月用了多少 / 上限（上限 0 = 不限） */
export function BudgetCard({ budgets }: { budgets: UseQueryResult<RoleBudget[]> }) {
  const { t } = useI18n();
  const { a } = useGenAIText();
  const b = a.budget;
  const usedOf = (used: number, limit: number, label = "") => (
    <MeterValue value={limit > 0 ? (used / limit) * 100 : 0}>{`${label}${compactNumber(used)} / ${limit > 0 ? compactNumber(limit) : b.unlimited}`}</MeterValue>
  );
  if (!budgets.data && budgets.isError) return <Card className="c12" title={b.title}><LoadFailed query={budgets} /></Card>;
  return (
    <FoldCard id="budget" title={b.title} summary={<span>{b.aside}</span>}>
      <QueryBlock query={budgets} need="ai.settings.read" isEmpty={(l) => l.length === 0} empty={b.empty}>
        {(list) => (
          <>
            <Table
              label={b.title}
              columns={[
                { key: "role", header: b.colRole, width: "minmax(100px,1fr)", wrap: true },
                { key: "tokens", header: b.colTokens, width: "minmax(150px,1.6fr)" },
                { key: "calls", header: b.colCalls, width: "minmax(110px,1fr)" },
              ]}
              rows={list.map((r) => ({
                key: r.role,
                cells: {
                  role: (t.ui.ai.roles as Record<string, string>)[r.role] ?? r.role,
                  tokens: (
                    <span className="stack">
                      {usedOf(r.monthlyInputTokensUsed, r.monthlyInputTokenLimit, `${t.ui.ai.input} `)}
                      {usedOf(r.monthlyOutputTokensUsed, r.monthlyOutputTokenLimit, `${t.ui.ai.output} `)}
                      <small className="mut2">{`${t.ui.ai.cacheRead} ${compactNumber(r.monthlyCacheReadTokensUsed)}`}</small>
                    </span>
                  ),
                  calls: usedOf(r.monthlyCallsUsed, r.monthlyCallLimit),
                },
              }))}
            />
            <div className="card-ft">{b.note} <UiLink href={paths.settings("ai")}>{b.edit}</UiLink></div>
          </>
        )}
      </QueryBlock>
    </FoldCard>
  );
}

export function CallsCard({ calls }: { calls: UseQueryResult<GenAICallList> }) {
  const { a, reason, duration } = useGenAIText();
  const c = a.calls;
  const now = useNow(60_000);
  return (
    <Card className="c7 calls-list" title={c.title} aside={<span>{c.aside}</span>}>
      <QueryBlock query={calls} need="traces.read" isEmpty={(l) => l.items.length === 0} empty={c.empty}>
        {(list) => {
          const longest = Math.max(1, ...list.items.map((it) => it.durationMs));
          return (
            <>
              <Table
                ownPhone
                label={c.title}
                dense
                columns={[
                  { key: "at", header: c.colTime, width: "92px" },
                  { key: "use", header: c.colUse, width: "minmax(150px,1.6fr)", wrap: true },
                  { key: "rounds", header: c.colRounds, width: "48px", align: "right" },
                  { key: "tokens", header: c.colTokens, width: "64px", align: "right" },
                  { key: "dur", header: c.colDuration, width: "minmax(116px,1.1fr)" },
                  { key: "tag", header: "", width: "minmax(90px,auto)", align: "right" },
                ]}
                rows={list.items.map((it) => ({
                  key: `${it.traceId}/${it.spanId}`,
                  href: paths.aiCall(it.traceId, it.spanId, it.use.service),
                  cells: {
                    at: <span className="num">{shortDateTime(it.startedAt, now)}</span>,
                    use: <UseName use={it.use} />,
                    rounds: <span className="num">{it.rounds}</span>,
                    tokens: <span className="num">{grouped(it.tokens.total)}</span>,
                    dur: (
                      <MeterValue value={(it.durationMs / longest) * 100} tone={it.failed ? "warn" : ""}>
                        {duration(it.durationMs)}
                      </MeterValue>
                    ),
                    tag: it.failed ? <Tag tone="warn">{reason(it.reason || "other")}</Tag> : <Tag>{c.ok}</Tag>,
                  },
                }))}
              />
              {list.truncated && <div className="card-ft">{c.truncated}</div>}
            </>
          );
        }}
      </QueryBlock>
    </Card>
  );
}
