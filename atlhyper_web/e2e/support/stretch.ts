/**
 * 把一份正常的回应拉到很多很长：名字到 K8s 允许的最长、列表上百条、数很大、报错好几屏。
 * 只改写名字、正文、计数这几类字段，别的（枚举、时刻、百分比、编号的引用）原样，改完仍符合规格。
 */

/** 对象的名字：K8s 名字最长 63 个字符 */
const LONG = "with-a-name-that-is-as-long-as-kubernetes-allows-for-one";
const longName = (v: string) => `${v}-${LONG}`.slice(0, 62) + "z";
const NAMES = new Set(["name", "service", "namespace", "workload", "pod", "nodeName", "node", "subjectName", "container", "title", "displayName", "label", "peer", "host", "domain", "operation", "rootOperation", "model"]);

const STACK_LINE = "at com.example.checkout.orders.OrderHistoryRepository.listOrderHistoryForCustomerWithAllLineItems(OrderHistoryRepository.java:";
const longText = (v: string) => [v, ...Array.from({ length: 60 }, (_, i) => `    ${STACK_LINE}${100 + i})`)].join("\n");
const TEXTS = new Set(["sampleMessage", "message", "body", "statusMessage", "stacktrace", "errorMessage"]);

/** 计数：不含百分比、毫秒、字节与时刻 */
const COUNTS = /^(count|total|totalEntries|occurrences|requests|failedCalls|restarts|calls|rps|n|error|warn|info|other|ERROR|WARN|INFO|input|output|cacheRead|topServiceCount)$/;

/** 本来就只有几条的（环境、网卡、步骤……）：不复制 */
const FEW = new Set(["environments", "nics", "nicDrops", "disks", "containers", "steps", "frames", "listed", "kpis", "suggestions", "lanes", "models", "levels", "criteria", "ownerActions", "toolCalls", "confirmed", "ruledOut", "open", "codeFixes", "proposals", "revisions", "moments", "sections", "kinds", "groups", "components", "agents", "signals", "clusters", "episodes", "facts", "routes", "series", "days", "abnormal", "ranges", "perRound", "buckets", "statusCodes", "windowOptions"]);

/** 每一条里认人的字段：复制出来的要各不相同 */
const IDS = /^(id|key|fingerprint|traceId|spanId|entityKey|name|nodeName|host|domain|event|index)$/;

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

function another(item: unknown, i: number): unknown {
  if (!isObject(item)) return item;
  return Object.fromEntries(
    Object.entries(item).map(([k, v]) => {
      if (IDS.test(k) && typeof v === "string" && v) return [k, /^[0-9a-f]{16,}$/.test(v) ? v.slice(0, -3) + i.toString(16).padStart(3, "0") : `${v}-${i}`];
      if (k === "id" && typeof v === "number") return [k, v + i * 1000];
      return [k, k === "service" || k === "k8s" || k === "node" ? another(v, i) : v];
    }),
  );
}

export function stretched(node: unknown, rows = 120, key = ""): unknown {
  if (typeof node === "string") {
    if (TEXTS.has(key) && node) return longText(node);
    return NAMES.has(key) && /^[a-z][a-z0-9.-]{2,}$/i.test(node) ? longName(node) : node;
  }
  if (typeof node === "number") return COUNTS.test(key) && node > 0 ? Math.round(node * 1_000) : node;
  if (Array.isArray(node)) {
    // 只复制一排对象里有名字或编号的（列表）；坐标点、分段、选项照旧
    const list = !FEW.has(key) && node.length > 1 && node.every((x) => isObject(x) && Object.keys(x).some((k) => /^(id|fingerprint|traceId|name|nodeName|domain|subject)$/.test(k)));
    const all = list ? [...node, ...Array.from({ length: Math.max(0, rows - node.length) }, (_, i) => another(node[i % node.length], i + 1))] : node;
    return all.map((x) => stretched(x, rows, key));
  }
  // 「3 / 3 个就绪」这种几分之几、一次调用的 token（有上下文长度管着）不放大
  if (isObject(node) && (("ready" in node && "total" in node) || key === "tokens")) return node;
  return isObject(node) ? Object.fromEntries(Object.entries(node).map(([k, v]) => [k, stretched(v, rows, k)])) : node;
}
