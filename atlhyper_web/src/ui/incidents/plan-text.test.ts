import { describe, expect, it } from "vitest";
import { changeText } from "./plan-text";

const copy = {
  scale: "把 {target} 的副本数改成 {n}",
  update_image: "把 {target} 的 {container} 换成镜像 {image}",
  restart: "滚动重启 {target}",
  set_resources: "把 {target} 的 {container} 的 {items}",
  rollback_image: "把 {target} 的 {container} 回到上一次的镜像 {image}",
  rollback_pending: "把 {target} 的 {container} 回到上一次的镜像",
  capture_profile: "抓一次 {service} 的{kind}剖析",
  item: "{part}{key}改成 {value}",
  itemSep: "、",
  parts: { requests: "请求", limits: "上限" },
  keys: { cpu: " CPU ", memory: "内存" },
};
const target = { kind: "Deployment" as const, namespace: "data", name: "db" };

describe("changeText", () => {
  it("按改动类型套模板", () => {
    expect(changeText({ kind: "scale", target, replicas: 3 }, copy)).toBe("把 data/db 的副本数改成 3");
    expect(changeText({ kind: "restart", target }, copy)).toBe("滚动重启 data/db");
    expect(changeText({ kind: "update_image", target, container: "app", image: "nginx:1.27" }, copy)).toBe("把 data/db 的 app 换成镜像 nginx:1.27");
    expect(changeText({ kind: "set_resources", target, container: "postgres", requests: { cpu: "500m" }, limits: { memory: "1Gi" } }, copy)).toBe(
      "把 data/db 的 postgres 的 请求 CPU 改成 500m、上限内存改成 1Gi",
    );
    expect(changeText({ kind: "rollback_image", target, container: "app", image: "app:v1" }, copy)).toBe("把 data/db 的 app 回到上一次的镜像 app:v1");
    expect(changeText({ kind: "rollback_image", target, container: "app" }, copy)).toBe("把 data/db 的 app 回到上一次的镜像");
    expect(changeText({ kind: "capture_profile", target, service: "db-api", profileKind: "goroutine" }, copy, { goroutine: "协程" })).toBe("抓一次 db-api 的协程剖析");
  });
});
