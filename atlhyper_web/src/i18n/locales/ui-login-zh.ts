/**
 * 登录页的中文文案。日文在 ui-login-ja.ts。
 */
import type { ExternalLoginFailure } from "@/lib/auth-callback";

export const loginZh = {
  title: "登录",
  desc: "登录后，管理员给你开通权限，就能看日志内容和单条链路，也能向 AtlHyper 提问。",
  continueWith: "使用 {name} 账号登录",
  unavailable: "暂时连不上 {name}，恢复后按钮会自己变回可以点。",
  signInAgain: "隔一段时间要用 {name} 重新登录一次。登录后回到刚才的页面。",
  signInAgainOtherWay: "你上次用的登录方式改过或去掉了，要重新登录一次。登录不进来就联系管理员。",
  firstTime: "第一次用它登录是提交申请，管理员批准之后才进得来。",
  or: "或者",
  username: "账号",
  password: "密码",
  submit: "登录",
  setupLink: "我有设定码 →",
  forgot: "忘了密码？找管理员要一个设定码，凭它自己设新的。",
  lockedHint: "着急的话，找管理员解锁；登录过的浏览器不受影响。",
  // 只写登录页和别处不一样的说法，其余的用 account.failures
  wrong: "账号或密码不对。",
  wrongWithLock: "账号或密码不对。连续错 {attempts} 次起会暂时锁住，越错越久，最长 {minutes} 分钟。",
  asGuest: "先不登录，以访客身份看看 →",
  signedIn: "你已登录为 {name}",
  goOn: "继续 →",
  callback: {
    processing: "正在完成登录……",
    failed: "没登录上",
    // 不算出错的几种，标题另写
    titles: { applied: "申请已提交", awaiting_approval: "还没有批准", rejected: "申请没有通过" } as Partial<Record<ExternalLoginFailure, string>>,
    whichAccount: "用的账号",
    backHome: "回到总览",
    tryAgain: "重新登录",
    errors: {
      cancelled: "登录没有完成：在登录页取消了，或这个账号没有被允许登录。",
      state: "这次登录已经失效：隔得太久、已经用过，或换了一个浏览器。请重新登录。",
      upstream: "身份服务没能完成这次登录（它返回了错误），请稍后再试。",
      unavailable: "暂时连不上身份服务，请稍后再试。",
      banned: "这个账号已被管理员停用。",
      not_admitted: "这个账号不在允许登录的名单里，请联系管理员。",
      internal: "登录没处理完，请稍后再试。",
      applied: "等管理员批准。批准之后，用这个账号再登录一次就进来。",
      awaiting_approval: "管理员还没有处理你的申请。批准之后，用这个账号再登录一次就进来；着急的话直接联系管理员。",
      rejected: "请联系管理员。",
      too_many_applicants: "申请的人太多，这一次没有记下。请稍后再试，或联系管理员。",
    } satisfies Record<ExternalLoginFailure, string>,
  },
};
