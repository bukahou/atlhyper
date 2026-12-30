/**
 * サービスの見分け方と環境の日本語文言。形は ui-identity-zh.ts と同じ。
 */
import type { identityZh } from "./ui-identity-zh";

export const identityJa: typeof identityZh = {
  app: "アプリ：{app}",
  environment: "環境：{env}",
  unlabeled: "環境の記載なし",
  unlabeledHint: "このサービスは環境を名乗っていないため、Namespace の名前で判断しています。末尾に dev や test などがなければ本番とみなします",
  noApp: "アプリ名の記載なし",
  outside: "外部のマシン",
  groups: { production: "本番", dev: "開発", test: "テスト", staging: "ステージング", next: "next", preview: "プレビュー", canary: "カナリア", sandbox: "サンドボックス" },
  all: "すべて",
  pick: "表示する環境",
  open: "{env}で未解決のインシデントが {n} 件",
  notHere: "このページは環境で分かれません",
  everyEnv: "このページは常にすべての環境を表示します",
  failed: "環境を取得できないため、すべて表示しています",
};
