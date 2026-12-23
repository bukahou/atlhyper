/**
 * 英文文案的顶层：还没写齐，先不接进 i18n/index.ts（怎么接上见 ui-en.ts 开头）。
 * aiops、commands 两组里只写了页面用得到的键，其余键现在没有地方读，接上之前先从 types/i18n.ts 与中日两份里删掉。
 */
import type { Translations } from "@/types/i18n";
import { enIncidentDetail, enIncidentGrouping } from "./incident-en";
import { enNotifications } from "./notify-en";
import { settingsGroupsEn } from "./settings-en";
import { uiEn } from "./ui-en";

/** 还没有英文的几组（都是设置页的） */
export const PENDING_EN = [] as const satisfies readonly (keyof Translations)[];

type AiErrorKey = Extract<keyof Translations["aiops"]["ai"], `error${string}`> | "analysisFailed" | "analysisInterrupted" | "budgetExhausted" | "budgetPeriods";

type WrittenEn = Pick<Translations, "observeFailure" | "roles" | "clusterRegistry" | "serviceAccounts" | "notifications" | "aiSettingsPage" | "aiChatPage" | "githubPage"> & {
  commands: Pick<Translations["commands"], "statuses" | "outcomeFailed" | "outcomeStillRunning" | "outcomeUnknown">;
  aiops: Pick<Translations["aiops"], "severityLevel" | "detail" | "grouping"> & { ai: Pick<Translations["aiops"]["ai"], AiErrorKey> };
  ui: typeof uiEn;
};

export const en: WrittenEn = {
  observeFailure: {
    notConfigured: "This cluster’s Agent isn’t connected to ClickHouse, so traces, logs and metrics can’t be queried",
    invalidParams: "These filters aren’t valid. Change them and try again.",
    timeout: "The query timed out. Narrow the time range and try again.",
    unavailable: "The data source (ClickHouse) is unreachable right now. Try again later.",
    rejected: "The Agent refused to run this query",
    forbidden: "The Agent’s service account doesn’t have the Kubernetes permission for this",
    notFound: "The object doesn’t exist. It may have been deleted.",
    targetReplaced: "The object was deleted and recreated with the same name, so it isn’t the one this was sent for. The Agent didn’t run it.",
    targetChanged: "The object’s settings changed after this was sent. The Agent didn’t run it.",
    writeUnverified: "Can’t confirm whether the change was written, and it wasn’t written again. Check in the cluster.",
    failed: "The Agent’s query failed. Try again later.",
  },
  ...settingsGroupsEn,
  notifications: enNotifications,
  commands: {
    statuses: {
      pending: "Waiting",
      running: "Running",
      success: "Succeeded",
      failed: "Failed",
      timeout: "Timed out",
    },
    outcomeFailed: "The command failed: {error}",
    outcomeStillRunning: "The command is still running. Reload later to see the result.",
    outcomeUnknown: "Can’t confirm whether this command ran. Check in the cluster.",
  },
  aiSettingsPage: {
    saveFailed: "Couldn’t save",
    deleteFailed: "Couldn’t delete",
    budgetSaveFailed: "Couldn’t save the budget",
  },
  aiChatPage: {
    streamErrors: {
      unauthorized: "Your session expired. Sign in again.",
      forbidden: "You don’t have access to this. Ask an admin for a higher access level.",
      rateLimited: "Too many requests. Try again later.",
      httpError: "The service is unavailable right now (HTTP {status})",
      serverError: "Something went wrong on the server, so the answer is incomplete",
      malformed: "The answer came in an unexpected format, so it was stopped",
      interrupted: "The connection dropped before the answer was complete, so it may be missing parts",
      network: "Network error: {message}",
    },
  },
  aiops: {
    severityLevel: { low: "Low", medium: "Medium", high: "High", critical: "Critical" },
    detail: enIncidentDetail,
    grouping: enIncidentGrouping,
    ai: {
      analysisFailed: "The AI analysis failed. Try again later.",
      errorRoleUnassigned: "No provider is assigned to the AI role for this. Assign one in Settings · AI.",
      errorBudgetExhausted: "The budget of this AI role is used up. Change the budget or set a fallback provider in Settings · AI.",
      budgetExhausted: "The AI budget of “{role}” is used up ({period}) and resets at {time}. To continue now, ask an admin to change the budget or set a fallback provider in Settings · AI.",
      budgetPeriods: { daily: "daily budget", monthly: "monthly budget" },
      errorConfig: "The AI settings have a problem. Check the provider type, address and key in Settings · AI.",
      errorAuth: "The provider rejected the API key, or the key can’t use this model. Check the key and model in Settings · AI.",
      errorRateLimited: "The provider is rate limiting requests, or its quota is used up. Try again later, or switch providers in Settings · AI.",
      errorUnreachable: "Can’t reach the AI provider. Check the address and the network.",
      errorInterrupted: "The AI’s answer was cut off. Try again.",
      errorRefused: "The model refused to answer this. Try rephrasing it.",
      errorUpstream: "The model service returned an error. Try again later; if it keeps happening, check the provider’s status.",
      errorBadRequest: "The model service rejected this request (wrong parameters or context). The problem is probably in AtlHyper, not the key. See the controller logs for details.",
      errorNoReport: "The model finished without submitting a report. Try again; if it keeps happening, consider another model.",
      errorReportRejected: "The model submitted reports, but each one was rejected for an invalid field, so none was accepted",
      errorCooldown: "This incident was analyzed just now. Try again later.",
      errorBackgroundBusy: "Too many background analyses were running, and no slot opened up",
      errorOutputTruncated: "The model reached its output limit, so the report was cut off and not accepted. Try again; if it keeps happening, consider a model with a higher output limit.",
      errorInputBudget: "The investigation material is larger than the model’s context window, so it stopped. Consider a model with a larger context window.",
      errorTimeout: "The AI analysis timed out (over 5 minutes). Try again later, or use a faster model.",
      analysisInterrupted: "The analysis was interrupted (the service restarted). Start it again.",
    },
  },
  githubPage: {
    saveFailed: "Couldn’t save",
  },
  ui: uiEn,
};
