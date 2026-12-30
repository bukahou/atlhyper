/**
 * 服务是谁、哪个环境的中文文案：图标旁的名字、最上面选环境的那一排。日文在 ui-identity-ja.ts，英文在 ui-identity-en.ts。
 */
export const identityZh = {
  app: "应用：{app}",
  environment: "环境：{env}",
  unlabeled: "没有写环境",
  unlabeledHint: "这个服务没有写它在哪个环境，按命名空间的名字认的：结尾没有 dev、test 这类词就算正式",
  noApp: "没有写是哪个应用",
  outside: "外面的机器",
  /** 环境那一排：键是后端给的组，没列的写它自己的名字 */
  groups: { production: "正式", dev: "开发", test: "测试", staging: "预发布", next: "next", preview: "预览", canary: "灰度", sandbox: "沙盒" } as Record<string, string>,
  all: "全部",
  pick: "看哪个环境",
  open: "{env}有 {n} 起没好的事件",
  notHere: "这一页不分环境",
  everyEnv: "这一页一直列全部环境",
  failed: "环境没取到，先列全部",
};
