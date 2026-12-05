/**
 * 一条变更 → 抽屉里的两行字（粗体那行 + 补充）。只做文案映射与拼接，判断都在后端。
 */
import type { ChangeItem } from "@/api/changes";
import type { resourcesZh } from "@/i18n/locales/ui-resources-zh";
import { fill } from "@/ui/format/template";

type Text = typeof resourcesZh;

/** 秒数 → 「45 秒 / 3 分钟 / 2 小时」 */
export function durationText(sec: number | null | undefined, s: Pick<Text, "durationS" | "durationM" | "durationH" | "none">): string {
  if (sec === null || sec === undefined) return s.none;
  if (sec < 120) return fill(s.durationS, { n: sec });
  if (sec < 7200) return fill(s.durationM, { n: Math.round(sec / 60) });
  return fill(s.durationH, { n: Math.round(sec / 3600) });
}

export function changeText(item: ChangeItem, s: Text): { title: string; sub: string[] } {
  const c = s.change;
  const d = item.detail;
  const sub: string[] = [];
  let title: string;
  switch (item.kind) {
    case "rollout":
      title = c.rollout;
      if (d.restarted) sub.push(c.restarted);
      for (const img of d.images ?? []) sub.push(fill(c.image, { container: img.container, from: img.from, to: img.to }));
      if (d.resourcesChanged) sub.push(c.resources);
      if (d.envCount) sub.push(fill(c.env, { from: d.envCount.from, to: d.envCount.to }));
      if (d.envChanged) sub.push(c.envChanged);
      // 后端没认出改了什么（包括更早记下的发布）：写明镜像没变，不留空
      if (sub.length === 0) sub.push(c.otherSettings);
      break;
    case "scale": {
      const tpl = d.scaledBy === "hpa" ? c.scaleHpa : d.scaledBy === "manual" ? c.scaleManual : c.scale;
      title = d.replicas ? fill(tpl, { from: d.replicas.from, to: d.replicas.to }) : c.rollout;
      // 归 HPA 管、却是手动调的：会被 HPA 改回
      if (d.scaledBy === "manual" && d.hpa) sub.push(fill(c.hpaReverts, { hpa: d.hpa }));
      break;
    }
    case "job_finished":
      title = c.job_finished;
      if (d.result) sub.push(`${c.jobResult[d.result] ?? d.result} · ${durationText(d.durationSeconds, s)}`);
      break;
    case "cronjob_started":
      title = fill(c.cronjob_started, { job: d.job ?? "" });
      break;
    case "command":
      title = fill(c.command, { action: (d.action && c.commandAction[d.action]) || d.action || "" });
      if (d.status) sub.push(c.commandStatus[d.status] ?? d.status);
      break;
    case "plan_executed":
    case "plan_rolled_back":
      title = fill(c[item.kind], { change: (d.change && c.planChange[d.change]) || d.change || "" });
      break;
    default:
      title = c[item.kind];
  }
  if (item.actor) sub.push(fill(s.drawer.by, { actor: item.actor }));
  return { title, sub };
}
