import { describe, expect, it } from "vitest";
import { getTranslations } from "@/i18n";
import { namespaceText } from "./outside";

describe("外面的服务的命名空间", () => {
  it.each([
    ["_outside", "外面的机器"],
    ["_outside.shop", "shop（外面的机器）"],
    ["shop", "shop"],
    ["_outsider", "_outsider"],
    ["", ""],
  ])("%s → %s", (namespace, text) => expect(namespaceText(namespace, getTranslations("zh").ui.services)).toBe(text));
});
