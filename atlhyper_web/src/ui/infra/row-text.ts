/** 一台机器有没有事，写成几句：没有声音的只说这一样，其余按状态、硬件、网卡、脚本、容器。算不算事由后端判，这里只填模板 */
import type { components } from "@/types/api.gen";
import type { Translations } from "@/types/i18n";
import { containersSummary } from "@/ui/machines/container-text";
import { scriptsSummary } from "@/ui/machines/script-text";
import { machineState, type MachineStateText } from "@/ui/machines/state-text";
import { hardwarePart, hardwareSymptom } from "./hardware-text";
import { nicTag } from "./nic-text";

export type MachineRow = components["schemas"]["MachineRow"];

const bad = (tone: string): tone is "warn" | "crit" => tone === "warn" || tone === "crit";

export function rowTroubles(r: MachineRow, now: Date, t: Translations): MachineStateText[] {
  if (r.outside && r.state !== "ok") return [machineState(r, now, t)];
  const s = t.ui.infra;
  const about = (what: string, said: MachineStateText | null) => (said && bad(said.tone) ? [{ tone: said.tone, text: what + t.ui.join.colon + said.text }] : []);
  const nic = r.nic ? nicTag(r.nic, s.nic) : null;
  return [
    ...(bad(r.status.tone) ? [{ tone: r.status.tone, text: s.nodes.status[r.status.code] ?? r.status.code }] : []),
    ...r.issues.flatMap((x) => about(hardwarePart(x, s.hardware), { tone: x.status === "crit" ? "crit" : "warn", text: hardwareSymptom(x, s.hardware) })),
    ...about(s.nodes.cols.nic, nic && { tone: nic.warn ? "warn" : "", text: nic.text }),
    ...about(t.ui.machines.scripts.title, scriptsSummary(r, t)),
    ...about(t.ui.machines.containers.title, r.docker === "" ? null : containersSummary({ ...r, docker: r.docker }, t)),
  ];
}

/** 没有事时那一格写什么：在看着、正常；没有读数的照实说 */
export const rowCalm = (r: MachineRow, t: Translations) => t.ui.infra.nodes.status[r.status.code === "unknown" ? "unknown" : "ok"];
