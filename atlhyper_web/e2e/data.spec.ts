/** 假数据本身符合规格（不开浏览器）：规格改了字段、取值范围而假数据没跟上时，这里先红 */
import { expect, test } from "@playwright/test";
import { defaultData } from "./data";
import { checkResponse, matchRoute, successStatusOf } from "./support/spec";

for (const [key, content] of Object.entries(defaultData)) {
  // 按请求算出来的内容在用到它的页面里核对
  if (typeof content === "function") continue;
  test(key, () => {
    const [method, path] = key.split(" ");
    const route = matchRoute(method, path.replace(/[{}]/g, ""))!;
    expect(checkResponse(route, successStatusOf(route), content)).toEqual([]);
  });
}

test("核对本身有效：多一个字段、少一个字段、取值不在清单里都不算符合", () => {
  const route = matchRoute("GET", "/api/v2/ai/conversations")!;
  const good = { conversations: [], retentionDays: 30, chatReady: true };
  const { chatReady: _chatReady, ...missing } = good;
  expect(checkResponse(route, 200, good)).toEqual([]);
  expect(checkResponse(route, 200, { ...good, extra: 1 })).toHaveLength(1);
  expect(checkResponse(route, 200, missing)).toHaveLength(1);
  expect(checkResponse(route, 200, { ...good, chatReady: "yes" })).toHaveLength(1);
  expect(checkResponse(route, 418, {})).toHaveLength(1);
});
