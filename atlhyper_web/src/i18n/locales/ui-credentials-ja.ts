/** 認証情報。形は ui-credentials-zh.ts と同じ */
import type { credentialsZh } from "./ui-credentials-zh";

export const credentialsJa: typeof credentialsZh = {
  own: {
    content: "AtlHyper 自身の認証情報（ログイン・暗号化・クラスター接続用）が入っているため、内容は画面では誰にも表示しません。管理者も同じです。必要な場合はクラスターで直接確認してください。",
    env: "AtlHyper 自身の認証情報のため、誰にも表示しません",
  },
};
