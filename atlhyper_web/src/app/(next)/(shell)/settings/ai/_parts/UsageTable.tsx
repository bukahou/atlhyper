"use client";

import type { RoleBudget } from "@/api/ai-provider";
import { useI18n } from "@/i18n/context";
import { compactNumber, grouped } from "@/ui/format/number";
import { Btn, MeterValue, UiLink } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { LongText } from "@/ui/primitives/LongText";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { LockedAction } from "@/ui/states/Locked";
import { paths } from "@/ui/paths";
import { roleName, roleWhen } from "./role-text";

/** 用量 / 上限的量条；上限 0 = 不限，不画比例。配色由后端给（提醒门槛只在后端） */
function UsedOf({ used, limit, label, unlimited, tone }: { used: number; limit: number; label: string; unlimited: string; tone: RoleBudget["monthlyInputTone"] }) {
  const pct = limit > 0 ? (used / limit) * 100 : 0;
  return (
    <MeterValue value={pct} tone={tone || undefined}>
      {`${label} ${compactNumber(used)} / ${limit > 0 ? compactNumber(limit) : unlimited}`}
    </MeterValue>
  );
}

export function UsageTable({ budgets, canWrite, onEdit }: { budgets: RoleBudget[]; canWrite: boolean; onEdit: (b: RoleBudget) => void }) {
  const { t } = useI18n();
  const a = t.ui.ai;
  const detail = paths.aiApps();
  return (
    <Card
      title={a.usage}
      aside={
        <>
          {detail && <UiLink href={detail}>{a.usageDetail}</UiLink>}
          <Hint>{a.usageAside}</Hint>
        </>
      }
    >
      <Table
        label={a.usage}
        stack
        columns={[
          { key: "role", header: a.role, width: "minmax(190px,2.2fr)", wrap: true },
          { key: "model", header: a.model, width: "minmax(130px,1.1fr)" },
          { key: "tokens", header: a.monthTokens, width: "minmax(180px,1.4fr)", wrap: true },
          { key: "calls", header: a.monthCalls, width: "minmax(96px,.8fr)" },
          { key: "ops", header: "", width: "minmax(80px,auto)", align: "right" },
        ]}
        rows={budgets.map((b) => ({
          key: b.role,
          cells: {
            role: (
              <span className="two">
                <b>{roleName(b.role, a)}</b>
                <LongText>{roleWhen(b, a)}</LongText>
              </span>
            ),
            model: b.provider ? <span className="mono">{b.provider.model}</span> : <span className="mut2">{a.notAssigned}</span>,
            tokens: (
              <span className="stack">
                <UsedOf used={b.monthlyInputTokensUsed} limit={b.monthlyInputTokenLimit} label={a.input} unlimited={a.unlimited} tone={b.monthlyInputTone} />
                <UsedOf used={b.monthlyOutputTokensUsed} limit={b.monthlyOutputTokenLimit} label={a.output} unlimited={a.unlimited} tone={b.monthlyOutputTone} />
                <small className="mut2">{`${a.cacheRead} ${compactNumber(b.monthlyCacheReadTokensUsed)}`}</small>
              </span>
            ),
            calls: <span className="num">{`${grouped(b.monthlyCallsUsed)} / ${b.monthlyCallLimit > 0 ? grouped(b.monthlyCallLimit) : a.unlimited}`}</span>,
            ops: canWrite ? <Btn small onClick={() => onEdit(b)}>{a.editBudget}</Btn> : <LockedAction need="ai.settings.write">{a.editBudget}</LockedAction>,
          },
        }))}
      />
    </Card>
  );
}
