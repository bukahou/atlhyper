"use client";

/**
 * 「AtlHyper 能做到哪一步」：四档，现在的那档标「现在」。能改的人点别的档弹确认（说清会发生什么）；
 * 点「自己动手」先编辑白名单（至少一条才成立，后端校验）。档位怎么推出来、改了会动什么，都由后端定。
 */
import type { AIAutonomy } from "@/api/ai-autonomy";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { shortDateTime, spanText } from "@/ui/format/time";
import { Tag } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";

export const LEVELS = [0, 1, 2, 3] as const;
export type Level = (typeof LEVELS)[number];

export function AutonomyCard({ autonomy, canWrite, onPick }: { autonomy: AIAutonomy; canWrite: boolean; onPick: (level: Level) => void }) {
  const { t } = useI18n();
  const s = t.ui.ai.autonomy;
  // 自动调查的档位才有：复发时多久内不重查、24 小时内最多几次（数由后端给）
  const recurrence =
    autonomy.level > 0
      ? fill(s.recurrence, { after: spanText(autonomy.limits.reinvestigateAfterSeconds, t.ui.notify.duration), n: autonomy.limits.autoInvestigationsPerDay })
      : "";
  return (
    <Card title={s.title} aside={<span>{s.aside}</span>}>
      <div className="lvls">
        {LEVELS.map((l) => {
          const on = autonomy.level === l;
          return (
            <button key={l} type="button" className={`lvl${on ? " on" : ""}`} disabled={!canWrite || on} onClick={() => onPick(l)} aria-pressed={on}>
              <b>
                {s.names[l]}
                {on && <Tag tone="acc">{s.now}</Tag>}
              </b>
              {fill(s.descs[l], { watch: autonomy.limits.watchMinutes })}
            </button>
          );
        })}
      </div>
      {(autonomy.triggerMode === "schedule" && autonomy.level > 0) || recurrence || autonomy.updatedAt ? (
        <div className="lvl-note sm mut">
          {autonomy.triggerMode === "schedule" && autonomy.level > 0 && <span>{s.schedule}</span>}
          {recurrence && <span>{recurrence}</span>}
          {autonomy.updatedAt && <span>{fill(s.updated, { who: autonomy.updatedBy, time: shortDateTime(autonomy.updatedAt, new Date()) })}</span>}
        </div>
      ) : null}
    </Card>
  );
}
