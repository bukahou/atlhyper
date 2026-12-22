"use client";

/** 事件列表的表尾：已加载几起、共几起，没列完时可以再加载 */
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Btn } from "@/ui/primitives/basic";

export function IncidentListFooter({ shown, total, page, busy, onMore }: { shown: number; total: number; page: number; busy: boolean; onMore: () => void }) {
  const { t } = useI18n();
  const s = t.ui.incidents.table;
  return (
    <div className="card-ft">
      <span>{fill(s.loaded, { n: shown, total })}</span>
      {shown < total && (
        <Btn small onClick={onMore} disabled={busy}>
          {fill(s.more, { n: Math.min(page, total - shown) })}
        </Btn>
      )}
    </div>
  );
}
