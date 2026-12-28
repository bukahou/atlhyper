/**
 * 登录页的中文文案。日文在 ui-login-ja.ts。
 */
import type { ExternalLoginFailure } from "@/lib/auth-callback";

export const loginZh = {
  title: "登录",
  desc: "登录后，管理员给你开通权限，就能看日志内容和单条链路，也能向 AtlHyper 提问。",
  continueWith: "使用 {name} 账号登录",
  unavailable: "暂时连不上 {name}，恢复后按钮会自己变回可以点。",
  or: "或者",
  username: "账号",
  password: "密码",
  submit: "登录",
  failures: {
    wrong: "账号或密码不对。",
    wrongWithLock: "账号或密码不对。连续错 {attempts} 次会锁 {minutes} 分钟。",
    locked: "连续输错太多次，这个账号暂时锁住了，{minutes} 分钟后再试。",
    disabled: "这个账号已停用，请联系管理员。",
    tooMany: "试得太频繁了，请过一分钟再试。",
    incomplete: "请填写账号和密码。",
    unknown: "没登录上，请稍后再试。",
  },
  asGuest: "先不登录，以访客身份看看 →",
  signedIn: "你已登录为 {name}",
  goOn: "继续 →",
  callback: {
    processing: "正在完成登录……",
    failed: "没登录上",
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
    } satisfies Record<ExternalLoginFailure, string>,
  },
};
