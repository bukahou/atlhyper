/**
 * 环境体检里「怎么开」的说明在哪里：说明书按语言各一份，锚点是各自的标题（测试核对标题还在）。
 */
import type { Language } from "@/types/common";
import type { EnvironmentLink } from "@/types/environment";

/** 说明书跟着代码走：装的是哪个分支的安装包，就看哪个分支的。v4 的安装包现在在 dev 分支 */
const REPO = "https://github.com/bukahou/atlhyper/blob/dev";

export const README: Record<Language, string> = { en: "README.md", zh: "docs/static/readme/README_zh.md", ja: "docs/static/readme/README_ja.md" };

/** 各说明在说明书里的标题；metrics-server 是别人的 */
export const HEADINGS: Record<Exclude<EnvironmentLink, "metrics_server">, Record<Language, string>> = {
  connect_apps: { en: "Send data from your applications", zh: "接上应用", ja: "アプリからデータを送る" },
  container_logs: { en: "Collect the logs of containers", zh: "收容器的日志", ja: "コンテナのログを集める" },
  ingress: { en: "Requests at the ingress", zh: "入口的请求", ja: "入口のリクエスト" },
  upgrade: { en: "Upgrade", zh: "升级", ja: "アップグレード" },
  troubleshooting: { en: "When something is wrong", zh: "出了问题看哪里", ja: "うまく動かないとき" },
};

/** GitHub 从标题生成的锚点：小写，空格换成连字符，标点去掉 */
export const anchorOf = (heading: string): string => heading.toLowerCase().replace(/[^\p{L}\p{N}\s_-]/gu, "").replace(/\s/g, "-");

export function environmentLink(link: EnvironmentLink, language: Language): string {
  if (link === "metrics_server") return "https://github.com/kubernetes-sigs/metrics-server#installation";
  return `${REPO}/${README[language]}#${encodeURIComponent(anchorOf(HEADINGS[link][language]))}`;
}
