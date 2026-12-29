/**
 * 假后端每个接口该回什么的类型，由规格生成的 api.gen.ts 推出来：规格改了，假数据先在 tsc 里报错。
 */
import type { components, paths } from "@/types/api.gen";

export type Schemas = components["schemas"];

type Method = "get" | "post" | "put" | "delete";
type JsonBody<R> = R extends { content: { "application/json": infer B } } ? B : undefined;
type Success<O> = O extends { responses: infer R } ? { [C in keyof R]: C extends 200 | 201 | 202 | 204 ? JsonBody<R[C]> : never }[keyof R] : never;
type RequestBody<O> = O extends { requestBody: { content: { "application/json": infer B } } } ? B : undefined;
type OperationAt<P extends keyof paths, M extends Method> = paths[P][M];

/** "GET /api/v2/errors/{fingerprint}" 这样的写法；只列规格里有的 */
export type RouteKey = { [P in keyof paths & string]: { [M in Method]: OperationAt<P, M> extends { responses: unknown } ? `${Uppercase<M>} ${P}` : never }[Method] }[keyof paths & string];

type Split<K extends RouteKey> = K extends `${infer U} ${infer P extends keyof paths & string}` ? OperationAt<P, Lowercase<U> & Method> : never;
export type ReplyOf<K extends RouteKey> = Success<Split<K>>;
export type BodyOf<K extends RouteKey> = RequestBody<Split<K>>;

export interface FakeRequest<K extends RouteKey = RouteKey> {
  params: Record<string, string>;
  query: URLSearchParams;
  body: BodyOf<K>;
}

/** 回一个失败：状态码与规格里的错误内容 */
export class Failure {
  constructor(
    readonly status: number,
    readonly body: Schemas["ViewError"] | Schemas["ErrorResponse"] | Schemas["ObserveFailureResponse"] | Schemas["FieldError"] | Schemas["LoginFailure"] | Schemas["ReauthFailure"] | Schemas["SessionEndedFailure"] | Schemas["MemberProtectedFailure"] | Schemas["PreapprovalFailure"],
  ) {}
}

/** 别的版本的主控回的：成功，但样子和这一版的规格对不上（不按规格核对） */
export class OtherVersion {
  constructor(readonly body: unknown) {}
}

/** 没答成：程序出错、网关替它回的那种 500，不在规格里写着的（不按规格核对） */
export class Broken {}

type Reply<K extends RouteKey> = ReplyOf<K> | Failure | OtherVersion | Broken;
export type Handler<K extends RouteKey> = ReplyOf<K> | ((request: FakeRequest<K>) => Reply<K> | Promise<Reply<K>>);
export type Handlers = { [K in RouteKey]?: Handler<K> };
