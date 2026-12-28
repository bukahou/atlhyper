/**
 * 登录页的英文文案。形状与 ui-login-zh.ts 相同。
 */
import type { loginZh } from "./ui-login-zh";

export const loginEn: typeof loginZh = {
  title: "Sign in",
  desc: "Once you sign in and an admin gives you access, you can read logs, open single traces and ask AtlHyper questions.",
  continueWith: "Sign in with {name}",
  unavailable: "{name} can’t be reached right now. The button comes back on its own once it can.",
  or: "or",
  username: "Username",
  password: "Password",
  submit: "Sign in",
  setupLink: "I have a setup code →",
  forgot: "Forgot your password? Ask an admin for a setup code and set a new one yourself.",
  lockedHint: "In a hurry? An admin can unlock it. Browsers that signed in before aren’t affected.",
  // 只写登录页和别处不一样的说法，其余的用 account.failures
  wrong: "Wrong username or password.",
  wrongWithLock: "Wrong username or password. From {attempts} wrong attempts in a row the account is locked for a while, longer each time, up to {minutes} min.",
  asGuest: "Continue as a guest without signing in →",
  signedIn: "Signed in as {name}",
  goOn: "Continue →",
  callback: {
    processing: "Signing you in…",
    failed: "Couldn’t sign you in",
    backHome: "Go to the overview",
    tryAgain: "Sign in again",
    errors: {
      cancelled: "Sign-in wasn’t completed: it was canceled on the sign-in page, or this account isn’t allowed to sign in.",
      state: "This sign-in is no longer valid: it took too long, was already used, or was opened in another browser. Sign in again.",
      upstream: "The identity provider couldn’t complete this sign-in (it returned an error). Try again later.",
      unavailable: "The identity provider can’t be reached right now. Try again later.",
      banned: "An admin disabled this account.",
      not_admitted: "This account isn’t on the list of people allowed to sign in. Contact an admin.",
      internal: "Sign-in didn’t finish. Try again later.",
    },
  },
};
