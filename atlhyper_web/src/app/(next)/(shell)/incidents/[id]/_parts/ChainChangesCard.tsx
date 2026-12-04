"use client";

/**
 * 这段时间的变更和作业：故障链时间轴内的变更（C5），加上后端给的结论（这段时间有没有变更、源头开始前不久有没有发布）。
 * 数据与故障链同一个接口、同一份缓存。
 */
import { ReleaseCommits } from "@/ui/code/ReleaseCommits";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { incidentChainQuery } from "@/queries/aiops";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { Dot } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { changeText } from "@/ui/resources/change-text";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function ChainChangesCard({ id }: { id: string }) {
  const { t } = useI18n();
  const c = t.ui.incidents.chain;
  const r = t.ui.resources;
  const now = useNow(60_000);
  const phrase = usePhraseText();
  const query = useQuery(incidentChainQuery(id));
  return (
    <Card title={c.changesTitle} aside={<span>{c.changesAside}</span>} className="c12">
      <QueryBlock query={query}>
        {(x) => (
          <div className="card-bd">
            {x.changeSummary.map((p, i) => (
              <p key={i} className="sm">
                {phrase(p)}
              </p>
            ))}
            {x.changes.map((ch) => {
              const text = changeText(ch, r);
              return (
                <div key={ch.id} className="inc done">
                  <Dot tone="" />
                  <b>
                    {shortDateTime(ch.at, now)} · {ch.entity.namespace ? `${ch.entity.namespace}/` : ""}
                    {ch.entity.name} · {text.title}
                  </b>
                  {text.sub.length > 0 && <span>{text.sub.join("；")}</span>}
                  {ch.kind === "rollout" && <ReleaseCommits namespace={ch.entity.namespace} name={ch.entity.name} at={ch.at} />}
                </div>
              );
            })}
          </div>
        )}
      </QueryBlock>
    </Card>
  );
}
