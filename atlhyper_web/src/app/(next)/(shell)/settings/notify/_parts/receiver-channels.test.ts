/**
 * 通知渠道：规格里有哪几种，页面就要每种各有一份（叫什么、表单里填什么、清单里写什么），
 * 别处 ⛔ 不按名字分「是 Slack，否则当邮件」，多出一种时会被悄悄当成邮件。
 */
import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { propertyInSpec } from "../../../../../../../e2e/support/spec";
import { RECEIVER_CHANNELS } from "./receiver-channels";

const src = path.resolve(__dirname, "../../../../../..");
const inSpec = propertyInSpec("NotifyReceiver", "type").enum as string[];

const filesIn = (dir: string): string[] =>
  readdirSync(path.join(src, dir), { recursive: true, encoding: "utf8" })
    .filter((f) => /\.tsx?$/.test(f) && !/\.test\.tsx?$/.test(f))
    .map((f) => path.join(dir, f));

describe("通知渠道", () => {
  it("规格里的每一种都有一份，没有多出来的", () => {
    expect(inSpec.length).toBeGreaterThan(1);
    expect(Object.keys(RECEIVER_CHANNELS).sort()).toEqual([...inSpec].sort());
  });

  it("没有拿渠道名做比较的分支", () => {
    const compares = new RegExp(`[!=]==?\\s*["'](${inSpec.join("|")})["']`);
    expect(compares.test('r.type === "slack" ? a : b')).toBe(true);
    const files = ["lib/notify", "queries", "ui", "app/(next)/(shell)/settings/notify"].flatMap(filesIn);
    expect(files.length).toBeGreaterThan(100);
    expect(files.filter((f) => compares.test(readFileSync(path.join(src, f), "utf8")))).toEqual([]);
  });
});
