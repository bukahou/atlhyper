/**
 * 演示数据里人起的名字（告警条件、模型）：数据里写的是中文、日文，界面是英文时换成英文的。
 */
import type { Language } from "@/types/common";

const ENGLISH: Record<string, string> = {
  下单错误率: "Checkout error rate",
  数据库内存顶到上限: "Database memory at its limit",
  节点过热: "Node running hot",
  "Gemini 本番": "Gemini production",
  "OpenAI 予備": "OpenAI backup",
  本番環境用: "For production",
  バックアップ用: "For backup",
  "Ollama (本地部署)": "Ollama (self-hosted)",
};

/** 同一份数据每次给同一个对象：页面拿它当依赖时不会每次渲染都变 */
const translated = new WeakMap<object, object>();

export function demoDataIn<T extends object>(language: Language, data: T): T {
  if (language !== "en") return data;
  let copy = translated.get(data) as T | undefined;
  if (!copy) {
    copy = JSON.parse(JSON.stringify(data), (_, v: unknown) => (typeof v === "string" ? (ENGLISH[v] ?? v) : v)) as T;
    translated.set(data, copy);
  }
  return copy;
}
