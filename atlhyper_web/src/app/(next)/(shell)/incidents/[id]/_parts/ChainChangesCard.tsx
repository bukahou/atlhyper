"use client";

/**
 * 这段时间的变更和作业：故障链时间轴内的变更（C5），加上后端给的结论（这段时间有没有变更、源头开始前不久有没有发布）。
 * 数据与故障链同一个接口、同一份缓存。
 */
import { useState } from "react";
import { ReleaseCommits } from "@/ui/code/ReleaseCommits";
import { useQuery } from "@tanstack/react-query";
import type { ChangeItem } from "@/api/changes";
import { useI18n } from "@/i18n/context";
import { incidentChainQuery } from "@/queries/aiops";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { Btn, Dot } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { changeText } from "@/ui/resources/change-text";
import { fill } from "@/ui/format/template";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function ChainChangesCard({ id }: { id: string }) {
  const { t } = useI18n();
  const c = t.ui.incidents.chain;
  const r = t.ui.resources;
  const now = useNow(60_000);
  const phrase = usePhraseText();
  const query = useQuery(incidentChainQuery(id));
  const [showOthers, setShowOthers] = useState(false);
  const row = (ch: ChangeItem) => {
    const text = changeText(ch, r);
    return (
      <div key={ch.id} className="inc done">
        <Dot tone="" />
        <b>
          {shortDateTime(ch.at, now)} · {ch.entity.namespace ? `${ch.entity.namespace}/` : ""}
          {ch.entity.name} · {text.title}
        </b>
        {text.sub.length > 0 && <span>{text.sub.join("；")}</span>}
        {ch.kind === "rollout" && <ReleaseCommits workload={ch.entity.key} at={ch.at} />}
      </div>
    );
  };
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
            {x.changes.map(row)}
            {/* 与这起事件的对象无关的（后端分好）默认折叠 */}
            {x.otherChanges.length > 0 && (
              <Btn small onClick={() => setShowOthers((v) => !v)}>
                {showOthers ? c.otherChangesHide : fill(c.otherChangesShow, { n: x.otherChanges.length })}
              </Btn>
            )}
            {showOthers && x.otherChanges.map(row)}
          </div>
        )}
      </QueryBlock>
    </Card>
  );
}
