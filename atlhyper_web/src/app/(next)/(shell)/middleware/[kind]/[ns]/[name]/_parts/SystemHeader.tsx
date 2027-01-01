"use client";

/** 名字、怎样、是哪一种、什么版本、各种角色几个、现在谁是主；有还没好的事件时点过去 */
import type { MiddlewareSystem } from "@/api/middleware";
import { useI18n } from "@/i18n/context";
import { AskButton } from "@/ui/ask/AskButton";
import { OtherTile } from "@/ui/identity/Tile";
import { toneOf } from "@/ui/middleware/SystemsTable";
import { statusText, systemName } from "@/ui/middleware/texts";
import { paths } from "@/lib/paths";
import { Btn, Pill, Tag } from "@/ui/primitives/basic";
import { PageHeader } from "@/ui/primitives/layout";

export function SystemHeader({ system: x }: { system: MiddlewareSystem }) {
  const { t } = useI18n();
  const s = t.ui.middleware;
  const open = x.incidents?.find((i) => i.resolvedAt === null);
  const roles = x.roles.map((r) => `${s.instances.roles[r.role] ?? r.role} × ${r.total}`).join(" · ");
  return (
    <PageHeader
      className="c12"
      title={
        <span className="row wrap">
          <OtherTile mark={x.mark} />
          <span className="mono brk">{systemName(x, s)}</span>
          {!x.tracesOnly && <Pill tone={toneOf(x.status.tone)}>{x.findings.length > 0 || x.status.tone === "ok" ? statusText(x.status.code, s) : s.page.noData}</Pill>}
          <Tag line>{[x.kindLabel, x.version].filter(Boolean).join(" ")}</Tag>
          {roles && <Tag line>{roles}</Tag>}
          {x.primaries.length > 0 && <Tag line>{`${s.instances.primary}${t.ui.join.colon}${x.primaries.join(t.ui.join.list)}`}</Tag>}
        </span>
      }
      actions={
        <span className="row wrap">
          {open && <Btn small variant="danger" href={paths.incident(open.id)}>{s.page.incident}</Btn>}
          <AskButton>{t.ui.infra.node.ask}</AskButton>
        </span>
      }
    />
  );
}
