/**
 * 发布带进来的代码改动的英文文案。形状与 ui-code-zh.ts 相同。
 */
import type { codeZh } from "./ui-code-zh";

export const codeEn: typeof codeZh = {
  loading: "Loading code changes…",
  failed: "Couldn’t load code changes",
  release: "Release started {time} · {container}: {from} → {to}",
  byTime: "{why}, so these are the commits to {repo} in this period:",
  byTimeFromLive: "{why}, so these are the commits to {repo} in this period, going back from the running commit {revision} (based on: {basis}):",
  byTimeWhy: {
    no_release: "No release in this period or the day before",
    no_commit_in_tag: "The released image tag doesn’t name a commit",
    same_commit: "Both versions are the same commit",
    no_workload: "Can’t tell which workload runs this service, so its release can’t be found",
    github_failed: "Couldn’t compare the two commits",
  },
  noCommits: "No commits",
  truncated: "Too many commits between the two versions. GitHub only returned some of them.",
  reasons: {
    no_repo: "The repository of this service isn’t known. Settings · Code sources shows what is missing, and you can register it there.",
    repo_not_readable: "The repository is private and isn’t on the list of readable repositories.",
    github_failed: "The GitHub request failed. Try again later.",
    github_not_connected: "GitHub isn’t connected yet.",
    no_commit_in_tag: "The image tag of this release doesn’t name a commit, so its commits are unknown.",
    same_commit: "Both versions are the same commit (only the registry changed, or it was rebuilt), so no commits came with it.",
    no_workload: "Can’t tell which workload runs this service, so its release can’t be found.",
    no_release: "No release of this workload was found in this period.",
  },
  showCommits: "View commits in this release",
  toRegister: "See what is missing under Settings · Code sources",
};
