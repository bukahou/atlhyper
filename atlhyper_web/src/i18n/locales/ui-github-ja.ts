/**
 * GitHub 接続の日本語文言。形は ui-github-zh.ts と同じ。
 */
import type { githubZh } from "./ui-github-zh";

export const githubJa: typeof githubZh = {
  callback: { connecting: "GitHub に接続しています……", failed: "GitHub に接続できませんでした。設定ページに戻ってもう一度お試しください。", back: "コードの出どころの設定に戻る" },
  lead: "GitHub に接続すると、AtlHyper が調査のときにコードと最近のコミットを見られるようになります。",
  leadBody: "読み取るのはコードとコミット履歴だけで、変更はしません。サービスとリポジトリの対応は「サービス」タブで確認・登録します。",
  connect: "GitHub に接続",
  disconnect: "接続を解除",
  connection: "接続",
  connectionAside: "GitHub App · 読み取り専用",
  status: "状態",
  connected: "接続済み",
  notConnected: "未接続",
  installedOn: "インストール先",
  access: "権限",
  accessValue: "コードとコミット履歴の読み取り。AtlHyper は書き込み系の API を呼びません",
  notConfiguredHint: "この AtlHyper はデプロイ時に GitHub App の認証情報が設定されていないため、GitHub に接続できません。設定してマスターを再起動すると、ここから接続できます。",
  notConnectedHint: "まだ接続されていません。右上の「GitHub に接続」から、GitHub で許可するリポジトリを選んでください。",
  repos: "見られるリポジトリ",
  reposAside: "{n} 件 · 追加・削除は GitHub 側で行います",
  colRepo: "リポジトリ",
  colBranch: "デフォルトブランチ",
  private: "非公開",
  noRepos: "GitHub 側でまだリポジトリが許可されていません",
  disconnectTitle: "GitHub の接続を解除",
  disconnectBody: "解除すると、AtlHyper は調査のときにコードとコミットを見られなくなります。コードの出どころの登録は残るので、再接続すればそのまま使えます。",
  disconnected: "接続を解除しました",
};
