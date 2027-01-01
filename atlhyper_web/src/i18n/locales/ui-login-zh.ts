/**
 * 登录页的中文文案。日文在 ui-login-ja.ts。
 */
import type { ExternalLoginFailure } from "@/lib/login/auth-callback";

export const loginZh = {
  title: "登录",
  continueWith: "使用 {name} 账号登录",
  unavailable: "暂时连不上 {name}，恢复后按钮会自己变回可以点。",
  signInAgain: "隔一段时间要用 {name} 重新登录一次。登录后回到刚才的页面。",
  signInAgainOtherWay: "你上次用的登录方式改过或去掉了，要重新登录一次。登录不进来就联系管理员。",
  or: "或者",
  username: "邮箱或账号名",
  password: "密码",
  submit: "登录",
  firstOrForgot: "第一次来，或忘了密码 →",
  forgotAskAdmin: "忘了密码？找管理员。", // 没配发信，收不了验证码
  lockedHint: "着急的话，找管理员解锁；登录过的浏览器不受影响。",
  // 只写登录页和别处不一样的说法，其余的用 account.failures
  wrong: "邮箱、账号名或密码不对。",
  wrongWithLock: "邮箱、账号名或密码不对。连续错 {attempts} 次起会暂时锁住，越错越久，最长 {minutes} 分钟。",
  asGuest: "先不登录，以访客身份看看 →",
  signedIn: "你已登录为 {name}",
  goOn: "继续 →",
  // 用外部账号登录回来：provider = 这次用的那一家，registered = 这个邮箱当时注册用的那一家
  callback: {
    processing: "正在完成登录……",
    failed: "没登录上",
    whichAccount: "用的账号",
    backHome: "回到总览",
    tryAgain: "重新登录",
    otherAccount: "换一个账号登录",
    withPassword: "用邮箱和密码登录",
    // 哪一家的账号，填在 {account}（这次用的）与 {registered}（当时注册用的）里；any 没取到是哪一家
    account: { named: " {name} 账号", any: "外部账号" },
    registeredAccount: { named: " {name} 账号", any: "外部账号" },
    errors: {
      cancelled: "登录没有完成：在登录页取消了，或这个账号没有被允许登录。",
      state: "这次登录已经失效：隔得太久、已经用过，或换了一个浏览器。请重新登录。",
      upstream: "身份服务没能完成这次登录（它返回了错误），请稍后再试。",
      unavailable: "暂时连不上身份服务，请稍后再试。",
      banned: "这个账号已被管理员停用。",
      not_admitted: "你的{account}的邮箱没有验证过，不能用它进来。先在那边把邮箱验证好，再登录一次；还是不行就联系管理员。",
      internal: "登录没处理完，请稍后再试。",
      not_listed: "这个邮箱不在成员名单里。请管理员把它加进去，再登录一次就进来。",
      registered_with_password: "这个邮箱已经注册过，当时用的是邮箱加密码。请用那种办法登录；想改用{account}，找管理员点「让他重新注册」。你自己是管理员的，先让另一个管理员把你降级。",
      registered_with_external: "这个邮箱已经注册过，当时用的是{registered}。请用它登录；想改用{account}，找管理员点「让他重新注册」。你自己是管理员的，先让另一个管理员把你降级。",
      email_changed: "你的{account}换了邮箱，新的不在成员名单里。以前的登录已经全部退出，连着的外部程序也断开了。请管理员把新邮箱加进名单，再登录一次就回到原来的账号。",
    } satisfies Record<ExternalLoginFailure, string>,
    // registered_with_external 而两家是同一家：手里有两个这家的账号
    registeredWithAnother: "这个邮箱已经注册过，当时用的是另一个 {provider} 账号。请用那一个登录；想改用现在这个，找管理员点「让他重新注册」。你自己是管理员的，先让另一个管理员把你降级。",
  },
};
