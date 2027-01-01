"use client";

/**
 * 「AtlHyper 能做到哪一步」：四档，现在的那档标「现在」。能改的人点别的档弹确认（说清会发生什么）；
 * 点「自己动手」先编辑白名单（至少一条才成立，后端校验）。档位怎么推出来、改了会动什么，都由后端定。
 */
import type { AIAutonomy } from "@/api/ai-autonomy";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { Tag } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { Card } from "@/ui/primitives/layout";
import { AllowlistLine } from "./LimitsCard";
import { autoInvestigationText } from "./role-text";

export type Level = AIAutonomy["levels"][number]["level"];

export function AutonomyCard({ autonomy, canWrite, onPick, onEditAllowlist }: { autonomy: AIAutonomy; canWrite: boolean; onPick: (level: Level) => void; onEditAllowlist: () => void }) {
  const { t } = useI18n();
  const s = t.ui.ai.autonomy;
  // 自动调查的档位才有：什么时候查、复发时多久内不重查、24 小时内最多几次（数由后端给）
  const recurrence = autonomy.level > 0 ? autoInvestigationText(autonomy.limits, s, t.ui.notify.duration) : "";
  return (
    <Card title={s.title} aside={<><span>{s.aside}</span>{recurrence && <Hint>{recurrence}</Hint>}</>}>
      <div className="lvls">
        {autonomy.levels.map(({ level: l, modelUse }) => {
          const on = autonomy.level === l;
          return (
            <button key={l} type="button" className={`lvl${on ? " on" : ""}`} disabled={!canWrite || on} onClick={() => onPick(l)} aria-pressed={on}>
              <b>
                {s.names[l]}
                {on && <Tag tone="acc">{s.now}</Tag>}
              </b>
              {fill(s.descs[l], { watch: autonomy.limits.watchMinutes })}
              <span className="sm mut">{s.modelUses[modelUse]}</span>
            </button>
          );
        })}
      </div>
      <AllowlistLine autonomy={autonomy} canWrite={canWrite} onEdit={onEditAllowlist} />
      {(autonomy.triggerMode === "schedule" && autonomy.level > 0) || autonomy.updatedAt ? (
        <div className="lvl-note sm mut">
          {autonomy.triggerMode === "schedule" && autonomy.level > 0 && <span>{s.schedule}</span>}
          {autonomy.updatedAt && <span>{fill(s.updated, { who: autonomy.updatedBy, time: shortDateTime(autonomy.updatedAt, new Date()) })}</span>}
        </div>
      ) : null}
    </Card>
  );
}
