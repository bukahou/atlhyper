/**
 * 登录页的英文文案。形状与 ui-login-zh.ts 相同。
 */
import type { loginZh } from "./ui-login-zh";

export const loginEn: typeof loginZh = {
  title: "Sign in",
  desc: "Once you sign in and an admin gives you access, you can read logs, open single traces and ask AtlHyper questions.",
  continueWith: "Sign in with {name}",
  or: "or",
  username: "Username",
  password: "Password",
  submit: "Sign in",
  failures: {
    wrong: "Wrong username or password.",
    wrongWithLock: "Wrong username or password. {attempts} wrong attempts in a row lock the account for {minutes} min.",
    locked: "Too many wrong attempts. This account is locked. Try again in {minutes} min.",
    disabled: "This account is disabled. Contact an admin.",
    tooMany: "Too many attempts. Try again in a minute.",
    incomplete: "Enter your username and password.",
    unknown: "Couldn’t sign you in. Try again later.",
  },
  asGuest: "Continue as a guest without signing in →",
  signedIn: "Signed in as {name}",
  goHome: "Go to the overview →",
  callback: {
    processing: "Signing you in…",
    failed: "Couldn’t sign you in",
    backHome: "Go to the overview",
    tryAgain: "Sign in again",
    errors: {
      cancelled: "Sign-in wasn’t completed: it was canceled on the sign-in page, or this account isn’t allowed to sign in.",
      state: "This sign-in expired or was completed in another tab. Sign in again.",
      upstream: "The identity provider couldn’t complete this sign-in (unreachable, or it returned an error). Try again later.",
      disabled: "An admin disabled this account.",
      rejected: "This identity isn’t allowed to sign in to AtlHyper.",
      application: "Sign-in didn’t finish. Try again later.",
    },
  },
};
