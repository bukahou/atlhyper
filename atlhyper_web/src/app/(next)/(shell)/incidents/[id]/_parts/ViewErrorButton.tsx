"use client";

/**
 * 告警条件盯着一种错误时，事件页上去看这种错误的按钮：带着故障链的时间窗过去（与故障链同一份查询，不多发请求），
 * 较早的事件点过去看到的也是出事的那一段；时间窗还没取到时不带，按顶栏的范围看。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { incidentChainQuery } from "@/queries/aiops";
import { Btn } from "@/ui/primitives/basic";
import { paths } from "@/lib/paths";

export function ViewErrorButton({ incidentId, fingerprint }: { incidentId: string; fingerprint: string }) {
  const { t } = useI18n();
  const window = useQuery(incidentChainQuery(incidentId)).data?.window;
  return (
    <Btn small href={paths.error(fingerprint, window)}>
      {t.ui.incidents.viewError}
    </Btn>
  );
}
