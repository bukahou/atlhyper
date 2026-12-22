"use client";

/** 最上面那条：现在在不在维护时段里。在的写哪几条、几点结束、还剩多久；不在的写下一次是哪条、什么时候 */
import type { MaintenanceWindow } from "@/api/maintenance";
import { useI18n } from "@/i18n/context";
import { nowText, type Viewer } from "@/lib/maintenance/window-text";
import { Icon } from "@/ui/primitives/icons";

export function NowBar({ windows, viewer }: { windows: MaintenanceWindow[]; viewer: Viewer }) {
  const { t } = useI18n();
  const x = nowText(windows, t.ui.maintenance, t.ui.incidents.duration, viewer);
  return (
    <section className={`mw-now${x.active ? " on" : ""}`} aria-live="polite">
      {x.active ? <i className="pulse" /> : <Icon name="clock" />}
      <div>
        <b>{x.title}</b>
        {x.lines.map((line) => <p key={line}>{line}</p>)}
      </div>
    </section>
  );
}
