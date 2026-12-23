/**
 * 界面的英文文案：还没写齐，这里只有写好的几组，没写的列在 PENDING_UI_EN。
 * 写齐之前不接进 i18n/index.ts，所以界面上选不到英文，也不会露出半截中文。
 *
 * 写齐后这样接上：
 * 1. 本文件的类型改成 UiTranslations，en.ts 的改成 Translations，删掉两个 PENDING（少一组就编译不过）
 * 2. types/common.ts 的 Language 加 "en"，i18n/index.ts 的 translations 加 en（漏了编译不过）
 * 3. language-preference.ts 认 "en"，ui/shell/pops.tsx 的语言开关加一项，app/providers.tsx 的 lang 属性加一种
 */
import type { UiTranslations } from "@/types/i18n-ui";
import { codeEn } from "./ui-code-en";
import { codeLocateEn } from "./ui-codelocate-en";
import { codeSourcesEn } from "./ui-codesources-en";
import { commonGroupsEn } from "./ui-common-en";
import { conformanceEn } from "./ui-conformance-en";
import { errorsEn } from "./ui-errors-en";
import { expectedEn } from "./ui-expected-en";
import { homeEn } from "./ui-home-en";
import { incidentPageEn } from "./ui-incident-page-en";
import { incidentsEn } from "./ui-incidents-en";
import { insightEn } from "./ui-insight-en";
import { loginEn } from "./ui-login-en";
import { logsEn } from "./ui-logs-en";
import { paletteEn } from "./ui-palette-en";
import { podSeriesEn } from "./ui-podseries-en";
import { popsEn } from "./ui-pops-en";
import { profilesEn } from "./ui-profiles-en";
import { servicesEn } from "./ui-services-en";
import { shellEn } from "./ui-shell-en";
import { statesEn } from "./ui-states-en";
import { tracesEn } from "./ui-traces-en";
import { infraEn } from "./ui-infra-en";
import { platformEn } from "./ui-platform-en";
import { resourcesEn } from "./ui-resources-en";
import { opsEn } from "./ui-ops-en";
import { sloEn } from "./ui-slo-en";
import { capacityEn } from "./ui-capacity-en";
import { aiAppsEn } from "./ui-aiapps-en";
import { maintenanceEn } from "./ui-maintenance-en";
import { askEn } from "./ui-ask-en";
import { notifyEn } from "./ui-notify-en";
import { aiEn } from "./ui-ai-en";
import { membersEn } from "./ui-members-en";
import { clustersEn } from "./ui-clusters-en";
import { githubEn } from "./ui-github-en";
import { auditEn } from "./ui-audit-en";
import { aboutEn } from "./ui-about-en";
import { kitEn } from "./ui-kit-en";

/** 还没有英文的几组 */
export const PENDING_UI_EN = [] as const satisfies readonly (keyof UiTranslations)[];

export const uiEn: Omit<UiTranslations, (typeof PENDING_UI_EN)[number]> = {
  ...commonGroupsEn,
  insight: insightEn,
  services: servicesEn,
  conformance: conformanceEn,
  codeSources: codeSourcesEn,
  codeLocate: codeLocateEn,
  podSeries: podSeriesEn,
  profiles: profilesEn,
  logs: logsEn,
  errors: errorsEn,
  incidentPage: incidentPageEn,
  traces: tracesEn,
  incidents: incidentsEn,
  expected: expectedEn,
  home: homeEn,
  states: statesEn,
  shell: shellEn,
  pops: popsEn,
  palette: paletteEn,
  code: codeEn,
  login: loginEn,
  infra: infraEn,
  platform: platformEn,
  resources: resourcesEn,
  ops: opsEn,
  slo: sloEn,
  capacity: capacityEn,
  aiApps: aiAppsEn,
  maintenance: maintenanceEn,
  ask: askEn,
  notify: notifyEn,
  ai: aiEn,
  members: membersEn,
  clusters: clustersEn,
  github: githubEn,
  audit: auditEn,
  about: aboutEn,
  kit: kitEn,
};
