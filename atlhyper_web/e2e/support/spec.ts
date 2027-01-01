/**
 * 按 api/openapi.yaml 核对假后端收发的内容：请求的地址、参数、请求体，回应的状态码与 JSON。
 * YAML 解析与 JSON Schema 校验用的是 openapi-typescript 自带的那两个库（从它那里解析出来，不另加依赖）。
 */
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";

type Schema = Record<string, unknown>;
interface Parameter {
  name: string;
  in: "query" | "path" | "header";
  required?: boolean;
  schema: Schema;
}
interface Operation {
  "x-permission"?: string;
  parameters?: Parameter[];
  requestBody?: { required?: boolean; content: Record<string, unknown> };
  responses: Record<string, { content?: Record<string, unknown> }>;
}
interface ValidationError {
  instancePath: string;
  message?: string;
  params: Record<string, unknown>;
}
type Validate = ((value: unknown) => boolean) & { errors?: ValidationError[] | null };

const openapiCore = createRequire(createRequire(require.resolve("openapi-typescript/package.json")).resolve("@redocly/openapi-core"));
const Ajv = openapiCore("@redocly/ajv").default;
const yaml = openapiCore("js-yaml") as { load: (text: string) => unknown };

const SPEC_FILE = path.resolve(__dirname, "../../../api/openapi.yaml");

/** OpenAPI 3.0 与 JSON Schema 写法不同的两处换成后者：nullable、布尔的 exclusiveMinimum */
function toJsonSchema(node: unknown): unknown {
  if (Array.isArray(node)) return node.map(toJsonSchema);
  if (typeof node !== "object" || node === null) return node;
  const out: Schema = Object.fromEntries(Object.entries(node).map(([k, v]) => [k, toJsonSchema(v)]));
  if (out.exclusiveMinimum === true) {
    out.exclusiveMinimum = out.minimum;
    delete out.minimum;
  }
  if (out.nullable !== true) return out;
  delete out.nullable;
  return { anyOf: [{ type: "null" }, out] };
}

const document = toJsonSchema(yaml.load(readFileSync(SPEC_FILE, "utf8"))) as {
  paths: Record<string, Record<string, Operation>>;
  components: { schemas: Record<string, Schema> };
};
const pathsInSpec = document.paths;

function resolveRef<T>(node: T): T {
  const ref = (node as { $ref?: string }).$ref;
  return ref ? (ref.slice(2).split("/").reduce<unknown>((o, key) => (o as Schema)[key], document) as T) : node;
}

const ajv = new Ajv({ strict: false, allErrors: true, validateFormats: true });
ajv.addFormat("date-time", (s: string) => /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)$/.test(s) && !Number.isNaN(Date.parse(s)));
ajv.addFormat("date", (s: string) => /^\d{4}-\d\d-\d\d$/.test(s));
for (const numeric of ["int32", "int64", "double", "float"]) ajv.addFormat(numeric, true);
ajv.addSchema(document, "spec");

const validators = new Map<string, Validate>();

/** 按规格里某个位置的 schema 校验；返回不符合的地方（空 = 符合） */
function check(pointer: string[], value: unknown): string[] {
  const ref = `spec#/${pointer.map((p) => encodeURIComponent(p.replace(/~/g, "~0").replace(/\//g, "~1"))).join("/")}`;
  let validate = validators.get(ref);
  if (!validate) {
    validate = ajv.compile({ $ref: ref }) as Validate;
    validators.set(ref, validate);
  }
  if (validate(value)) return [];
  return (validate.errors ?? []).map((e) => `${e.instancePath || "/"} ${e.message ?? ""} ${JSON.stringify(e.params)}`);
}

export interface MatchedRoute {
  /** 规格里的写法，如 "GET /api/v2/errors/{fingerprint}" */
  key: string;
  method: string;
  template: string;
  params: Record<string, string>;
}

const templates = Object.keys(pathsInSpec)
  .map((template) => ({
    template,
    names: [...template.matchAll(/\{([^}]+)\}/g)].map((m) => m[1]),
    pattern: new RegExp(`^${template.replace(/[.]/g, "\\.").replace(/\{[^}]+\}/g, "([^/]+)")}$`),
  }))
  // 写死的路径先于带参数的（/traces/operations 先于 /traces/{id}）
  .sort((a, b) => a.names.length - b.names.length);

export function matchRoute(method: string, pathname: string): MatchedRoute | null {
  for (const { template, names, pattern } of templates) {
    const hit = pattern.exec(pathname);
    if (!hit || !pathsInSpec[template][method.toLowerCase()]) continue;
    return { key: `${method} ${template}`, method: method.toLowerCase(), template, params: Object.fromEntries(names.map((n, i) => [n, decodeURIComponent(hit[i + 1])])) };
  }
  return null;
}

