/**
 * 方案执行前缺的几项（自动执行要齐的几项）：码与哪几项缺由后端给，这里只按码取说法、连成一串。
 */
import type { ActionPlan } from "@/api/plans";
import type { PlanNeedGap } from "@/types/incident-view";
import { fill } from "@/lib/format/template";

export interface PlanGapsCopy {
  /** 每一种缺项的说法（规格生成的枚举，少键编译不过） */
  need: Record<PlanNeedGap["need"], string>;
  /** {need} */
  unverified: string;
  sep: string;
  /** {list} */
  proposed: string;
  /** {list} */
  approved: string;
  /** {list} */
  held: string;
}

/** 缺的几项写成一串；核对不了的另标；没见过的码原样显示 */
export function gapsList(gaps: PlanNeedGap[], c: PlanGapsCopy): string {
  return gaps
    .map((g) => {
      const need = c.need[g.need] ?? g.need;
      return g.unverified ? fill(c.unverified, { need }) : need;
    })
    .join(c.sep);
}

/** 方案卡上那一句：后端给了现在缺的（只有待批准的有）写现在缺的；否则批准时记下了缺项的写批准时缺的；都齐或没记时为空串 */
export function planGapsNote(p: Pick<ActionPlan, "gaps" | "approvalGaps">, c: PlanGapsCopy): string {
  if (p.gaps.length > 0) return fill(c.proposed, { list: gapsList(p.gaps, c) });
  if (p.approvalGaps && p.approvalGaps.length > 0) return fill(c.approved, { list: gapsList(p.approvalGaps, c) });
  return "";
}

/** 时间线里方案那一条带的缺项：批准那一条写「批准时缺」，没有自动执行那一条写「缺」；没有时为空串 */
export function timelineGapsText(kind: string, gaps: PlanNeedGap[] | undefined, c: PlanGapsCopy): string {
  if (!gaps || gaps.length === 0) return "";
  return fill(kind === "plan_auto_held" ? c.held : c.approved, { list: gapsList(gaps, c) });
}
