"use client";

/**
 * 瀑布图：每一段一行，缩进是第几层（后端给 depth），条的位置是从开始过了多久（后端给 offsetMs）占总耗时的比例。
 * 名字折行写全，数据库的段下面写是哪条语句；服务与上一行相同时不重复写。
 * 连着重复的同一种操作（后端找好，见 repeats）合成一行「× N」，条上画出每一次，点开列全。
 * 事件页只要最费时的一条路（only）：从入口到最慢那一段，其余收成「另外 N 段，一共 X 毫秒」，点开看全。
 * 旧版 Agent 没有层级与偏移：按时间列出、条从 0 开始，并写明。
 */
import { useState, type CSSProperties } from "react";
import type { Span, SpanRun, TraceDetailView } from "@/types/model/apm";
import { useI18n } from "@/i18n/context";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";

/** 缩进到第几层为止：再深的也按这一层画，名字才放得下 */
const MAX_INDENT = 8;

/** 收起来的不到这么多段时不收：少几行不值得多点一下 */
const MIN_FOLDED = 3;

export function Waterfall({ spans: allSpans, only, repeats = [], totalMs, selected, slowest = "", onSelect }: { spans: Span[]; /** 给了就默认只画这条路（后端给的最费时的一条），其余收成一行 */ only?: TraceDetailView["slowPath"]; /** 自己花的时间最多的那一段（后端给）；没有为空串 */ slowest?: string; repeats?: SpanRun[]; totalMs: number; selected: string; onSelect: (id: string) => void }) {
  const { t } = useI18n();
  const d = t.ui.traces.detail;
  const units = t.ui.services.units;
  /** 点开了的几组（按第一段的编号） */
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  const [showAll, setShowAll] = useState(false);
  const folds = only !== undefined && only.otherSpans >= MIN_FOLDED;
  const spans = folds && !showAll ? allSpans.filter((s) => only.spanIds.includes(s.spanId)) : allSpans;
  const laidOut = spans.length > 0 && spans[0].offsetMs !== undefined;
  const total = totalMs > 0 ? totalMs : Math.max(1, ...spans.map((s) => s.durationMs));
  const pct = (v: number) => Math.max(0, Math.min(100, (v / total) * 100));
  const runs = new Map(repeats.map((r) => [r.firstSpanId, r]));

  const bar = (s: Span) => {
    const left = laidOut ? pct(s.offsetMs ?? 0) : 0;
    return <u key={s.spanId} style={{ left: `${left}%`, width: `${Math.max(0.4, Math.min(100 - left, pct(s.durationMs)))}%` }} />;
  };
  /** 合成一行的几段、或单独的一段；run 给了 = 收着的一组 */
  const row = (group: Span[], above: Span | undefined, run?: SpanRun) => {
    const s = group[0];
    const detail = [s.serviceName !== above?.serviceName && s.serviceName, s.db?.statement].filter(Boolean).join(" · ");
    const pick = () => {
      if (run) toggle(run.firstSpanId);
      onSelect(s.spanId);
    };
    return (
      <button
        key={s.spanId}
        type="button"
        className={[s.statusCode === "Error" && "bad", s.spanId === selected && "sel", !run && s.spanId === slowest && "slowest"].filter(Boolean).join(" ") || undefined}
        aria-expanded={run ? false : undefined}
        onClick={pick}
      >
        <span style={{ "--depth": Math.min(MAX_INDENT, s.depth ?? 0) } as CSSProperties}>
          <b>{s.operation || s.spanName}</b>
          {run && <strong>{fill(d.repeat, { n: run.count, slowest: msText(run.slowestMs, units) })}</strong>}
          {!run && s.spanId === slowest && <strong>{t.ui.glance.proof.slowHere}</strong>}
          {detail && <small>{detail}</small>}
        </span>
        <i>{group.map(bar)}</i>
        <em>{msText(run ? run.elapsedMs : s.durationMs, units)}</em>
      </button>
    );
  };
  const toggle = (id: string) =>
    setOpen((v) => {
      const next = new Set(v);
      if (!next.delete(id)) next.add(id);
      return next;
    });

  const rows = [];
  for (let i = 0; i < spans.length; ) {
    const run = runs.get(spans[i].spanId);
    const n = run ? Math.min(run.count, spans.length - i) : 1;
    const group = spans.slice(i, i + n);
    if (run && !open.has(run.firstSpanId)) rows.push(row(group, spans[i - 1], run));
    else rows.push(...group.map((s, k) => row([s], k > 0 ? group[k - 1] : spans[i - 1])));
    if (run && open.has(run.firstSpanId)) {
      rows.push(
        <button key={`fold-${run.firstSpanId}`} type="button" className="wfl-fold" aria-expanded onClick={() => toggle(run.firstSpanId)}>
          {fill(d.repeatHide, { n: run.count })}
        </button>,
      );
    }
    i += n;
  }
  return (
    <>
      {!laidOut && <p className="sm mut2" style={{ padding: "0 16px" }}>{d.oldAgent}</p>}
      <div className="wfl">
        <div className="wfl-ruler" aria-hidden="true">
          {[0, 0.5, 1].map((f) => (
            <span key={f}>{msText(total * f, units)}</span>
          ))}
        </div>
        {rows}
        {folds && (
          <button type="button" className="wfl-fold" aria-expanded={showAll} onClick={() => setShowAll((v) => !v)}>
            {showAll ? d.onlySlowPath : fill(d.otherSpans, { n: only.otherSpans, ms: msText(only.otherMs, units) })}
          </button>
        )}
      </div>
    </>
  );
}
