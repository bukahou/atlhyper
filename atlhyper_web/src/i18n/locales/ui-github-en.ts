/** 设置 · 代码来源里 GitHub 连接的英文文案。形状与 ui-github-zh.ts 相同。 */
import type { githubZh } from "./ui-github-zh";

export const githubEn: typeof githubZh = {
  callback: { connecting: "Connecting to GitHub…", failed: "GitHub isn’t connected. Go back to the settings and try again.", back: "Back to code source settings" },
  lead: "Connect GitHub so AtlHyper can look at code and recent commits when it investigates.",
  leadBody: "It only reads code and commits and never changes them. Which service belongs to which repository is on the Services tab.",
  connect: "Connect GitHub",
  disconnect: "Disconnect",
  connection: "Connection",
  connectionAside: "GitHub App · read-only",
  status: "Status",
  connected: "Connected",
  installedOn: "Installed on",
  access: "Access",
  accessValue: "Reads code and commits. AtlHyper calls no write APIs",
  notConfiguredHint: "This AtlHyper was deployed without GitHub App credentials, so it can’t connect to GitHub. Configure them and restart the Master to connect here.",
  notConnectedHint: "Not connected yet. Select Connect GitHub at the top right, then choose the repositories on GitHub.",
  repos: "Repositories it can see",
  reposAside: "{n} total · add or remove them on GitHub",
  colRepo: "Repository",
  colBranch: "Default branch",
  private: "Private",
  noRepos: "GitHub hasn’t granted access to any repository yet",
  disconnectTitle: "Disconnect GitHub",
  disconnectBody: "After this, AtlHyper can’t see code or commits when it investigates. Code source entries are kept and used again once you reconnect.",
  disconnected: "Disconnected",
};
