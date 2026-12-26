/**
 * ログインページの日本語文言。形は ui-login-zh.ts と同じ。
 */
import type { loginZh } from "./ui-login-zh";

export const loginJa: typeof loginZh = {
  title: "ログイン",
  desc: "ログイン後、管理者が権限を付与すると、ログの内容と個々のトレースを見たり、AtlHyper に質問したりできます。",
  continueWith: "{name} でログイン",
  or: "または",
  username: "アカウント",
  password: "パスワード",
  submit: "ログイン",
  failures: {
    wrong: "アカウントまたはパスワードが正しくありません。",
    wrongWithLock: "アカウントまたはパスワードが正しくありません。{attempts} 回続けて間違えると {minutes} 分間ロックされます。",
    locked: "続けて間違えたため、このアカウントは一時的にロックされています。{minutes} 分後にもう一度お試しください。",
    disabled: "このアカウントは無効になっています。管理者に連絡してください。",
    tooMany: "試行回数が多すぎます。1 分ほど待ってからやり直してください。",
    incomplete: "アカウントとパスワードを入力してください。",
    unknown: "ログインできませんでした。しばらくしてからやり直してください。",
  },
  asGuest: "ログインせずにゲストとして見る →",
  signedIn: "{name} としてログインしています",
  goHome: "概要に戻る →",
  callback: {
    processing: "ログインを完了しています……",
    failed: "ログインできませんでした",
    backHome: "概要に戻る",
    tryAgain: "もう一度ログイン",
    errors: {
      cancelled: "ログインは完了しませんでした：ログイン画面でキャンセルされたか、このアカウントのログインが許可されていません。",
      state: "このログインは期限切れか、別のタブで完了しています。もう一度ログインしてください。",
      upstream: "認証サービスがこのログインを完了できませんでした（接続できなかったか、エラーが返されました）。しばらくしてから再度お試しください。",
      disabled: "このアカウントは管理者により無効化されています。",
      rejected: "この ID では AtlHyper にログインできません。",
      application: "ログイン処理が完了しませんでした。しばらくしてから再度お試しください。",
    },
  },
};
