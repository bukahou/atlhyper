"use client";

/**
 * 日志正文（要 logs.read）：最新的在上面，点一行展开看服务、来源、所在请求与字段；「加载更早的」一次多取 50 条。
 */
import { useState } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { LogEntry, LogQueryResult } from "@/types/model/log";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { fill } from "@/ui/format/template";
import { Btn, Tag, type Tone } from "@/ui/primitives/basic";
import { Kv } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";

const LEVEL_OF: Record<string, { key: string; tone: Tone }> = {
  ERROR: { key: "error", tone: "crit" },
  SEVERE: { key: "error", tone: "crit" },
  WARN: { key: "warn", tone: "warn" },
  WARNING: { key: "warn", tone: "warn" },
  INFO: { key: "info", tone: "" },
};

const clock = (iso: string) => {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : `${d.toLocaleTimeString([], { hour12: false })}.${String(d.getMilliseconds()).padStart(3, "0")}`;
};

function Row({ e, open, onToggle }: { e: LogEntry; open: boolean; onToggle: () => void }) {
  const { t } = useI18n();
  const s = t.ui.logs;
  const lv = LEVEL_OF[e.severity] ?? { key: "other", tone: "" as Tone };
  const attrs = Object.entries(e.attributes ?? {});
  return (
    <>
      <button type="button" className={`logrow${open ? " open" : ""}`} onClick={onToggle} aria-expanded={open} style={{ width: "100%", textAlign: "left" }}>
        <span className="num">{clock(e.timestamp)}</span>
        <Tag tone={lv.tone}>{s.levels[lv.key] ?? e.severity}</Tag>
        <span className="mono mut">{e.serviceName}</span>
        <code>{e.body}</code>
      </button>
      {open && (
        <div className="logdetail">
          <Kv
            rows={[
              [s.fields.time, <span key="t" className="mono">{e.timestamp}</span>],
              [s.fields.service, <span key="s" className="mono">{e.serviceName || "—"}</span>],
              [s.fields.scope, <span key="c" className="mono">{e.scopeName || "—"}</span>],
              [s.fields.trace, <span key="r" className="mono">{e.traceId || "—"}</span>],
              ...(attrs.length > 0 ? ([[s.fields.attributes, <span key="a" className="mono">{attrs.map(([k, v]) => `${k}=${v}`).join(" · ")}</span>]] as [string, React.ReactNode][]) : []),
            ]}
          />
          <div className="codeblk wrapblk">{e.body}</div>
        </div>
      )}
    </>
  );
}

export function LogList({ query, onMore, canMore }: { query: UseQueryResult<LogQueryResult>; onMore: () => void; canMore: boolean }) {
  const { t } = useI18n();
  const s = t.ui.logs;
  const can = useCan();
  const [open, setOpen] = useState<string | null>(null);
  if (!can("logs.read")) {
    return (
      <section className="card c9">
        <div className="card-bd" style={{ paddingTop: 16 }}>
          <Locked need="logs.read" />
        </div>
      </section>
    );
  }
  const d = query.data;
  return (
    <section className="card c9">
      <header className="card-hd">
        <h2>{s.list.title}</h2>
        <span>{d && d.total > d.logs.length ? fill(s.list.shown, { total: d.total, count: d.logs.length }) : s.list.hint}</span>
      </header>
      <QueryBlock signal="logs" query={query} requireCluster isEmpty={(x) => x.logs.length === 0} empty={s.list.empty}>
        {(x) => (
          <>
            {x.logs.map((e, i) => {
              const key = `${e.timestamp}-${e.spanId}-${i}`;
              return <Row key={key} e={e} open={open === key} onToggle={() => setOpen(open === key ? null : key)} />;
            })}
            {canMore && x.total > x.logs.length && (
              <div className="card-bd">
                <Btn small onClick={onMore}>{s.list.more}</Btn>
              </div>
            )}
          </>
        )}
      </QueryBlock>
    </section>
  );
}
