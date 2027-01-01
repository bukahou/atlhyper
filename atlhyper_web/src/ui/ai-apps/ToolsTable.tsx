"use client";

/**
 * AI 应用页「按工具」：每个工具在这段时间里调了几次、谁在用、每次调查平均几次、多慢、结果多大、出了什么错。
 * 没被用过的收成一行，点开看是哪些；用没用过、数都由后端给，访客可看（与「按用途」同一档）。
 */
import type { GenAITools, GenAIUses } from "@/api/genai";
import { useI18n } from "@/i18n/context";
import { compactNumber } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { Tag } from "@/ui/primitives/basic";
import { FoldCard } from "@/ui/primitives/FoldCard";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { toolErrorsText, toolNotesOf, toolSpeedText, toolTagsOf, toolUsesText } from "./tools-text";

export function ToolsTable({ uses }: { uses: GenAIUses }) {
  const { t } = useI18n();
  const a = t.ui.aiApps;
  const x = a.tools;
  const { items, unused } = uses.tools;
  const notes = toolNotesOf(uses.tools, uses.truncated, a);
  // 链路里没有工具的明细时，没有次数是不知道，不说成没用过
  const never = fill(uses.tools.traces === "ok" ? x.unused : x.noRecord, { n: unused.length });
  const footer = notes.length > 0 && (
    <div className="card-ft">
      {notes.map((n) => (
        <div key={n}>{n}</div>
      ))}
    </div>
  );
  return (
    <>
      {items.length > 0 && (
        <Card className="c12 tool-list" title={x.title} aside={<span>{x.aside}</span>}>
          <ToolRows label={x.title} items={items} />
          {footer}
        </Card>
      )}
      {unused.length > 0 && (
        <FoldCard id="unused-tools" title={never} summary={<span>{unused.map((it) => it.name).join(x.listSep)}</span>}>
          <ToolRows label={never} items={unused} />
          {items.length === 0 && footer}
        </FoldCard>
      )}
    </>
  );
}

function ToolRows({ label, items }: { label: string; items: GenAITools["items"] }) {
  const { t } = useI18n();
  const a = t.ui.aiApps;
  const x = a.tools;
  return (
    <Table
      ownPhone
      label={label}
      columns={[
        { key: "tool", header: x.colTool, width: "minmax(180px,1.3fr)", wrap: true },
        { key: "calls", header: x.colCalls, width: "76px", align: "right" },
        { key: "uses", header: x.colUses, width: "minmax(170px,1.4fr)", wrap: true },
        { key: "per", header: x.colPer, width: "minmax(120px,1fr)", wrap: true },
        { key: "speed", header: x.colSpeed, width: "minmax(164px,auto)", align: "right" },
        { key: "size", header: x.colSize, width: "84px", align: "right" },
        { key: "errors", header: x.colErrors, width: "minmax(130px,1.2fr)", wrap: true },
      ]}
      rows={items.map((it) => ({
        key: `${it.namespace}/${it.service}@${it.environment}|${it.name}`,
        cells: {
          tool: (
            <span className="two">
              <b className="mono">{it.name}</b>
              <small>{toolTagsOf(it, a)}</small>
            </span>
          ),
          calls: it.calls > 0 ? <span className="num">{fill(a.uses.times, { n: it.calls })}</span> : <span className="mut2">{x.never}</span>,
          uses: <span className="mut">{toolUsesText(it, a) || "—"}</span>,
          per:
            it.perInvestigation === null ? (
              "—"
            ) : (
              <span className="two">
                <span className="num">{fill(a.uses.times, { n: it.perInvestigation })}</span>
                {it.usedIn > 0 && <small>{fill(x.usedIn, { n: it.investigations, m: it.usedIn })}</small>}
              </span>
            ),
          speed: <span className="num">{toolSpeedText(it, t.ui.services.units)}</span>,
          size: <span className="num">{it.avgResultChars === null ? "—" : compactNumber(it.avgResultChars)}</span>,
          // 退回给模型改了再来的（参数不对、查不到）是设计里的一步，不上色；真的出错的标黄
          errors:
            it.errorCount === 0 ? (
              <span className="mut2">{it.calls > 0 ? x.noErrors : "—"}</span>
            ) : (
              <span className="two">
                <span>
                  <Tag tone={it.errors.some((e) => !e.returned) ? "warn" : undefined}>{fill(a.uses.times, { n: it.errorCount })}</Tag>
                </span>
                <small>{toolErrorsText(it, a)}</small>
              </span>
            ),
        },
      }))}
    />
  );
}
