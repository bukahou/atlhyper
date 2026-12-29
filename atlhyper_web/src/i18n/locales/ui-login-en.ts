/**
 * 登录页的英文文案。形状与 ui-login-zh.ts 相同。
 */
import type { loginZh } from "./ui-login-zh";

export const loginEn: typeof loginZh = {
  title: "Sign in",
  desc: "Once you sign in and an admin gives you access, you can read logs, open single traces and ask AtlHyper questions.",
  continueWith: "Sign in with {name}",
  unavailable: "{name} can’t be reached right now. The button comes back on its own once it can.",
  signInAgain: "From time to time you have to sign in with {name} again. You’ll come back to the page you were on.",
  signInAgainOtherWay: "The way you signed in last time was changed or removed, so sign in again. If you can’t get in, contact an admin.",
  firstTime: "The first time, this sends a request. You get in once an admin approves it.",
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
    titles: { applied: "Request sent", awaiting_approval: "Not approved yet", rejected: "Your request was not approved" },
    whichAccount: "Account used",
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
      applied: "An admin has to approve it. Once they do, sign in again with this account and you’re in.",
      awaiting_approval: "An admin hasn’t handled your request yet. Once they approve it, sign in again with this account. In a hurry? Contact an admin.",
      rejected: "Contact an admin.",
      too_many_applicants: "Too many people are waiting for approval, so this request wasn’t recorded. Try again later or contact an admin.",
    },
  },
};
