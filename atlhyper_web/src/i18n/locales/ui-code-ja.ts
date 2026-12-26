/**
 * リリースに含まれるコード変更の日本語文言。形は ui-code-zh.ts と同じ。
 */
import type { codeZh } from "./ui-code-zh";

export const codeJa: typeof codeZh = {
  loading: "コード変更を読み込み中……",
  failed: "コード変更を読み込めませんでした",
  release: "{time} リリース開始 · {container}：{from} → {to}",
  byTime: "{why}ため、{repo} のこの期間のコミットを時刻順に表示します：",
  byTimeFromLive: "{why}ため、本番のコミット {revision}（根拠：{basis}）からさかのぼって {repo} のこの期間のコミットを表示します：",
  byTimeWhy: {
    no_release: "この期間（さらに 1 日前まで）にリリースがない",
    no_commit_in_tag: "リリースのイメージのタグにコミット番号がない",
    same_commit: "リリースの前後が同じコミットの",
    no_workload: "このサービスのワークロードが分からず、リリースが見つからない",
    github_failed: "2 つの版のコミットを比較できなかった",
  } as Record<string, string>,
  noCommits: "コミットはありません",
  truncated: "2 つの版の間のコミットが多すぎて、GitHub は一部しか返していません。",
  reasons: {
    no_repo: "このサービスのリポジトリが見分けられません（設定 · コードの出どころで足りないものを確認し、登録できます）。",
    repo_not_readable: "対応するリポジトリは非公開で、読み取り可能な一覧に入っていません。",
    github_failed: "GitHub の問い合わせに失敗しました。しばらくしてから確認してください。",
    github_not_connected: "GitHub がまだ接続されていません。",
    no_commit_in_tag: "このリリースのイメージのタグにコミット番号がないため、どのコミットが入ったか分かりません。",
    same_commit: "このリリースの前後は同じコミットです（イメージの置き場所の変更か再ビルドだけ）。入ったコミットはありません。",
    no_workload: "このサービスのワークロードを特定できないため、リリースが見つかりません。",
    no_release: "この期間にこのワークロードのリリース記録は見つかりませんでした。",
  } as Record<string, string>,
  showCommits: "入ったコミットを見る",
  toRegister: "設定 · コードの出どころで足りないものを確認・登録",
};
