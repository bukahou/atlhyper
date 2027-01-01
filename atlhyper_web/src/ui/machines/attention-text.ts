/** 一台有数据的机器上现在要看的几样，写成一句：失败了的、该跑没跑的脚本，停了的容器。都由后端判；有人让它不提醒的不提 */
import type { MachineDetail } from "@/api/machines";
import type { Translations } from "@/types/i18n";
import { fill } from "@/lib/format/template";

const SHOWN = 3;

export function attentionText(d: MachineDetail | undefined, t: Translations): string {
  if (!d || d.machine.state !== "ok") return "";
  const s = t.ui.machines.page.attention;
  const all = [
    ...d.scripts.filter((x) => x.state === "failed" && !x.quiet).map((x) => (x.exitCode === null ? fill(s.failed, { name: x.name }) : fill(s.failedCode, { name: x.name, code: x.exitCode }))),
    ...d.scripts.filter((x) => x.state === "late" && !x.quiet).map((x) => fill(s.late, { name: x.name })),
    ...d.containers.filter((x) => x.alerting).map((x) => fill(s.stopped, { name: x.name })),
  ];
  const rest = all.length - SHOWN;
  return [...all.slice(0, SHOWN), rest > 0 ? fill(s.more, { n: rest }) : ""].filter(Boolean).join(t.ui.join.list);
}
