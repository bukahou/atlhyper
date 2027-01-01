"use client";

/** 筛选：全部、还没好、没查清、反复出现（数的是几个对象）、计划内并排；已结束、没人认领、等复盘在「更多」里 */
import type { IncidentCounts } from "@/api/incident-list";
import { useI18n } from "@/i18n/context";
import type { IncidentFilter } from "@/queries/aiops";
import { fill } from "@/lib/format/template";

/** 「计划内」与几种筛选并排选，另走一个查询 */
export const PLANNED = "planned";
export type ListFilter = IncidentFilter | typeof PLANNED;

const MAIN: ListFilter[] = ["all", "active", "unclear", "repeated", PLANNED];
const MORE: ListFilter[] = ["resolved", "unowned", "postmortem"];

export function IncidentFilters({ value, counts, repeatedRule, onPick }: { value: ListFilter; counts: IncidentCounts | undefined; /** 「反复出现」怎么算 */ repeatedRule: string; onPick: (f: ListFilter) => void }) {
  const { t } = useI18n();
  const c = t.ui.incidentList;
  const count: Record<ListFilter, number | undefined> = {
    all: counts?.all, active: counts?.active, unclear: counts?.unclear, repeated: counts?.repeated, planned: counts?.expected, resolved: counts?.resolved, unowned: counts?.unowned, postmortem: counts?.postmortemPending,
  };
  const inMore = MORE.includes(value);
  return (
    <div className="chips c12" role="group" aria-label={t.ui.states.statusLabel}>
      {MAIN.map((f) => (
        <button key={f} type="button" className={`chip${value === f ? " on" : ""}`} aria-pressed={value === f} title={f === "repeated" ? repeatedRule : undefined} onClick={() => onPick(f)}>
          {c.filters[f]}
          {f !== "all" && count[f] !== undefined && <b>{f === "repeated" ? fill(c.objects, { n: count[f] }) : count[f]}</b>}
        </button>
      ))}
      <select className={`chip${inMore ? " on" : ""}`} value={inMore ? value : ""} aria-label={c.filters.more} onChange={(e) => onPick((e.target.value || "all") as ListFilter)}>
        <option value="">{c.filters.more}</option>
        {MORE.map((f) => <option key={f} value={f}>{`${c.filters[f]}${count[f] === undefined ? "" : ` ${count[f]}`}`}</option>)}
      </select>
    </div>
  );
}