const operationOf = (route: MatchedRoute) => pathsInSpec[route.template][route.method];

/** 这个接口要的权限（public = 谁都能用） */
export function permissionOf(route: MatchedRoute): string {
  const need = operationOf(route)["x-permission"];
  if (!need) throw new Error(`规格里 ${route.key} 没写要什么权限`);
  return need;
}

const permissionSchema = document.components.schemas.Permission as { enum: string[]; "x-min-levels": Record<string, 0 | 1 | 2 | 3> };
/** 全部权限，照规格里的先后 */
export const PERMISSIONS = permissionSchema.enum;
/** 这个权限最低要几级 */
export const minLevelOf = (permission: string): 0 | 1 | 2 | 3 => permissionSchema["x-min-levels"][permission];

/** 页面发来的请求符不符合规格 */
export function checkRequest(route: MatchedRoute, query: URLSearchParams, body: unknown): string[] {
  const operation = operationOf(route);
  const declared = (operation.parameters ?? []).map(resolveRef).filter((p) => p.in === "query");
  const problems: string[] = [];
  for (const p of declared) if (p.required && !query.has(p.name)) problems.push(`缺少参数 ${p.name}`);
  for (const [name, raw] of query) {
    const p = declared.find((d) => d.name === name);
    if (!p) {
      problems.push(`规格里没有参数 ${name}`);
      continue;
    }
    const type = (resolveRef(p.schema) as { type?: string }).type;
    const value = type === "integer" || type === "number" ? Number(raw) : type === "boolean" ? { true: true, false: false }[raw] : raw;
    if (type !== "array" && !ajv.validate(refToSpec(p.schema), value)) problems.push(`参数 ${name}=${raw} 不符合规格`);
  }
  if (operation.requestBody && (operation.requestBody.required || body !== undefined)) {
    problems.push(...check(["paths", route.template, route.method, "requestBody", "content", "application/json", "schema"], body).map((e) => `请求体 ${e}`));
  }
  return problems;
}

/** 参数的 schema 单独拿出来编译时，里面的 #/components 要指回整份规格 */
function refToSpec(schema: Schema): Schema {
  return JSON.parse(JSON.stringify(schema).replaceAll('"#/', '"spec#/')) as Schema;
}

/** 假后端的回应符不符合规格 */
export function checkResponse(route: MatchedRoute, status: number, body: unknown): string[] {
  const declared = operationOf(route).responses[String(status)];
  if (!declared) return [`规格里没有状态码 ${status}`];
  if (!declared.content) return body === undefined ? [] : [`规格里 ${status} 没有内容`];
  return check(["paths", route.template, route.method, "responses", String(status), "content", "application/json", "schema"], body);
}

interface Limits extends Schema {
  description?: string;
  minimum?: number;
  maximum?: number;
  maxLength?: number;
  maxItems?: number;
  pattern?: string;
}

/** 规格里一种内容的某一项（可以为 null 的取不为 null 的那一种） */
export function propertyInSpec(schema: string, property: string): Limits {
  const found = (document.components.schemas[schema].properties as Record<string, Limits & { anyOf?: Limits[] }>)[property];
  return found.anyOf?.find((s) => s.type !== "null") ?? found;
}

/** 规格里一个读接口的某个参数 */
export function parameterInSpec(template: string, name: string): { description?: string; schema: Limits } {
  return (pathsInSpec[template].get.parameters ?? []).map(resolveRef).find((p) => p.name === name) as { description?: string; schema: Limits };
}

/** 规格里这个接口成功时的状态码 */
export function successStatusOf(route: MatchedRoute): number {
  return Number(Object.keys(operationOf(route).responses).find((code) => code.startsWith("2")));
}

/** 这几个枚举的取值就是给人看的名字（OpenTelemetry 的属性名），原样写在页面上 */
const NAMES_SHOWN_AS_IS = ["ConformanceKey"];

/** 规格里全部枚举取值中看得出是代码的（带下划线或点）；界面上该写成文字，不该原样出现 */
export function codesInSpec(): Set<string> {
  const codes = new Set<string>();
  const visit = (node: unknown) => {
    if (Array.isArray(node)) return node.forEach(visit);
    if (typeof node !== "object" || node === null) return;
    const { enum: values } = node as { enum?: unknown };
    if (Array.isArray(values)) for (const v of values) if (typeof v === "string" && /^[a-z0-9]+(?:[_.][a-z0-9]+)+$/i.test(v)) codes.add(v);
    Object.values(node).forEach(visit);
  };
  visit(document);
  for (const name of NAMES_SHOWN_AS_IS) for (const v of document.components.schemas[name].enum as string[]) codes.delete(v);
  return codes;
}
