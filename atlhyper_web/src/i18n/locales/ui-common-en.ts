/**
 * 各页共用的几组英文文案（按钮、连接用的标点、时间、等级、设置的分栏等）。形状与 ui-zh.ts 里同名的几组相同。
 */
import type { UiTranslations } from "@/types/i18n-ui";

type CommonGroups = "common" | "join" | "time" | "levels" | "tokenOnce" | "notFound" | "settings";

export const commonGroupsEn: Pick<UiTranslations, CommonGroups> = {
  common: {
    save: "Save",
    cancel: "Cancel",
    close: "Close",
    create: "New",
    delete: "Delete",
    edit: "Edit",
    retry: "Retry",
    copy: "Copy",
    copied: "Copied",
    login: "Sign in",
    sessionExpired: "Your session expired, so some content is locked. Sign in again to come back to this page.",
    working: "Working…",
    saved: "Saved",
    enabled: "Enabled",
    disabled: "Disabled",
    none: "None",
    unknown: "Unknown",
    all: "All",
    failedPrefix: "Failed: ",
    auditNote: "This action goes into the audit log: who, when and on what.",
  },
  join: { list: ", ", clause: "; ", stop: ".", sentence: " ", colon: ": ", paren: " ({text})" },
  time: {
    ago: { justNow: "just now", seconds: "{n} s ago", minutes: "{n} min ago", hours: "{n}h ago", days: "{n} {n|day|days} ago" },
    span: { minutes: "{n} min", hours: "{n}h", days: "{n} {n|day|days}" },
    fixedRange: "This page shows {range}, the time range from the link, not the one in the top bar",
    fixedRangeBack: "Use the top bar’s time range",
  },
  levels: {
    guest: "Guest",
    names: { 0: "Member", 1: "Viewer", 2: "Operator", 3: "Admin" },
  },
  tokenOnce: {
    warning: "This token is shown only once. After you close this, you can’t see it again. Copy it now and keep it safe.",
    copyFailed: "Couldn’t copy. Select the token and copy it yourself.",
    close: "I saved it, close",
  },
  notFound: {
    title: "Page not found",
    desc: "The address may be mistyped, or the page has moved.",
    home: "Go to the overview",
  },
  settings: {
    title: "Settings",
    sections: {
      notify: { title: "Notifications", desc: "When to notify, whom and how" },
      ai: { title: "AI", desc: "Models, roles and budgets, and how far AtlHyper may go" },
      members: { title: "Members and access", desc: "Who can see and do what" },
      clusters: { title: "Clusters", desc: "Connected clusters and their tokens" },
      code: { title: "Code sources", desc: "Which repository each service comes from, and which commit is running" },
      audit: { title: "Audit log", desc: "Who did what and when, with the result" },
      about: { title: "About", desc: "Versions and component status" },
    },
  },
};
