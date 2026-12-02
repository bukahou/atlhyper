// 主题在首次绘制前就位：根布局的 <head> 里同步加载，按 localStorage 里选过的主题改 <html data-theme>。
// 存储键与 src/ui/theme-boot.ts 的 UI_THEME_STORAGE_KEY 同一个（src/ui/theme-boot.test.ts 执行本文件核对）。
(function () {
  try {
    var t = localStorage.getItem("atlhyper-ui-theme");
    document.documentElement.dataset.theme = t === "light" ? "light" : "dark";
  } catch (_e) {
    // 读不到 localStorage（隐私模式等）：留给页面的默认值
  }
})();
