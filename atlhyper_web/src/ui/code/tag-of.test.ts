import { describe, expect, it } from "vitest";
import { tagOf } from "./CodeChangesList";

describe("镜像的标签", () => {
  it("按摘要钉住的引用只取标签，不取摘要", () => {
    expect(tagOf("example/web:1.0-2c6be38@sha256:85ef0000")).toBe("1.0-2c6be38");
    expect(tagOf("registry.example.com:5000/team/web:dev-2c6be38")).toBe("dev-2c6be38");
  });
});
