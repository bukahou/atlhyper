/**
 * 编译期核对：规格生成的通知设置类型能当手写类型用（后端改了字段而这边没跟上时类型检查不过）。只有类型，不进打包。
 */
import type { components } from "./api.gen";
import type { NotifyPolicy, NotifyRule, NotifyRuleMatchResult, NotifySilence, NotifySMTP } from "./notify";

type S = components["schemas"];

export const notifyPolicyFromSpec = (x: S["NotifyPolicy"]): NotifyPolicy => x;
export const notifySMTPFromSpec = (x: S["NotifySMTP"]): NotifySMTP => x;
export const notifyRuleFromSpec = (x: S["NotifyRule"]): NotifyRule => x;
export const notifySilenceFromSpec = (x: S["NotifySilence"]): NotifySilence => x;
export const notifyMatchFromSpec = (x: S["NotifyRuleMatchResult"]): NotifyRuleMatchResult => x;
