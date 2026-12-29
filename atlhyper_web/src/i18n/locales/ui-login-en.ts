/**
 * 登录页的英文文案。形状与 ui-login-zh.ts 相同。
 */
import type { loginZh } from "./ui-login-zh";

export const loginEn: typeof loginZh = {
  title: "Sign in",
  continueWith: "Sign in with {name}",
  unavailable: "{name} can’t be reached right now. The button comes back on its own once it can.",
  signInAgain: "From time to time you have to sign in with {name} again. You’ll come back to the page you were on.",
  signInAgainOtherWay: "The way you signed in last time was changed or removed, so sign in again. If you can’t get in, contact an admin.",
  or: "or",
  username: "Email or username",
  password: "Password",
  submit: "Sign in",
  firstOrForgot: "First time here, or forgot your password? →",
  forgotAskAdmin: "Forgot your password? Ask an admin.",
  lockedHint: "In a hurry? An admin can unlock it. Browsers that signed in before aren’t affected.",
  // 只写登录页和别处不一样的说法，其余的用 account.failures
  wrong: "Wrong email, username or password.",
  wrongWithLock: "Wrong email, username or password. From {attempts} wrong attempts in a row the account is locked for a while, longer each time, up to {minutes} min.",
  asGuest: "Continue as a guest without signing in →",
  signedIn: "Signed in as {name}",
  goOn: "Continue →",
  callback: {
    processing: "Signing you in…",
    failed: "Couldn’t sign you in",
    whichAccount: "Account used",
    backHome: "Go to the overview",
    tryAgain: "Sign in again",
    otherAccount: "Sign in with another account",
    withPassword: "Sign in with email and password",
    account: { named: "{name} account", any: "external account" },
    registeredAccount: { named: "a {name} account", any: "an external account" },
    errors: {
      cancelled: "Sign-in wasn’t completed: it was canceled on the sign-in page, or this account isn’t allowed to sign in.",
      state: "This sign-in is no longer valid: it took too long, was already used, or was opened in another browser. Sign in again.",
      upstream: "The identity provider couldn’t complete this sign-in (it returned an error). Try again later.",
      unavailable: "The identity provider can’t be reached right now. Try again later.",
      banned: "An admin disabled this account.",
      not_admitted: "The email of your {account} isn’t verified, so it can’t be used here. Verify it there, then sign in again. If that doesn’t help, contact an admin.",
      internal: "Sign-in didn’t finish. Try again later.",
      not_listed: "This email isn’t on the member list. Ask an admin to add it, then sign in again and you’re in.",
      registered_with_password: "This email is already registered with an email and password. Sign in that way. To switch to your {account}, ask an admin to choose “Have them register again”. If you are an admin yourself, another admin has to lower your level first.",
      registered_with_external: "This email is already registered with {registered}. Sign in with that one. To switch to your {account}, ask an admin to choose “Have them register again”. If you are an admin yourself, another admin has to lower your level first.",
      email_changed: "Your {account} has a new email, and it isn’t on the member list. You’ve been signed out everywhere and connected external programs are cut off. Ask an admin to add the new email, then sign in again to get back to your account.",
    },
    registeredWithAnother: "This email is already registered with another {provider} account. Sign in with that one. To switch to this one, ask an admin to choose “Have them register again”. If you are an admin yourself, another admin has to lower your level first.",
  },
};
