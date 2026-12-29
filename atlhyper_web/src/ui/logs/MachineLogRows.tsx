"use client";

/** 外面的机器的日志，一条一行，新的在上面；点一行展开看是哪个单元、哪个容器、哪个文件的，与全文 */
import { useState, type CSSProperties, type ReactNode } from "react";
import type { MachineLogEntry } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { rowTime } from "@/ui/format/time";
import { rowTimes } from "@/ui/logs/list-hint";
import { logLevelTone } from "@/ui/logs/log-level";
import { Tag } from "@/ui/primitives/basic";
import { Kv } from "@/ui/primitives/layout";

/** 从哪来的那一列给多宽（字符数）：放得下列出来的最长的那个，太长的到此为止、用省略号 */
const originColumn = (rows: MachineLogEntry[]) => Math.min(36, Math.max(10, ...rows.map((e) => e.origin.length))) + 1;

export function MachineLogRows({ rows, withDate }: { rows: MachineLogEntry[]; withDate: boolean }) {
  const [open, setOpen] = useState<string | null>(null);
  return (
    <div style={{ "--svc": `${originColumn(rows)}ch` } as CSSProperties}>
      {rows.map((e, i) => {
        const key = `${e.timestamp}-${i}`;
        return <Row key={key} e={e} withDate={withDate} open={open === key} onToggle={() => setOpen(open === key ? null : key)} />;
      })}
    </div>
  );
}

function Row({ e, withDate, open, onToggle }: { e: MachineLogEntry; withDate: boolean; open: boolean; onToggle: () => void }) {
  const { t } = useI18n();
  const s = t.ui.machines.logs;
  const times = rowTimes(e.timestamp);
  const mono = (value: string) => <span className="mono">{value}</span>;
  const rows: [ReactNode, ReactNode][] = [
    [t.ui.logs.fields.time, mono(times.local)],
    [t.ui.logs.fields.timeUtc, mono(times.utc)],
    [s.sources[e.source], mono(e.origin || t.ui.machines.noReading)],
  ];
  if (e.identifier && e.identifier !== e.origin) rows.push([s.identifier, mono(e.identifier)]);
  if (e.stream) rows.push([s.stream, mono(e.stream)]);
  return (
    <>
      <button type="button" className={`logrow${open ? " open" : ""}${withDate ? " dated" : ""}`} onClick={onToggle} aria-expanded={open} style={{ width: "100%", textAlign: "left" }}>
        <span className="num">{rowTime(e.timestamp, withDate, true)}</span>
        <Tag tone={logLevelTone(e.level)}>{t.ui.logs.levels[e.level]}</Tag>
        <span className="mono mut">{e.origin}</span>
        <code>{e.body}</code>
      </button>
      {open && (
        <div className="logdetail">
          <Kv rows={rows} />
          <div className="codeblk wrapblk">{e.body}</div>
        </div>
      )}
    </>
  );
}
