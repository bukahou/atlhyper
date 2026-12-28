"use client";

/** 有几个人在等批准（侧栏的设置、设置导航的成员那一项）。没有人在等、管不了成员的不显示；没取到写问号，不当成没有 */
import { useQuery } from "@tanstack/react-query";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { admissionsQuery } from "@/queries/admissions";
import { fill } from "@/ui/format/template";

export function WaitingBadge() {
  const { t } = useI18n();
  const s = t.ui.shell;
  const can = useCan();
  const { data, isError } = useQuery(admissionsQuery(can("user.manage")));
  if (!data) return isError ? <em className="mut2" title={s.waitingUnknown} aria-label={s.waitingUnknown}>?</em> : null;
  const n = data.waiting.length;
  if (n === 0) return null;
  const text = fill(s.waitingApplicants, { n });
  return <em className="wait" title={text} aria-label={text}>{n}</em>;
}
