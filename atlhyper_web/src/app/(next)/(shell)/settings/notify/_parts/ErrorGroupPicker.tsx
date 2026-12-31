"use client";

/**
 * 告警条件「看哪一种错误」：从最近 24 小时出过的错误里选（值是指纹）。
 * 正在改的条件选的那一种最近没出现时，照样留在选项里（只显示指纹）。没取到时在下面写明，不像是一种都没有。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { errorListQuery } from "@/queries/errors";
import { LoadFailed } from "@/ui/states/LoadFailed";

const RECENT = { since: "24h" };

export function ErrorGroupPicker({ value, onChange }: { value: string; onChange: (fingerprint: string) => void }) {
  const { t } = useI18n();
  const m = t.ui.notify.cond.modal;
  const { clusterId } = useCurrentCluster();
  const list = useQuery(errorListQuery(clusterId, RECENT, {}));
  const items = list.data?.items ?? [];
  const known = items.some((x) => x.fingerprint === value);
  return (
    <>
      <select className="input mono" value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">{list.isLoading ? m.errorLoading : m.errorPick}</option>
        {value && !known && <option value={value}>{value}</option>}
        {items.map((x) => (
          <option key={x.fingerprint} value={x.fingerprint}>
            {[x.service, x.type || m.errorNoType, x.operation].join(" · ")}
          </option>
        ))}
      </select>
      {list.isError && !list.data && <LoadFailed query={list} line what={t.ui.states.notFetched.errors} />}
    </>
  );
}
