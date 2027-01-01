"use client";

/** 静默与维护时段两栏顶上各一条：这一栏是什么、什么时候该用另一栏（按钮直接过去），一眼选对 */
import { useI18n } from "@/i18n/context";
import { Btn } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { paths } from "@/lib/paths";

export function QuietChoice({ here }: { here: "silence" | "window" }) {
  const { t } = useI18n();
  const c = t.ui.maintenance.choose[here];
  return (
    <div className="mw-choice">
      <Icon name={here === "window" ? "clock" : "bell"} />
      <p>
        <b>{c.lead}</b>
        {t.ui.join.sentence}
        {c.rest}
      </p>
      <span className="mw-other">
        {c.other}
        <Btn small href={paths.notify(here === "window" ? "silence" : "maintenance")}>{c.go}</Btn>
      </span>
    </div>
  );
}
