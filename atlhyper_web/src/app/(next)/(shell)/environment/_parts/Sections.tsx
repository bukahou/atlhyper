"use client";

/** 环境体检的几块：要你做的、要留意的（一样一行，带为什么、怎么开、缺了影响什么）；还说不出来的；正常的与本来就没有的收成一行 */
import { useI18n } from "@/i18n/context";
import type { EnvironmentItem, EnvironmentRow } from "@/types/environment";
import { useEnvironmentText } from "@/ui/environment/useEnvironmentText";
import { Tag } from "@/ui/primitives/basic";
import { FoldCard } from "@/ui/primitives/FoldCard";
import { Card } from "@/ui/primitives/layout";
import { HowTo } from "./HowTo";

export function ItemsCard({ title, aside, items, clusterId }: { title: string; aside: string; items: EnvironmentItem[]; clusterId: string }) {
  const { say, nameOf } = useEnvironmentText();
  return (
    <Card title={title} aside={<span>{aside}</span>} className="c12">
      {items.map((it) => (
        <section className="env-item" key={it.key} data-key={it.key}>
          <div>
            <h3>{nameOf(it.key, it.about)}</h3>
            <Tag tone={it.tone === "warn" ? "warn" : ""} line={it.tone !== "warn"}>{say(it.tag)}</Tag>
          </div>
          <div className="env-how">
            <p>{say(it.why)}</p>
            {it.how && <HowTo how={it.how} clusterId={clusterId} />}
            {it.missing && <span className="xs mut2">{say(it.missing)}</span>}
          </div>
        </section>
      ))}
    </Card>
  );
}

/** 还说不出来的：直接列着 */
export function RowsCard({ title, rows }: { title: string; rows: EnvironmentRow[] }) {
  return (
    <Card title={title} className="c12">
      <Rows rows={rows} className="env-rows" />
    </Card>
  );
}

/** 不用人管的（正常的、这里本来就没有的）收成一行：几项、是哪几项，点开看各自的现状 */
export function FoldedRows({ id, title, rows, note }: { id: string; title: string; rows: EnvironmentRow[]; note?: string }) {
  const { t } = useI18n();
  const { nameOf } = useEnvironmentText();
  return (
    <FoldCard id={id} title={title} summary={<><span>{rows.map((r) => nameOf(r.key)).join(t.ui.join.list)}</span>{note && <small className="mut2">{note}</small>}</>}>
      <Rows rows={rows} className="env-grid" />
    </FoldCard>
  );
}

function Rows({ rows, className }: { rows: EnvironmentRow[]; className: string }) {
  const { say, nameOf } = useEnvironmentText();
  return (
    <dl className={className}>
      {rows.map((r) => (
        <div key={r.key} data-key={r.key}>
          <dt>{nameOf(r.key)}</dt>
          <dd>{say(r.text)}</dd>
        </div>
      ))}
    </dl>
  );
}
