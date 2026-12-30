/** 「怎么传开的」的一处是哪个服务：认得出的给图标与颜色，不是服务、认不出的为 null */
import type { SpreadRow } from "@/lib/incident/spread";
import type { ShownIdentity } from "@/ui/identity/directory";
import { useIdentity } from "@/ui/identity/useIdentity";

export function useSpreadIdentity(): (row: SpreadRow) => ShownIdentity | null {
  const of = useIdentity();
  return (row) => {
    const shown = row.service ? of(row.service) : null;
    return shown?.known ? shown : null;
  };
}
