/**
 * 90 天、1 年的历史（节点、机器、服务）的英文文案。形状与 ui-history-zh.ts 相同。
 */
import type { historyZh } from "./ui-history-zh";

export const historyEn: typeof historyZh = {
  machine: { day: "Each point is one day: the line is the average, the faint band runs from that day’s lowest to its highest.", hour: "Each point is one hour: the line is the average, the faint band runs from that hour’s lowest to its highest." },
  service: { day: "Each point is one day: the faint band on requests runs from that day’s quietest hour to its busiest; the top of the band on latency is that day’s slowest hour.", hour: "Each point is one hour." },
  since: "Data starts at {time}; nothing was stored before that.",
  near: "That is less than the range you chose, so the charts show the last {span}.",
  none: "Nothing was stored for this range.",
  cell: "{span} from {from}",
  partial: "Only {n} h have data",
  latest: { day: "Average, latest day", hour: "Average, latest hour" },
  average: "Average",
  lowHigh: "Lowest {lo}, highest {hi}",
  between: "{lo} – {hi}",
  titles: { disk: "Disk I/O · {device}", mount: "Disk space · {mount}", load: "Load", requests: "Requests per hour" },
  size: "{size} in total",
  requests: "{n} in total",
  overall: "Whole range",
  perHour: "{n} per hour on average",
  fewestMost: "Quietest hour {fewest}, busiest {most}",
  slowest: "Slowest hour {time}: {ms}",
  noRequests: "No requests in this range.",
  weekOnly: {
    programs: "Who uses it is kept for 7 days only: this is the last 7 days",
    programsGone: "Kept for 7 days only; nothing is left for this range.",
    overview: "Endpoints and calls are kept for 7 days only: the sections below show the last 7 days.",
    operations: "Endpoints and calls are kept for 7 days only: this shows the last 7 days.",
    runtime: "Runtime data is kept for 7 days only: this shows the last 7 days.",
    from: "Endpoints and calls are kept for 7 days only: data starts at {time}.",
  },
};
