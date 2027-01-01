"use client";

/**
 * 设置 · 通知的「维护时段」一栏：这一栏是什么 → 现在在不在时段里 → 全部时段（已结束的另列）→ 时段里会怎样。
 * 状态、下一次、先后都由后端给；focusId 是从事件页点过来要看的那一条。
 */
import { useQuery } from "@tanstack/react-query";
import type { MaintenanceWindow } from "@/api/maintenance";
import { useI18n } from "@/i18n/context";
import { MOCK_MAINTENANCE_WINDOWS } from "@/mock/notify";
import { maintenanceWindowsQuery } from "@/queries/maintenance";
import { fill } from "@/lib/format/template";
import { deviceTimeZone } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn } from "@/ui/primitives/basic";
import { FoldCard } from "@/ui/primitives/FoldCard";
import { Card, Note } from "@/ui/primitives/layout";
import { LockedAction } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import type { Mode } from "../mode";
import { QuietChoice } from "../QuietChoice";
import { NowBar } from "./NowBar";
import { WindowRow, type WindowAction } from "./WindowRow";

interface Props {
  mode: Mode;
  focusId: number | null;
  /** 照空状态里的例子新建 */
  onExample: () => void;
  onAction: (action: WindowAction, target: MaintenanceWindow) => void;
}

export function MaintenanceTab({ mode, ...rest }: Props) {
  const real = mode === "real";
  const list = useQuery(maintenanceWindowsQuery(real));
  return (
    <>
      <QuietChoice here="window" />
      {real ? (
        <QueryBlock query={list}>{(x) => <Windows windows={x.windows} max={x.limits.maxWindows} real {...rest} />}</QueryBlock>
      ) : (
        <Windows windows={MOCK_MAINTENANCE_WINDOWS} max={null} real={false} {...rest} />
      )}
      <Rules />
    </>
  );
}

function Windows({ windows, max, real, focusId, onExample, onAction }: Omit<Props, "mode"> & { windows: MaintenanceWindow[]; max: number | null; real: boolean }) {
  const { t } = useI18n();
  const m = t.ui.maintenance;
  const viewer = { viewer: deviceTimeZone(), now: useNow(15_000) };
  if (windows.length === 0) {
    return (
      <section className="card mw-empty">
        <b>{m.empty.title}</b>
        <p>{m.empty.body}</p>
        <p>{m.empty.example}</p>
        {real ? <Btn variant="primary" icon="plus" onClick={onExample}>{m.empty.use}</Btn> : <LockedAction need="notify.manage">{m.empty.use}</LockedAction>}
      </section>
    );
  }
  const rows = (list: MaintenanceWindow[]) => (
    <ul className="mw-list">
      {list.map((w) => <WindowRow key={w.id} window={w} viewer={viewer} focused={w.id === focusId} real={real} onAction={onAction} />)}
    </ul>
  );
  const ended = windows.filter((w) => w.state === "ended");
  const current = windows.filter((w) => w.state !== "ended");
  return (
    <>
      <NowBar windows={windows} viewer={viewer} />
      {focusId !== null && !windows.some((w) => w.id === focusId) && <Note tone="warn">{m.list.gone}</Note>}
      {max !== null && windows.length >= max && <Note tone="warn">{fill(m.list.full, { n: max })}</Note>}
      {current.length > 0 && <Card title={m.list.title}>{rows(current)}</Card>}
      {ended.length > 0 && <Card title={m.list.ended}>{rows(ended)}</Card>}
    </>
  );
}

function Rules() {
  const { t } = useI18n();
  const { title, items } = t.ui.maintenance.rules;
  return (
    <FoldCard title={title}>
      <dl className="mw-rules">
        {items.map((x) => (
          <div key={x.when}>
            <dt>{x.when}</dt>
            <dd>{x.what}</dd>
          </div>
        ))}
      </dl>
    </FoldCard>
  );
}
