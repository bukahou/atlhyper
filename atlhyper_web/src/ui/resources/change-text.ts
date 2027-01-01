/**
 * 一条变更 → 改了什么、补充、来源的字。只做文案映射与拼接，判断都在后端。
 */
import type { ChangeItem, ChangeRow } from "@/api/changes";
import type { resourcesZh } from "@/i18n/locales/ui-resources-zh";
import { fill } from "@/lib/format/template";

type Text = typeof resourcesZh;

/** 秒数 → 「45 秒 / 3 分钟 / 2 小时」 */
export function durationText(sec: number | null | undefined, s: Pick<Text, "durationS" | "durationM" | "durationH" | "none">): string {
  if (sec === null || sec === undefined) return s.none;
  if (sec < 120) return fill(s.durationS, { n: sec });
  if (sec < 7200) return fill(s.durationM, { n: Math.round(sec / 60) });
  return fill(s.durationH, { n: Math.round(sec / 3600) });
}

/** 指令、方案、设置的修改本身就是 AtlHyper 做的：不另写来源，操作人照「某人操作」写 */
const SELF_EVIDENT_ORIGIN = new Set<ChangeItem["kind"]>(["command", "plan_executed", "plan_rolled_back", "setting_changed"]);

/** 来源那一行（后端判好来源与依据，这里只拼文案）；没有时、或后端说不写（none：认不出谁起的作业）时为空串 */
export function originText(item: ChangeItem, s: Text): string {
  if (SELF_EVIDENT_ORIGIN.has(item.kind) || !item.origin || item.origin === "none") return "";
  const c = s.change;
  const d = item.detail;
  let text = c.origin[item.origin] ?? item.origin;
  if (item.origin === "argocd" && d.argoApp) {
    if (d.argoAutomated === true) text = fill(c.argoAuto, { app: d.argoApp });
    else if (d.argoAutomated === false) text = fill(c.argoManual, { app: d.argoApp });
    if (d.argoRevision) text = fill(c.argoRevision, { sync: text, revision: d.argoRevision });
  } else if (d.client) {
    text = fill(c.originClient, { origin: text, client: d.client });
  } else if (d.clients?.length) {
    text = fill(c.originClients, { origin: text, clients: d.clients.join(c.listSeparator) });
  }
  if (item.actor) text = fill(c.originBy, { origin: text, actor: item.actor });
  return fill(c.originLabel, { origin: text });
}

interface ChangeParts {
  title: string;
  /** 换了哪个镜像（完整地址） */
  images: string[];
  /** 其中主容器的：一行里只写这几个，sidecar 的在 notes 里写了是哪几个，地址点开看 */
  mainImages: string[];
  /** 其余的补充 */
  notes: string[];
  /** notes 里「改到了哪几个 sidecar」那一句；没有时为空串 */
  sidecarNote: string;
  /** 来源那一行；没有时为空串 */
  origin: string;
}

/** 全部写开：标题 + 每一条补充（镜像在前、来源在最后） */
export function changeText(item: ChangeItem, s: Text): { title: string; sub: string[] } {
  const p = changeParts(item, s);
  return { title: p.title, sub: [...p.images, ...p.notes, p.origin].filter(Boolean) };
}

/** 一行里写的：对象、改了什么（换到哪一版）、补充、来源的简称。换版的同时还改了环境变量、启动命令这些的，只写几处，点开看是什么 */
export function changeLine(row: ChangeRow, s: Text): { entity: string; title: string; notes: string; origin: string } {
  const c = s.change;
  const item = row.items[0];
  const origin = item.origin === "none" ? "" : (c.origin[item.origin] ?? "");
  const versioned = (v: { from: string; to: string }) => (v.from ? fill(c.rolloutVersion, v) : fill(c.rolloutTo, v));
  const inSidecar = (container: string) => fill(c.rolloutSidecar, { container });
  if (row.release) {
    const { app, version, container, components } = row.release;
    return { entity: app, title: versioned(version), notes: [components.join(c.listSeparator), container && inSidecar(container)].filter(Boolean).join(" · "), origin };
  }
  const p = changeParts(item, s);
  // 换的不是主容器时写明是哪个容器；这一句已经说了改到哪个 sidecar，不算进「还改了几处」
  const side = item.version ? undefined : item.sidecarVersion;
  const version = item.version ?? side;
  const others = side ? p.notes.filter((n) => n !== p.sidecarNote) : p.notes;
  return {
    entity: changeEntityLabel(item),
    title: version ? versioned(version) : p.title,
    notes: version ? [side && inSidecar(side.container), others.length > 0 && fill(c.rolloutAlso, { n: others.length })].filter(Boolean).join(" · ") : [...p.mainImages, ...p.notes].join(" · "),
    origin: item.actor && SELF_EVIDENT_ORIGIN.has(item.kind) ? fill(s.drawer.by, { actor: item.actor }) : origin,
  };
}

