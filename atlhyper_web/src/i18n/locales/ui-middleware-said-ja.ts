/** データベース・キャッシュの問題の日本語文言。形は ui-middleware-said-zh.ts と同じ */
import type { middlewareSaidZh } from "./ui-middleware-said-zh";

export const middlewareSaidJa: typeof middlewareSaidZh = {
  titled: "{system}：{problem}",
  unknown: "問題が起きています",
  problems: {
    memory_full: "メモリがまもなく上限です",
    connections_full: "接続数がまもなく上限です",
    connections_rejected: "接続数が上限に達し、新しい接続を拒否しました",
    link_down: "レプリケーションが切れています",
    lagging: "レプリカが大きく遅れています",
    unreachable: "接続できなくなりました",
    stores_down: "ストレージノードが失われています",
    stores_disconnected: "ストレージノードの応答がありません",
    low_space: "ストレージノードの空きが少なくなっています",
    replicas_missing: "レプリカが足りないデータがあります",
    evicting: "キーの追い出しが普段より大幅に多くなっています",
  },
  notes: {
    memory_full: "{pod} の使用量は {n}（上限 {limit} の {pct}%）。満杯になっても古いキーを追い出さず、書き込みがエラーになります",
    connections_full: "{pod} の接続は {n}（上限 {limit} の {pct}%）",
    connections_rejected: "{pod} は直近 10 分で {n} 件の接続を拒否しました",
    link_down: "{pod} がプライマリのデータを受け取れていません",
    lagging: "{pod} が {n} 遅れています",
    unreachable: "{pod} は以前は接続できていました",
    stores_down: "ストレージノード {n} 台",
    stores_disconnected: "ストレージノード {n} 台",
    low_space: "ストレージノード {n} 台",
    replicas_missing: "データ {n} 個",
    evicting: "{pod} の追い出しは毎分 {n} 件、普段の最も多い時間帯は {limit} 件",
  },
  silent: "{pod} は {seconds} 秒間プライマリのデータを受け取っていません",
  several: "（計 {n} 台が同じ状態）",
  also: "ほかに「{problem}」：{note}",
};
