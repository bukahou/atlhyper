"use client";

/** 事件列表的表尾：已加载几起、共几起，没列完时可以再加载；只看反复出现的时一行是一个对象，写几个对象与怎么算的 */
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { Btn } from "@/ui/primitives/basic";

export function IncidentListFooter({ objects, shown, total, page, busy, onMore }: { objects?: string; shown: number; total: number; page: number; busy: boolean; onMore: () => void }) {
  const { t } = useI18n();
  const s = t.ui.incidents.table;
  return (
    <div className="card-ft">
      <span>{objects ? `${fill(t.ui.incidentList.objects, { n: total })} · ${objects}` : fill(s.loaded, { n: shown, total })}</span>
      {shown < total && (
        <Btn small onClick={onMore} disabled={busy}>
          {fill(s.more, { n: Math.min(page, total - shown) })}
        </Btn>
      )}
    </div>
  );
}
