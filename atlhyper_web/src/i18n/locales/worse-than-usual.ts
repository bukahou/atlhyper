/**
 * 「持续变差」的说法：原因码（中文与后端 aiops.ReasonWords 逐条相同，后端测试核对），与证据里那几个数怎么写成一句
 */
import type { WorseCopy } from "@/types/i18n-incident";

export const usualReasonsZh: Record<string, string> = {
  above_usual: "比平时高很多，一直没降",
  no_requests: "一个请求都没有",
  few_requests: "只剩一小部分",
};

export const usualReasonsJa: Record<string, string> = {
  above_usual: "普段より大幅に高いまま",
  no_requests: "リクエストが 1 件も来ない",
  few_requests: "普段のごく一部だけ",
};

export const usualReasonsEn: Record<string, string> = {
  above_usual: "far above usual and not coming down",
  no_requests: "no requests at all",
  few_requests: "only a fraction of the usual",
};

export const worseZh: WorseCopy = {
  now: { ms: "P95 {v}", percent: "错误率 {v}%", per_minute: "每分钟 {v} 个请求", per_5m: "5 分钟 {v} 条错误日志" },
  sentence: "{now}；平时：{usual}；从 {since} 起一直没好",
  notYet: "从 {since} 起比平时差，还没好（最近的数还没读到）",
  high: "前 {days} 天这个时候最高 {v}",
  low: "前 {days} 天这个时候至少 {v}",
  earlier: "变差之前的几小时 {v}",
  accepted: "人认下的 {v}",
  sep: "，",
  operation: "主要是接口 {name}（占请求的 {share}%）：现在 {now}，平时 {usual}",
  operationNew: "主要是接口 {name}（占请求的 {share}%）：现在 {now}，以前没见过这个接口",
  operationSeldom: "主要是接口 {name}（占请求的 {share}%）：现在 {now}，平时很少用，之前只来过 {times} 次",
  onlyOperation: "接口 {name}（占请求的 {share}%）的 {what}",
  wholeServiceFine: "整个服务的 P95 看不出变慢",
};

export const worseJa: WorseCopy = {
  now: { ms: "P95 {v}", percent: "エラー率 {v}%", per_minute: "毎分 {v} リクエスト", per_5m: "5 分間のエラーログ {v} 件" },
  sentence: "{now}。普段：{usual}。{since} から元に戻っていません",
  notYet: "{since} から普段より悪いまま（最新の値はまだ取得できていません）",
  high: "過去 {days} 日のこの時間帯は最大 {v}",
  low: "過去 {days} 日のこの時間帯は少なくとも {v}",
  earlier: "悪化する前の数時間は {v}",
  accepted: "新しい普段として登録した {v}",
  sep: "、",
  operation: "主にエンドポイント {name}（リクエストの {share}%）：現在 {now}、普段は {usual}",
  operationNew: "主にエンドポイント {name}（リクエストの {share}%）：現在 {now}、これまで見たことのないエンドポイントです",
  operationSeldom: "主にエンドポイント {name}（リクエストの {share}%）：現在 {now}、普段はほとんど使われず、これまで {times} 回だけです",
  onlyOperation: "エンドポイント {name}（リクエストの {share}%）の {what}",
  wholeServiceFine: "サービス全体の P95 には表れていません",
};

export const worseEn: WorseCopy = {
  now: { ms: "P95 {v}", percent: "Error rate {v}%", per_minute: "{v} requests per minute", per_5m: "{v} error logs in 5 min" },
  sentence: "{now}. Usually {usual}. Not back to normal since {since}",
  notYet: "Worse than usual since {since}; no recent reading yet",
  high: "at most {v} at this time over the last {days} {days|day|days}",
  low: "at least {v} at this time over the last {days} {days|day|days}",
  earlier: "{v} in the hours before it got worse",
  accepted: "{v}, accepted as the new usual",
  sep: ", ",
  operation: "Mostly endpoint {name} ({share}% of requests): {now} now, usually {usual}",
  operationNew: "Mostly endpoint {name} ({share}% of requests): {now} now, not seen before",
  operationSeldom: "Mostly endpoint {name} ({share}% of requests): {now} now, rarely used, only {times} requests before",
  onlyOperation: "{what} on endpoint {name} ({share}% of requests)",
  wholeServiceFine: "The P95 of the whole service does not show it",
};
