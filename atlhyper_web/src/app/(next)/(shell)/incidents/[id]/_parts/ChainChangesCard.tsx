"use client";

/**
 * 这段时间的变更和作业：故障链时间轴内与开始前不久的变更（早于开始的写出早多久；与事件的对象无关的折叠），加上后端给的结论（这段时间有没有变更、源头开始前不久有没有发布）。
 * 数据与故障链同一个接口、同一份缓存。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { ChangeItem } from "@/api/changes";
import { useI18n } from "@/i18n/context";
import { incidentChainQuery } from "@/queries/aiops";
import { useNow } from "@/ui/hooks/useNow";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { Btn, UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { ChangeRow } from "@/ui/resources/ChangeRow";
import { beforeStartText } from "@/lib/incident/round";
import { windowText } from "@/ui/format/time";
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function ChainChangesCard({ id }: { id: string }) {
  const { t } = useI18n();
  const c = t.ui.incidents.chain;
  const r = t.ui.resources;
  const now = useNow(60_000);
  const phrase = usePhraseText();
  const query = useQuery(incidentChainQuery(id));
  const [showOthers, setShowOthers] = useState(false);
  const round = query.data?.round != null;
  // 早于开始的写出早多久；入口事件路径上的组件：后端写了为什么有关。都放在这一行下面
  const row = (ch: ChangeItem) => (
    <div key={ch.id}>
      <ChangeRow item={ch} now={now} showEntity />
      {ch.beforeStartSeconds !== undefined && <p className="sm mut">{beforeStartText(ch.beforeStartSeconds, round, c, t.ui.incidents.duration)}</p>}
      {ch.related && <p className="sm mut">{fill(c.relatedBecause, { why: phrase(ch.related) })}</p>}
    </div>
  );
  const aside = query.data ? fill(c.changesAside, { before: windowText(query.data.changesBeforeSeconds, t.ui.insight.span) }) : "";
  return (
    <Card title={c.changesTitle} aside={<span>{aside}</span>} className="c12">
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
            {/* 全集群这段时间的变更（同一个时间轴） */}
            <p className="sm">
              <UiLink href={paths.changes({ from: x.window.from, to: x.window.to })}>{r.changesPage.allOf}</UiLink>
            </p>
          </div>
        )}
      </QueryBlock>
    </Card>
  );
}
