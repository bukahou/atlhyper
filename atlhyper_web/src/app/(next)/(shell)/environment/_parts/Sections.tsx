"use client";

/** 环境体检的几块：要你做的、要留意的（一样一行，带为什么、怎么开、缺了影响什么）；都正常；本来就没有、还说不出来的 */
import type { EnvironmentItem, EnvironmentRow } from "@/types/environment";
import { useEnvironmentText } from "@/ui/environment/useEnvironmentText";
import { Tag } from "@/ui/primitives/basic";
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

export function RowsCard({ title, aside, rows, compact }: { title: string; aside?: string; rows: EnvironmentRow[]; compact?: boolean }) {
  const { say, nameOf } = useEnvironmentText();
  return (
    <Card title={title} aside={aside ? <span>{aside}</span> : undefined} className="c12">
      <dl className={compact ? "env-fine" : "env-rows"}>
        {rows.map((r) => (
          <div key={r.key} data-key={r.key}>
            <dt>{nameOf(r.key)}</dt>
            <dd>{say(r.text)}</dd>
          </div>
        ))}
      </dl>
    </Card>
  );
}
