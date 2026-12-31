/**
 * 画面の日本語文言。形は ui-zh.ts と同じ（UiTranslations で検査）。
 * 書き方は設計規範ページ「怎么说话」に従う：内部の書き方や英語の状態語を出さない。
 */
import type { UiTranslations } from "@/types/i18n-ui";
import { capacityJa } from "./ui-capacity-ja";
import { infraJa } from "./ui-infra-ja";
import { platformJa } from "./ui-platform-ja";
import { environmentJa } from "./ui-environment-ja";
import { insightJa } from "./ui-insight-ja";
import { resourcesJa } from "./ui-resources-ja";
import { opsJa } from "./ui-ops-ja";
import { credentialsJa } from "./ui-credentials-ja";
import { servicesJa } from "./ui-services-ja";
import { conformanceJa } from "./ui-conformance-ja";
import { codeSourcesJa } from "./ui-codesources-ja";
import { codeLocateJa } from "./ui-codelocate-ja";
import { podSeriesJa } from "./ui-podseries-ja";
import { profilesJa } from "./ui-profiles-ja";
import { logsJa } from "./ui-logs-ja";
import { errorsJa } from "./ui-errors-ja";
import { incidentPageJa } from "./ui-incident-page-ja";
import { aiAppsJa } from "./ui-aiapps-ja";
import { tracesJa } from "./ui-traces-ja";
import { sloJa } from "./ui-slo-ja";
import { incidentsJa } from "./ui-incidents-ja";
import { expectedJa } from "./ui-expected-ja";
import { whatJa } from "./ui-what-ja";
import { glanceJa } from "./ui-glance-ja";
import { incidentListJa } from "./ui-incident-list-ja";
import { maintenanceJa } from "./ui-maintenance-ja";
import { homeJa } from "./ui-home-ja";
import { releaseAfterJa } from "./ui-release-after-ja";
import { askJa } from "./ui-ask-ja";
import { statesJa } from "./ui-states-ja";
import { identityJa } from "./ui-identity-ja";
import { historyJa } from "./ui-history-ja";
import { shellJa } from "./ui-shell-ja";
import { popsJa } from "./ui-pops-ja";
import { paletteJa } from "./ui-palette-ja";
import { notifyJa } from "./ui-notify-ja";
import { aiJa } from "./ui-ai-ja";
import { machinesJa } from "./ui-machines-ja";
import { whoUsesJa } from "./ui-who-uses-ja";
import { middlewareJa } from "./ui-middleware-ja";
import { membersJa } from "./ui-members-ja";
import { clustersJa } from "./ui-clusters-ja";
import { codeJa } from "./ui-code-ja";
import { githubJa } from "./ui-github-ja";
import { auditJa } from "./ui-audit-ja";
import { aboutJa } from "./ui-about-ja";
import { loginJa } from "./ui-login-ja";
import { accountJa } from "./ui-account-ja";
import { programsJa } from "./ui-programs-ja";
import { kitJa } from "./ui-kit-ja";

export const uiJa: UiTranslations = {
  insight: insightJa,
  infra: infraJa,
  platform: platformJa,
  environment: environmentJa,
  capacity: capacityJa,
  resources: resourcesJa,
  ops: opsJa,
  credentials: credentialsJa,
  services: servicesJa,
  conformance: conformanceJa,
  codeSources: codeSourcesJa,
  codeLocate: codeLocateJa,
  podSeries: podSeriesJa,
  profiles: profilesJa,
  logs: logsJa,
  errors: errorsJa,
  incidentPage: incidentPageJa,
  aiApps: aiAppsJa,
  traces: tracesJa,
  slo: sloJa,
  incidents: incidentsJa,
  expected: expectedJa,
  what: whatJa,
  glance: glanceJa,
  incidentList: incidentListJa,
  maintenance: maintenanceJa,
  home: homeJa,
  releaseAfter: releaseAfterJa,
  ask: askJa,
  common: {
    save: "保存",
    cancel: "キャンセル",
    close: "閉じる",
    create: "新規作成",
    delete: "削除",
    edit: "編集",
    retry: "再試行",
    copy: "コピー",
    copied: "コピーしました",
    login: "ログイン",
    sessionExpired: "ログインの有効期限が切れたため、権限が必要な内容をロックしました。ログインし直すとこのページに戻ります。",
    working: "処理中…",
    enabled: "有効",
    disabled: "無効",
    unknown: "不明",
    failedPrefix: "失敗しました：",
    auditNote: "この操作は監査に記録されます（誰が・いつ・どの対象に）。",
  },
  /** 组件里把几段话连起来用的标点：名字之间、短句之间、句末、两句之间、「名：值」、括号补充 */
  join: { list: "、", comma: "，", clause: "；", stop: "。", sentence: "", colon: "：", paren: "（{text}）" },
  time: {
    ago: { justNow: "たった今", seconds: "{n} 秒前", minutes: "{n} 分前", hours: "{n} 時間前", days: "{n} 日前" },
    span: { minutes: "{n} 分", hours: "{n} 時間", days: "{n} 日" },
    fixedRange: "このページは {range} を表示しています（移動元から引き継いだ期間で、上部バーの期間には従いません）",
    fixedRangeBack: "上部バーの期間に戻す",
  },
  levels: {
    guest: "ゲスト",
    names: { 0: "メンバー", 1: "閲覧者", 2: "運用担当", 3: "管理者" },
  },
  states: statesJa,
  shell: shellJa,
  history: historyJa,
  identity: identityJa,
  pops: popsJa,
  palette: paletteJa,
  notify: notifyJa,
  ai: aiJa,
  machines: machinesJa,
  middleware: middlewareJa,
  whoUses: whoUsesJa,
  members: membersJa,
  tokenOnce: {
    warning: "トークンが表示されるのはこの一度だけです。閉じると二度と見られません。今すぐコピーして保管してください。",
    copyFailed: "コピーできませんでした。トークンを選択して手動でコピーしてください",
    close: "保管しました。閉じる",
  },
  clusters: clustersJa,
  code: codeJa,
  github: githubJa,
  audit: auditJa,
  about: aboutJa,
  login: loginJa,
  account: accountJa,
  programs: programsJa,
  kit: kitJa,
  notFound: {
    title: "このページはありません",
    desc: "アドレスが間違っているか、ページが移動した可能性があります。",
    home: "概要に戻る",
  },
  settings: {
    title: "設定",
    sections: {
      notify: { title: "通知", desc: "いつ通知を出し、誰に、どう送るか" },
      ai: { title: "AI", desc: "モデル・用途・予算、そして AtlHyper にどこまで任せるか" },
      members: { title: "メンバーと権限", desc: "誰が入れて、何を見られ、何ができるか" },
      clusters: { title: "クラスター", desc: "接続しているクラスターとトークン" },
      code: { title: "コードの出どころ", desc: "各サービスのコードがどのリポジトリにあり、本番でどのコミットが動いているか" },
      audit: { title: "監査", desc: "誰がいつ何をし、結果はどうだったか" },
      about: { title: "AtlHyper について", desc: "バージョンと各コンポーネントの状態" },
    },
  },
};
