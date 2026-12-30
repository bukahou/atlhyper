import type { FakeBackend } from "./backend";
import type { Handlers, RouteKey } from "./routes";

/** 一次换掉几个接口的回应 */
export function all(backend: FakeBackend, handlers: Handlers): void {
  for (const [key, handler] of Object.entries(handlers)) backend.on(key as RouteKey, handler as never);
}
