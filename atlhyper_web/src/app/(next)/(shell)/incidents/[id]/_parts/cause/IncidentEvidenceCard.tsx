"use client";

/**
 * 关键证据（后端按信号类型合并好）：信号名与原因、几个成员中招、首次与最近出现、命中次数；比平时差的另写现在与平时的数，
 * K8s 事件另写最近一次的消息。
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { evidenceTone, saysNotReady, signalLabel, signalReasonText, fillTemplate } from "@/lib/incident/view-format";
import { worseOperationText, worseText } from "@/lib/incident/worse-than-usual";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { useReasonTexts } from "@/ui/incidents/reason-texts";
import type { Tone } from "@/types/tone";
import { Dot } from "@/ui/primitives/basic";
import { Empty } from "@/ui/primitives/layout";
import { Fold } from "../Fold";

const TONE: Record<string, Tone> = { red: "crit", amber: "warn", gray: "" };
/** 关键证据卡的锚点：故障链为空（Job 失败等画不成曲线的事件）时从那里跳过来 */
export const EVIDENCE_ANCHOR = "incident-evidence";
/** 原因码按语言文件写成话的信号（工作负载不可用的取值只是补上 %，不算） */
const translated = (signal: string) => signal === "container_crash" || signal === "not_ready" || signal === "k8s_event" || signal === "alert_condition";

export function IncidentEvidenceCard({ detail }: { detail: IncidentDetail }) {
  const { t } = useI18n();
  const d = t.aiops.detail;
  const now = useNow(60_000);
  const reasonTexts = useReasonTexts();
  const total = detail.members.length;
  return (
    <Fold id={EVIDENCE_ANCHOR} title={d.evidenceTitle} aside={<span>{detail.evidence.map((e) => signalLabel(e.signal, e.reason, d.signalName)).join(" · ")}</span>}>
      {detail.evidence.length === 0 ? (
        <Empty>{detail.evidenceStatus === "not_recorded" ? d.evidenceLegacy : d.evidenceNone}</Empty>
      ) : (
        detail.evidence.map((e, i) => {
          const reason = signalReasonText(e.signal, e.reason, reasonTexts);
          return (
            <div key={`${e.signal}-${e.reason}-${i}`} className="inc">
              <Dot tone={TONE[evidenceTone(e.signal)] ?? ""} />
              <b>
                {signalLabel(e.signal, e.reason, d.signalName)}
                {reason && !saysNotReady(e.signal, e.reason) && (
                  // 原因码写成了话时悬停看原值；照原值显示的（没列到的原因）用等宽
                  <span className={reason === e.reason ? "mono" : undefined} title={translated(e.signal) && reason !== e.reason ? e.reason : undefined}>
                    {" · "}
                    {reason}
                  </span>
                )}
              </b>
              <span>
                {fillTemplate(d.evidenceAffected, { affected: e.affectedMembers, total })} · {fillTemplate(d.evidenceFirstSeen, { time: shortDateTime(e.firstSeen, now) })} ·{" "}
                {fillTemplate(d.evidenceLastSeen, { time: shortDateTime(e.lastSeen, now) })} · × {e.hits}
              </span>
              {e.usual && <span>{worseText(e.usual, d.worse, t.ui.services.units, shortDateTime(e.usual.since, now))}</span>}
              {e.usual?.operation && <span>{worseOperationText(e.usual, d.worse, t.ui.services.units)}</span>}
              {/* K8s 事件按消息分行：写出最近一次的消息，长的截断、悬停看全文 */}
              {e.signal === "k8s_event" && e.detail && (
                <span className="clip mono" title={e.detail}>
                  {e.detail}
                </span>
              )}
            </div>
          );
        })
      )}
    </Fold>
  );
}
