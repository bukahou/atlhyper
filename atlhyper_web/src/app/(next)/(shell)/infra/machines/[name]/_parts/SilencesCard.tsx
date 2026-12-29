"use client";

/** 最近几次没有声音：从什么时候、到什么时候、一共多久 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { MachineDetail } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { shortDateTime, spanText } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function SilencesCard({ query }: { query: UseQueryResult<MachineDetail> }) {
  const { t } = useI18n();
  const s = t.ui.machines.page;
  const now = useNow();
  const n = query.data?.silences.length ?? 0;
  return (
    <Card title={s.silencesTitle} className="c8" aside={n > 0 ? <span>{fill(s.silencesAside, { n })}</span> : undefined}>
      <QueryBlock query={query} isEmpty={(d) => d.silences.length === 0} empty={s.silencesEmpty}>
        {({ silences }) => (
          <Table
            label={s.silencesTitle}
            columns={[
              { key: "from", header: s.silenceCols.from, width: "minmax(100px,1fr)" },
              { key: "to", header: s.silenceCols.to, width: "minmax(100px,1fr)" },
              { key: "span", header: s.silenceCols.span, width: "minmax(80px,auto)", align: "right" },
            ]}
            rows={silences.map((x) => ({
              key: x.startedAt,
              cells: {
                from: <span className="num">{shortDateTime(x.startedAt, now)}</span>,
                to: x.endedAt ? <span className="num">{shortDateTime(x.endedAt, now)}</span> : s.ongoing,
                span: <span className="num">{spanText(x.seconds, t.ui.time.span)}</span>,
              },
            }))}
          />
        )}
      </QueryBlock>
    </Card>
  );
}
