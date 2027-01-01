"use client";

/**
 * 一条链路的每一步：缩进是谁调用谁，条的颜色是哪个服务（查数据库、等外面的用发起它的那个服务的浅色），
 * 位置与长短是从什么时候起、花了多久。同一种小调用收成一行「×N」；最慢的标黄，红的只给真的出错。
 * 点一行，详情在它下面当场展开（renderDetail 给了才有）。onlySlowPath：先只画最费时的那条路（事件页）。
 */
import { useState, type CSSProperties, type ReactNode } from "react";
import type { TraceFlow, TraceStep } from "@/types/model/apm";
import { useI18n } from "@/i18n/context";
import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import type { ShownIdentity } from "@/ui/identity/directory";
import { OtherTile, ServiceTile } from "@/ui/identity/Tile";
import { useIdentityTitle } from "@/ui/identity/ServiceName";
import { useIdentity } from "@/ui/identity/useIdentity";
import { Tag } from "@/ui/primitives/basic";
import { useFirstRows } from "@/ui/primitives/MoreRows";
import { rowsOf, type StepRow } from "./step-rows";

/** 缩进到第几层为止：再深的也按这一层画，名字才放得下 */
const MAX_INDENT = 8;
/** 先画这么多行，其余点开才画：几千步的一次全画出来会卡 */
const FIRST_ROWS = 200;

interface TraceStepsProps {
  flow: TraceFlow;
  totalMs: number;
  onlySlowPath?: boolean;
  /** 刚打开时展开哪一步（出错的那一步） */
  initial?: string;
  renderDetail?: (step: TraceStep) => ReactNode;
}

export function TraceSteps({ flow, totalMs, onlySlowPath = false, initial = "", renderDetail }: TraceStepsProps) {
  const { t } = useI18n();
  const d = t.ui.traces.detail;
  const units = t.ui.services.units;
  const identityOf = useIdentity();
  const services = flow.services.map((s) => identityOf({ name: s.name, namespace: s.namespace || undefined, environment: s.environment || undefined }));
  const [openRuns, setOpenRuns] = useState<ReadonlySet<string>>(new Set());
  const [picked, setPicked] = useState(initial);
  const [showAll, setShowAll] = useState(false);
  const { rows, hidden } = rowsOf(flow, { openRuns, onlySlowPath: onlySlowPath && !showAll });
  // 出错的、最慢的不能藏在「另外 N 行」里
  const last = rows.findLastIndex((r) => r.steps.some((s) => s.failed || s.slowest));
  const { shown, more } = useFirstRows(rows, Math.max(FIRST_ROWS, last + 1));
  const total = totalMs > 0 ? totalMs : Math.max(1, ...flow.steps.map((s) => s.offsetMs + s.durationMs));
  const toggleRun = (first: string) => {
    const next = new Set(openRuns);
    if (!next.delete(first)) next.add(first);
    setOpenRuns(next);
  };
  return (
    <div className="trace-steps">
      <div className="steps-hd">
        <div>
          <h2>{d.steps}</h2>
          <span className="mut2 sm">{d.stepsHint}</span>
        </div>
        <div className="steps-ruler" aria-hidden="true">
          {[0, 0.5, 1].map((f) => <span key={f}>{msText(total * f, units)}</span>)}
        </div>
      </div>
      {shown.map((row) => {
        const step = row.steps[0];
        const open = picked === step.id && row.kind === "step";
        return (
          <div key={`${row.kind}:${step.id}`} className={`trace-step${step.failed ? " failed" : ""}${open ? " open" : ""}`}>
            <StepButton row={row} total={total} owner={services[step.service]} expandable={row.kind !== "step" || renderDetail !== undefined} open={open} onClick={() => (row.kind === "step" ? setPicked(open ? "" : step.id) : toggleRun(step.id))} />
            {open && renderDetail && <div className="step-detail">{renderDetail(step)}</div>}
          </div>
        );
      })}
      {more}
      {onlySlowPath && hidden + (showAll ? flow.others.steps : 0) > 0 && (
        <button type="button" className="more-rows" aria-expanded={showAll} onClick={() => setShowAll((v) => !v)}>
          {showAll ? d.onlySlowPath : fill(d.otherSteps, { n: flow.others.steps, ms: msText(flow.others.ms, units) })}
        </button>
      )}
    </div>
  );
}

interface StepButtonProps {
  row: StepRow;
  total: number;
  owner: ShownIdentity;
  expandable: boolean;
  open: boolean;
  onClick: () => void;
}

function StepButton({ row, total, owner, expandable, open, onClick }: StepButtonProps) {
  const { t } = useI18n();
  const d = t.ui.traces.detail;
  const units = t.ui.services.units;
  const titleOf = useIdentityTitle();
  const step = row.steps[0];
  const run = row.kind === "run" ? row.run : null;
  const byService = step.kind === "service" || step.kind === "internal";
  const who = byService ? owner.short : step.kind === "database" ? (d.databases[step.target] ?? step.target) : step.target || d.external;
  const pct = (v: number) => Math.max(0, Math.min(100, (v / total) * 100));
  const text = run ? run.text : step.text;
  return (
    <button type="button" className={step.kind} aria-expanded={expandable ? (row.kind === "runEnd" ? true : row.kind === "run" ? false : open) : undefined} onClick={onClick} title={row.kind === "step" ? step.fullText : undefined}>
      <span className="step-name" style={{ "--depth": Math.min(MAX_INDENT, step.depth) } as CSSProperties}>
        {byService ? <ServiceTile of={owner} small /> : <OtherTile mark={step.mark} small />}
        <b title={byService ? titleOf(owner) : undefined}>{who}</b>
        {row.kind === "runEnd" ? <small className="fold">{fill(d.runHide, { n: row.run.count })}</small> : <small>{text}</small>}
        {run && <em>×{run.count}</em>}
      </span>
      <span className={`step-track hue${owner.color}${byService ? "" : " light"}`}>
        {row.steps.map((s) => {
          const left = pct(s.offsetMs);
          return <u key={s.id} style={{ left: `${left}%`, width: `${Math.max(0.35, Math.min(100 - left, pct(s.durationMs)))}%` }} />;
        })}
      </span>
      <span className="step-ms">
        {step.failed && <Tag tone="crit">{d.failed}</Tag>}
        {row.steps.some((s) => s.slowest) && <Tag tone="warn">{d.slowest}</Tag>}
        <i>{msText(row.kind === "step" ? step.durationMs : row.run.elapsedMs, units)}</i>
      </span>
    </button>
  );
}
