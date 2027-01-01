/**
 * 应用只送来一部分链路时的说法：标签上写百分之几，悬停说请求数是乘回去的还是收到的。比例由后端给。
 */
import { fill } from "@/lib/format/template";

export interface Sampling {
  percent: number;
  scaled: boolean;
}

interface SamplingTexts {
  tag: string;
  scaled: string;
  received: string;
}

/** 全送的为空串 */
export function samplingText(s: Sampling | null | undefined, texts: SamplingTexts, part: "tag" | "detail"): string {
  if (!s) return "";
  const template = part === "tag" ? texts.tag : s.scaled ? texts.scaled : texts.received;
  return fill(template, { pct: s.percent });
}
