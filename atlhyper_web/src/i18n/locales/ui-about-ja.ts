/**
 * 「AtlHyper について」ページの日本語文言。形は ui-about-zh.ts と同じ。
 */
import type { aboutZh } from "./ui-about-zh";

export const aboutJa: typeof aboutZh = {
  versions: "バージョン",
  atlhyper: "AtlHyper",
  master: "マスター",
  masterLine: "{version} · 稼働 {uptime}",
  web: "画面",
  agent: "Station（{cluster}）",
  agentLine: "{version} · {status}",
  schema: "データベース構造",
  schemaLine: "バージョン {n}",
  online: "オンライン",
  offline: "オフライン",
  unknownVersion: "バージョン不明",
  components: "各部分の現在の状態",
  componentsAside: "トップバーの「データの鮮度」と同じ情報です",
  keys: { master: "マスター", agent: "Station · {cluster}", telemetry: "収集 · {cluster}", llm: "大規模言語モデル" },
  codes: {
    "about.master_running": "正常、稼働 {uptime}",
    "about.agent_online": "オンライン、{ago}に報告",
    "about.agent_offline": "オフライン、最終報告は{ago}",
    "about.telemetry_ok": "正常",
    "about.telemetry_stale": "次のシグナルがしばらく止まっています：{signals}",
    "about.telemetry_not_installed": "テレメトリー（コレクターと ClickHouse）は入っていません",
    "about.telemetry_down": "コレクターが止まっており、メトリクスが更新されていません",
    "about.telemetry_unknown": "まだ分かりません（Station が接続した直後）",
    "about.llm_ok": "{provider} は正常",
    "about.llm_degraded": "{provider} に問題があります",
    "about.llm_not_configured": "モデルがまだ接続されていません",
    "about.llm_unknown": "モデルの設定を読み取れませんでした",
    "about.llm_untested": "{provider} はまだ呼び出されていません",
  },
  duration: { minutes: "{n} 分", hours: "{n} 時間", days: "{n} 日" },
  openSource: "オープンソース",
  openSourceBody: "AtlHyper はオープンソースです。ドキュメント、ソースコード、Issue はすべて GitHub にあります。",
  repo: "GitHub の AtlHyper",
};
