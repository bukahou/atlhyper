"use client";

/**
 * 关键证据（后端按信号类型合并好）：信号名与原因、几个成员中招、首次与最近出现、命中次数。
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { evidenceTone, signalReasonText, fillTemplate } from "@/lib/incident/view-format";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { useReasonTexts } from "@/ui/incidents/reason-texts";
import { Dot, type Tone } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";

const TONE: Record<string, Tone> = { red: "crit", amber: "warn", gray: "" };

export function IncidentEvidenceCard({ detail }: { detail: IncidentDetail }) {
  const { t } = useI18n();
  const d = t.aiops.detail;
  const now = useNow(60_000);
  const reasonTexts = useReasonTexts();
  const total = detail.members.length;
  return (
    <Card title={d.evidenceTitle} className="c7">
      {detail.evidence.length === 0 ? (
        <Empty>{detail.evidenceStatus === "not_recorded" ? d.evidenceLegacy : d.evidenceNone}</Empty>
      ) : (
        detail.evidence.map((e) => {
          const reason = signalReasonText(e.signal, e.reason, reasonTexts);
          return (
            <div key={`${e.signal}-${e.reason}`} className="inc">
              <Dot tone={TONE[evidenceTone(e.signal)] ?? ""} />
              <b>
                {d.signalName[e.signal] ?? e.signal}
                {reason && <span className={reason === e.reason ? "mono" : undefined} title={e.reason}> · {reason}</span>}
              </b>
              <span>
                {fillTemplate(d.evidenceAffected, { affected: e.affectedMembers, total })} · {fillTemplate(d.evidenceFirstSeen, { time: shortDateTime(e.firstSeen, now) })} ·{" "}
                {fillTemplate(d.evidenceLastSeen, { time: shortDateTime(e.lastSeen, now) })} · × {e.hits}
              </span>
            </div>
          );
        })
      )}
    </Card>
  );
}
