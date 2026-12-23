/**
 * 一次发布带来的代码改动的中文文案。日文在 ui-code-ja.ts。
 */
export const codeZh = {
  loading: "正在读代码改动……",
  failed: "代码改动没读到",
  release: "{time} 开始发布 · {container}：{from} → {to}",
  byTime: "{why}，按时间列出 {repo} 在这段时间里的提交：",
  byTimeFromLive: "{why}，从线上的提交 {revision}（依据：{basis}）往回列出 {repo} 在这段时间里的提交：",
  // 为什么没按两版的提交号比（后端给码）
  byTimeWhy: {
    no_release: "这段时间（往前多找了一天）没有发布",
    no_commit_in_tag: "发布的镜像标签里没有提交号",
    same_commit: "发布前后是同一个提交",
    no_workload: "认不出这个服务的工作负载，找不到它的发布",
    github_failed: "两版的提交没比较成",
  } as Record<string, string>,
  noCommits: "没有提交",
  truncated: "两版之间的提交太多，GitHub 只给了一部分。",
  reasons: {
    no_repo: "认不出这个服务的仓库（在设置 · 代码来源里看缺什么、可以登记）。",
    repo_not_readable: "对应的仓库是私有仓库，不在可读名单里。",
    github_failed: "查 GitHub 没成功，稍后再看。",
    github_not_connected: "还没有连接 GitHub。",
    no_commit_in_tag: "这次发布的镜像标签里没有提交号，看不出带进来哪些提交。",
    same_commit: "这次发布前后是同一个提交（只换了镜像仓库，或重新构建），没有带进来提交。",
    no_workload: "认不出这个服务的工作负载，找不到它的发布。",
    no_release: "这段时间里没有找到这个工作负载的发布记录。",
  } as Record<string, string>,
  showCommits: "看带进来的提交",
  toRegister: "去设置 · 代码来源看缺什么、登记",
};