/** 对象那一段：命名空间/名字；不分对象的设置（AI 档位等）标题里已经说了是哪一类，不写 */
export function changeEntityLabel(item: ChangeItem): string {
  if (item.entity.kind === "setting") return "";
  return item.entity.namespace ? `${item.entity.namespace}/${item.entity.name}` : item.entity.name;
}

/** 单独的一条（故障链、发布前后）→ 列表的一行 */
export const singleRow = (item: ChangeItem): ChangeRow => ({ id: item.id, at: item.at, items: [item] });

function changeParts(item: ChangeItem, s: Text): ChangeParts {
  const c = s.change;
  const d = item.detail;
  const images: string[] = [];
  const mainImages: string[] = [];
  let sidecarNote = "";
  const sub: string[] = [];
  let title: string;
  switch (item.kind) {
    case "rollout":
      title = c.rollout;
      if (d.restarted) sub.push(c.restarted);
      for (const img of d.images ?? []) {
        const text = fill(c.image, { container: img.container, from: img.from, to: img.to });
        images.push(text);
        if (!d.sidecars?.includes(img.container)) mainImages.push(text);
      }
      if (d.resourcesChanged) sub.push(c.resources);
      if (d.envCount) sub.push(fill(c.env, { from: d.envCount.from, to: d.envCount.to }));
      if (d.envChanged) sub.push(c.envChanged);
      for (const p of d.parts ?? []) sub.push(c.part[p] ?? p);
      if (d.sidecars?.length) {
        sidecarNote = fill(c.sidecars, { names: [...new Set(d.sidecars)].sort().join(c.listSeparator) });
        sub.push(sidecarNote);
      }
      // 后端没认出改了什么（包括更早记下的发布）：写明镜像没变，不留空
      if (sub.length === 0 && images.length === 0) sub.push(c.otherSettings);
      break;
    case "scale": {
      // HPA 调的写在标题里；其余是谁做的在来源那一行
      const tpl = d.scaledBy === "hpa" ? c.scaleHpa : c.scale;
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
    case "node_rebooted":
      title = c.node_rebooted;
      if (d.kernel) sub.push(fill(c.kernelChanged, { from: d.kernel.from, to: d.kernel.to }));
      else if (d.kernelVersion) sub.push(fill(c.kernelSame, { version: d.kernelVersion }));
      break;
    case "node_nic_down": {
      title = c.node_nic_down;
      const tpl = d.loose ? c.nicDropLoose : d.spanSeconds ? c.nicDropsSpan : c.nicDrops;
      sub.push(fill(tpl, { nic: d.nic ?? "", times: d.times ?? 0, span: durationText(d.spanSeconds, s) }));
      if (d.down) sub.push(c.nicStillDown);
      break;
    }
    case "command":
      title = fill(c.command, { action: (d.action && c.commandAction[d.action]) || d.action || "" });
      if (d.status) sub.push(c.commandStatus[d.status] ?? d.status);
      break;
    case "setting_changed":
      title = fill(c.setting_changed, { op: (d.op && c.settingOp[d.op]) || d.op || "", setting: (d.setting && c.setting[d.setting]) || d.setting || "" });
      if (d.conditionName) sub.push(fill(c.conditionName, { name: d.conditionName }));
      for (const f of d.fields ?? []) {
        sub.push(f.from === null ? fill(c.settingFieldNew, { key: f.key, to: f.to }) : fill(c.settingField, { key: f.key, from: f.from, to: f.to }));
      }
      break;
    case "pod_image_changed": {
      // 改了 / 换回了模板写的 / 只知道与模板不一致（from 为空）：都由后端判好
      const container = d.container ?? "";
      if (!d.from) {
        title = c.podImageMismatch;
        sub.push(fill(c.podImageNow, { container, to: d.to ?? "" }));
      } else {
        title = d.restored ? c.podImageRestored : c.pod_image_changed;
        sub.push(fill(c.image, { container, from: d.from, to: d.to ?? "" }));
      }
      if (d.template && !d.restored) sub.push(fill(c.podImageTemplate, { template: d.template }));
      break;
    }
    case "plan_executed":
    case "plan_rolled_back":
      title = fill(c[item.kind], { change: (d.change && c.planChange[d.change]) || d.change || "" });
      break;
    default:
      title = c[item.kind];
  }
  const origin = originText(item, s) || (item.actor ? fill(s.drawer.by, { actor: item.actor }) : "");
  return { title, images, mainImages, notes: sub, sidecarNote, origin };
}
