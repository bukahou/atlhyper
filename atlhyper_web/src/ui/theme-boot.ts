/**
 * 主题在首次绘制前就位：根布局的 <head> 里同步加载 public/theme-boot.js，按 localStorage 里选过的主题改 <html data-theme>，
 * 浅色用户打开时不再先闪一下深色。脚本放在静态文件里，不往页面里注入 HTML。
 * 这里不是客户端模块，服务端布局也能读到值；脚本里的存储键由 theme-boot.test.ts 核对与这里一致。
 */
export const UI_THEME_STORAGE_KEY = "atlhyper-ui-theme";

export const THEME_BOOT_SRC = "/theme-boot.js";
