/**
 * 界面的英文文案。类型与中文同一个，少一条就编译不过。写法与用词见 ../glossary.ts。
 */
import type { UiTranslations } from "@/types/i18n-ui";
import { codeEn } from "./ui-code-en";
import { codeLocateEn } from "./ui-codelocate-en";
import { codeSourcesEn } from "./ui-codesources-en";
import { commonGroupsEn } from "./ui-common-en";
import { conformanceEn } from "./ui-conformance-en";
import { errorsEn } from "./ui-errors-en";
import { expectedEn } from "./ui-expected-en";
import { whatEn } from "./ui-what-en";
import { glanceEn } from "./ui-glance-en";
import { incidentListEn } from "./ui-incident-list-en";
import { homeEn } from "./ui-home-en";
import { releaseAfterEn } from "./ui-release-after-en";
import { incidentPageEn } from "./ui-incident-page-en";
import { incidentsEn } from "./ui-incidents-en";
import { insightEn } from "./ui-insight-en";
import { loginEn } from "./ui-login-en";
import { accountEn } from "./ui-account-en";
import { programsEn } from "./ui-programs-en";
import { logsEn } from "./ui-logs-en";
import { paletteEn } from "./ui-palette-en";
import { podSeriesEn } from "./ui-podseries-en";
import { popsEn } from "./ui-pops-en";
import { profilesEn } from "./ui-profiles-en";
import { servicesEn } from "./ui-services-en";
import { identityEn } from "./ui-identity-en";
import { historyEn } from "./ui-history-en";
import { shellEn } from "./ui-shell-en";
import { statesEn } from "./ui-states-en";
import { tracesEn } from "./ui-traces-en";
import { infraEn } from "./ui-infra-en";
import { platformEn } from "./ui-platform-en";
import { environmentEn } from "./ui-environment-en";
import { resourcesEn } from "./ui-resources-en";
import { opsEn } from "./ui-ops-en";
import { credentialsEn } from "./ui-credentials-en";
import { sloEn } from "./ui-slo-en";
import { capacityEn } from "./ui-capacity-en";
import { aiAppsEn } from "./ui-aiapps-en";
import { maintenanceEn } from "./ui-maintenance-en";
import { askEn } from "./ui-ask-en";
import { notifyEn } from "./ui-notify-en";
import { aiEn } from "./ui-ai-en";
import { machinesEn } from "./ui-machines-en";
import { whoUsesEn } from "./ui-who-uses-en";
import { middlewareEn } from "./ui-middleware-en";
import { membersEn } from "./ui-members-en";
import { clustersEn } from "./ui-clusters-en";
import { githubEn } from "./ui-github-en";
import { auditEn } from "./ui-audit-en";
import { aboutEn } from "./ui-about-en";
import { kitEn } from "./ui-kit-en";

export const uiEn: UiTranslations = {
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
  what: whatEn,
  glance: glanceEn,
  incidentList: incidentListEn,
  home: homeEn,
  releaseAfter: releaseAfterEn,
  states: statesEn,
  shell: shellEn,
  history: historyEn,
  identity: identityEn,
  pops: popsEn,
  palette: paletteEn,
  code: codeEn,
  login: loginEn,
  account: accountEn,
  programs: programsEn,
  infra: infraEn,
  platform: platformEn,
  environment: environmentEn,
  resources: resourcesEn,
  ops: opsEn,
  credentials: credentialsEn,
  slo: sloEn,
  capacity: capacityEn,
  aiApps: aiAppsEn,
  maintenance: maintenanceEn,
  ask: askEn,
  notify: notifyEn,
  ai: aiEn,
  machines: machinesEn,
  middleware: middlewareEn,
  whoUses: whoUsesEn,
  members: membersEn,
  clusters: clustersEn,
  github: githubEn,
  audit: auditEn,
  about: aboutEn,
  kit: kitEn,
};
