/** 一处要注意的硬件写成话；判定在后端 */
import type { components } from "@/types/api.gen";
import type { UiTranslations } from "@/types/i18n-ui";
import { fill } from "@/lib/format/template";

type HardwareIssue = components["schemas"]["HardwareIssue"];
type HardwareCopy = UiTranslations["infra"]["hardware"];

export const hardwarePart = (x: HardwareIssue, s: HardwareCopy): string => s.parts[x.part] ?? x.part;

export function hardwareSymptom(x: HardwareIssue, s: HardwareCopy): string {
  const key = x.part === "fan" && x.value !== null ? "fan_rpm" : x.part;
  const what = fill(s.symptoms[key] ?? "", { value: x.value ?? "", device: x.device ? fill(s.device, { device: x.device }) : "" });
  return x.aboveOthers === null ? what : what + fill(s.aboveOthers, { n: x.aboveOthers });
}
