"use client";

/**
 * 计划内开的事件，页顶一条：为什么算计划内、到什么时候还没恢复就转成正常故障；已经转过的写什么时候转的、为什么。
 * 还按计划内算时用醒目的底色（与列表上方那条一样），转过的不用。不是计划内开的不出。原因是维护时段、看的人能管通知设置时（后端才给编号），右边有按钮去看那一条。
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { expectedNotice } from "@/lib/incident/expected";
import { shortDateTime } from "@/lib/format/time";
import { paths } from "@/lib/paths";
import { isPlanned } from "@/lib/incident/format";
import { Btn } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";

export function ExpectedBar({ detail, now }: { detail: IncidentDetail; now: Date }) {
  const { t } = useI18n();
  const notice = expectedNotice(detail, t.ui.expected, (iso) => shortDateTime(iso, now), now);
  if (!notice) return null;
  const windowId = detail.expected?.windowId;
  return (
    <div className={`owner-bar c12${isPlanned(detail) ? " planned" : ""}`}>
      <Icon name="clock" />
      <span className="grow">
        {notice.text}
        <small className="mut2" style={{ display: "block" }}>{notice.rule}</small>
      </span>
      {windowId != null && <Btn small href={paths.maintenanceWindow(windowId)}>{t.ui.expected.viewWindow}</Btn>}
    </div>
  );
}
