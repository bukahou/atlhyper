"use client";

/**
 * 一类 K8s 资源的清单：名字前带状态点，按名字筛、只看不正常的（对已加载的数据即时筛）。
 * 每一类的列与取值在 lists/ 里定义。
 */
import type { ReactNode } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Dot, type Tone } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table, type Column } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";

export interface KindRow {
  key: string;
  name: string;
  tone: Tone;
  cells: Record<string, ReactNode>;
}

export interface KindFilter {
  text: string;
  abnormal: boolean;
}

export const toneOf = (tone: string | undefined): Tone => (tone === "warn" || tone === "crit" || tone === "ok" ? tone : "");

export function KindTable<T>({ title, query, columns, toRow, filter }: { title: string; query: UseQueryResult<T[]>; columns: Column[]; toRow: (item: T) => KindRow; filter: KindFilter }) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const all = (query.data ?? []).map(toRow);
  const text = filter.text.trim().toLowerCase();
  const shown = all.filter((r) => (!text || r.name.toLowerCase().includes(text)) && (!filter.abnormal || r.tone === "warn" || r.tone === "crit"));
  const aside = query.data ? (shown.length === all.length ? fill(s.total, { count: all.length }) : fill(s.shown, { count: all.length, shown: shown.length })) : "";
  return (
    <Card title={title} aside={<span>{aside}</span>} className="c12">
      <QueryBlock query={query} requireCluster isEmpty={(d) => d.length === 0} empty={s.empty}>
        {() =>
          shown.length === 0 ? (
            <div className="empty">{s.noMatch}</div>
          ) : (
            <Table
              label={title}
              columns={columns}
              rows={shown.map((r) => ({
                key: r.key,
                cells: {
                  ...r.cells,
                  name: (
                    <span className="nm">
                      <Dot tone={r.tone} />
                      <b>{r.name}</b>
                    </span>
                  ),
                },
              }))}
            />
          )
        }
      </QueryBlock>
    </Card>
  );
}
