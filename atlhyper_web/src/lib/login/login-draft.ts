/** 登录页上已经填了的邮箱，点「忘了密码」过去时不用再填一遍。只在内存里，刷新就没有 */
let typed = "";

export const loginDraft = {
  keep: (loginName: string): void => {
    typed = loginName.includes("@") ? loginName.trim() : "";
  },
  email: (): string => typed,
};
