"use client";

/**
 * 日志页最上面：标题与搜索框一行（右边是让 AtlHyper 帮着找），下面是能点的级别条数、正筛着的条件、看集群还是外面的机器。
 */
import type { ReactNode } from "react";
import type { LogHistogramResult } from "@/types/model/log";
import { useI18n } from "@/i18n/context";
import { AskButton } from "@/ui/ask/AskButton";
import { grouped } from "@/lib/format/number";
import { LogsOf } from "@/ui/logs/LogsOf";
import { Chip } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";

export function LogSearch({ draft, onDraft, onSearch, label, disabled }: { draft: string; onDraft: (v: string) => void; onSearch: () => void; label: string; disabled: boolean }) {
  const s = useI18n().t.ui.logs;
  return (
    <div className="c12 log-head">
      <h1>{s.title}</h1>
      <label className="ask-box">
        <Icon name="search" />
        <input type="text" value={draft} onChange={(e) => onDraft(e.target.value)} onKeyDown={(e) => e.key === "Enter" && onSearch()} placeholder={label} aria-label={label} disabled={disabled} autoComplete="off" />
        <AskButton>{s.ask}</AskButton>
      </label>
    </div>
  );
}

const LEVELS = ["error", "warn", "info", "other"] as const;

/** 级别的条数就是筛选；没有的级别不列（正筛着的那个照列，点得掉）。children：正筛着的别的条件 */
export function LogLevels({ histogram, level, onLevel, children }: { histogram: LogHistogramResult | undefined; level: string; onLevel: (v: string) => void; children?: ReactNode }) {
  const s = useI18n().t.ui.logs;
  const n = histogram?.levels;
  return (
    <div className="c12 log-levels">
      <div className="chips" role="group" aria-label={s.filters.level}>
        <Chip on={level === ""} onClick={() => onLevel("")}>{s.levelAll}{level === "" && histogram?.total !== undefined && <b>{grouped(histogram.total)}</b>}</Chip>
        {LEVELS.filter((k) => (n?.[k] ?? 0) > 0 || level === k).map((k) => (
          <Chip key={k} on={level === k} className={(n?.[k] ?? 0) > 0 ? `lv-${k}` : undefined} onClick={() => onLevel(level === k ? "" : k)}>
            {s.levels[k]}{n && <b>{grouped(n[k])}</b>}
          </Chip>
        ))}
        {children}
      </div>
      <LogsOf machine="" />
    </div>
  );
}
