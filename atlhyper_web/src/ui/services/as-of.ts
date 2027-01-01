import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";

/** 「数据截至 12-23 14:32」：终点由后端给（数据的时刻，不是请求的时刻）；旧版主控没给时为空串，不写 */
export function asOfText(window: { to: string } | undefined, template: string, now: Date): string {
  const time = shortDateTime(window?.to, now);
  return time === "" ? "" : fill(template, { time });
}
