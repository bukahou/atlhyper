/** 日志页左侧分布里的一行：名字、占多少、几条；给了 onClick 的点一下就按它筛 */
import type { ReactNode } from "react";
import { grouped } from "@/lib/format/number";
import type { Tone } from "@/types/tone";
import { Meter } from "@/ui/primitives/basic";

export function Facet({ label, count, max, tone = "", on, onClick }: { label: ReactNode; count: number | null; max: number; tone?: Tone; on?: boolean; onClick?: () => void }) {
  const body = (
    <>
      <span>{label}</span>
      <Meter value={max > 0 ? ((count ?? 0) / max) * 100 : 0} tone={tone} />
      <em>{count === null ? "" : grouped(count)}</em>
    </>
  );
  return onClick ? (
    <button type="button" className={`dep facet${on ? " on" : ""}`} onClick={onClick} aria-pressed={on}>
      {body}
    </button>
  ) : (
    <div className="dep facet">{body}</div>
  );
}
