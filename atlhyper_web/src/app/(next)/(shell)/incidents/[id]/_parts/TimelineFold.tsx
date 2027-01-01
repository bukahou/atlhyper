"use client";

/**
 * 时间线：事件自己的变化与有关的变更按时间排在一起（后端排好、按权限裁好）；底下是关于变更的结论与无关的几条（收着）。
 * 数据与故障链同一个接口、同一份缓存。故障链要等历史查询，出故障时可能很久或取不到：
 * 那之前先画事件自己的变化（随详情给，只读库），写明变更还没取到
 */
import { useState, type ReactNode } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { IncidentChain } from "@/api/aiops";
import type { ChangeItem } from "@/api/changes";
import { useI18n } from "@/i18n/context";
import { beforeStartText } from "@/lib/incident/round";
import type { IncidentTimelineItem } from "@/types/incident-view";
import { fill } from "@/lib/format/template";
import { shortDateTime, windowText } from "@/lib/format/time";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { paths } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";
import { Fold } from "./Fold";
import { MomentLine } from "./MomentLine";
import type { IncidentMoment } from "@/lib/incident/page";
import { singleRow } from "@/ui/resources/change-text";
import { ChangeRow } from "@/ui/resources/ChangeRow";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { TimelineEvent } from "./TimelineEvent";

interface Props {
  query: UseQueryResult<IncidentChain>;
  /** 事件自己的变化（早的在前） */
  own: IncidentTimelineItem[];
  moments: IncidentMoment[] | undefined;
  planned: boolean;
  now: Date;
  /** 恢复之后的规则等几句，列在最下面 */
  children?: ReactNode;
}

export function TimelineFold({ query, own, moments, planned, now, children }: Props) {
  const { t } = useI18n();
  const w = t.ui.incidentPage.timeline;
  const c = t.ui.incidents.chain;
  const phrase = usePhraseText();
  const [showOthers, setShowOthers] = useState(false);
  const round = query.data?.round != null;
  // 早于开始的写出早多久；入口事件路径上的组件：后端写了为什么有关。都放在这一行下面
  const change = (ch: ChangeItem, inTimeline: boolean) => (
    <div className="if-change" key={ch.id}>
      <ChangeRow row={singleRow(ch)} now={now} showEntity inTimeline={inTimeline} />
      {ch.beforeStartSeconds !== undefined && <p className="sm mut">{beforeStartText(ch.beforeStartSeconds, round, c, t.ui.incidents.duration)}</p>}
      {ch.related && <p className="sm mut">{fill(c.relatedBecause, { why: phrase(ch.related) })}</p>}
    </div>
  );
  const event = (e: IncidentTimelineItem) => <TimelineEvent x={e} planned={planned} now={now} />;
  if (query.data === undefined && own.length > 0) {
    return (
      <Fold title={t.ui.glance.folds.timeline} aside={<span>{t.ui.glance.folds.timelineAside}</span>}>
        <div className="card-bd"><MomentLine moments={moments} planned={planned} now={now} /></div>
        <ol className="tl wide if-tl">
          {own.map((e, i) => (
            <li key={`${e.at}-${i}`}>
              <time>{shortDateTime(e.at, now)}</time>
              {event(e)}
            </li>
          ))}
        </ol>
        <div className="if-tl-ft">
          {query.isError ? (
            <p>
              {w.changesFailed} <button type="button" className="ed-link" onClick={() => void query.refetch()}>{t.ui.common.retry}</button>
            </p>
          ) : (
            <p className="mut2">{w.changesLoading}</p>
          )}
        </div>
      {children}
      </Fold>
    );
  }
  return (
    <Fold title={t.ui.glance.folds.timeline} aside={<span>{t.ui.glance.folds.timelineAside}</span>}>
        <div className="card-bd"><MomentLine moments={moments} planned={planned} now={now} /></div>
      <QueryBlock query={query}>
        {(x) => (
          <>
            <ol className="tl wide if-tl">
              {x.timeline.map((e, i) => (
                <li key={`${e.at}-${i}`}>
                  <time>{shortDateTime(e.at, now)}</time>
                  {e.event && event(e.event as IncidentTimelineItem)}
                  {e.change && (
                    <>
                      <i className="dot acc" />
                      {change(e.change, true)}
                    </>
                  )}
                </li>
              ))}
            </ol>
            <div className="if-tl-ft">
              {/* 一条变更都没有时，后端的结论里已经说了 */}
              {x.changes.length === 0 && x.otherChanges.length > 0 && <p>{w.noChange}</p>}
              {x.changeSummary.map((p, i) => <p key={i}>{phrase(p)}</p>)}
              {/* 与这起事件的对象无关的（后端分好）默认收着 */}
              {x.otherChanges.length > 0 && (
                <button type="button" className="ed-link" aria-expanded={showOthers} onClick={() => setShowOthers((v) => !v)}>
                  {showOthers ? c.otherChangesHide : fill(c.otherChangesShow, { n: x.otherChanges.length })}
                </button>
              )}
              {showOthers && x.otherChanges.map((ch) => change(ch, false))}
              <p className="mut2">
                {fill(c.changesAside, { before: windowText(x.changesBeforeSeconds, t.ui.insight.span) })} ·{" "}
                <UiLink className="ed-link" href={paths.changes({ from: x.window.from, to: x.window.to })}>{w.window}</UiLink>
              </p>
            </div>
          </>
        )}
      </QueryBlock>
    {children}
      </Fold>
  );
}
