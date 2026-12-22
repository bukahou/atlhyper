"use client";

/**
 * 计划内开的事件，页顶一条：为什么算计划内、到什么时候还没恢复就转成正常故障；已经转过的写什么时候转的、为什么。
 * 不是计划内开的不出。
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { expectedNotice } from "@/lib/incident/expected";
import { shortDateTime } from "@/ui/format/time";
import { Icon } from "@/ui/primitives/icons";

export function ExpectedBar({ detail, now }: { detail: IncidentDetail; now: Date }) {
  const { t } = useI18n();
  const notice = expectedNotice(detail, t.ui.expected, (iso) => shortDateTime(iso, now));
  if (!notice) return null;
  return (
    <div className="owner-bar c12">
      <Icon name="clock" />
      <span className="grow">
        {notice.text}
        <small className="mut2" style={{ display: "block" }}>{notice.rule}</small>
      </span>
    </div>
  );
}
