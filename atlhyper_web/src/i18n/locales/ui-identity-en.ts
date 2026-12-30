/**
 * 服务是谁、哪个环境的英文文案。形状与 ui-identity-zh.ts 相同。
 */
import type { identityZh } from "./ui-identity-zh";

export const identityEn: typeof identityZh = {
  app: "App: {app}",
  environment: "Environment: {env}",
  unlabeled: "no environment set",
  unlabeledHint: "This service doesn’t say which environment it runs in, so its namespace name decides: without an ending such as dev or test it counts as production",
  noApp: "app not set",
  outside: "Outside machines",
  groups: { production: "Production", dev: "Dev", test: "Test", staging: "Staging", next: "next", preview: "Preview", canary: "Canary", sandbox: "Sandbox" },
  all: "All",
  pick: "Environment",
  open: "{n} open in {env}",
  notHere: "This page isn’t split by environment",
  everyEnv: "This page always lists every environment",
  failed: "Couldn’t load environments; showing all",
};
