/**
 * 把页面的接口请求转给后端：方法、路径、查询串、请求体、请求头照原样，回应边收边转。
 *
 * 在路由处理函数里自己转，不用 NextResponse.rewrite：它会把后端的地址写进给浏览器的响应头（x-middleware-rewrite），
 * 而且开着压缩时会把流式回答攒到最后才发出去。
 */

/** 只管一段连接的头，不往下一段带（RFC 9110 7.6.1）；host 由目标地址定，expect 已由前一段处理 */
const HOP_BY_HOP = ["connection", "keep-alive", "proxy-authenticate", "proxy-authorization", "te", "trailer", "transfer-encoding", "upgrade", "host", "expect"];

/** 后端这么久还没开始回应就不等了：经指令通道的查询最多等 Agent 30 秒，后端普通接口的写超时是 60 秒 */
const RESPONSE_START_TIMEOUT_MS = 120_000;

function endToEnd(headers: Headers): Headers {
  const kept = new Headers(headers);
  for (const name of HOP_BY_HOP) kept.delete(name);
  return kept;
}

/** 小于这么多字节的不压缩（省不了多少） */
const COMPRESS_FROM_BYTES = 1024;

/** 要不要压缩：浏览器收 gzip、内容是文字、不是流式回答（压缩会把几句攒成一块再发）。Next 自带的压缩不管路由处理函数的回应 */
function shouldCompress(request: Request, upstream: Response): boolean {
  if (!upstream.body || !/\bgzip\b/.test(request.headers.get("accept-encoding") ?? "")) return false;
  const type = upstream.headers.get("content-type") ?? "";
  if (type.startsWith("text/event-stream") || !/^text\/|json/.test(type)) return false;
  return Number(upstream.headers.get("content-length") ?? COMPRESS_FROM_BYTES) >= COMPRESS_FROM_BYTES;
}

/** 后端的回应 → 给浏览器的回应：正文照流转（需要时压缩），长度与编码两个头按实际发出去的写 */
function toBrowser(request: Request, upstream: Response): Response {
  const headers = endToEnd(upstream.headers);
  if (headers.has("content-encoding")) {
    // 取回来时已经解压
    headers.delete("content-encoding");
    headers.delete("content-length");
  }
  let body = upstream.body;
  if (body && shouldCompress(request, upstream)) {
    body = body.pipeThrough(new CompressionStream("gzip") as ReadableWritablePair<Uint8Array<ArrayBuffer>, Uint8Array<ArrayBuffer>>);
    headers.set("content-encoding", "gzip");
    headers.append("vary", "accept-encoding");
    headers.delete("content-length");
  }
  return new Response(body, { status: upstream.status, statusText: upstream.statusText, headers });
}

export async function forwardToBackend(request: Request, backend: string, startTimeoutMs = RESPONSE_START_TIMEOUT_MS): Promise<Response> {
  const { pathname, search } = new URL(request.url);
  const tooSlow = new AbortController();
  const timer = setTimeout(() => tooSlow.abort(), startTimeoutMs);
  const init: RequestInit & { duplex: "half" } = {
    method: request.method,
    headers: endToEnd(request.headers),
    body: request.body,
    duplex: "half", // 请求体也是边收边转
    redirect: "manual", // 登录的跳转交给浏览器自己走
    cache: "no-store",
    signal: AbortSignal.any([request.signal, tooSlow.signal]), // 浏览器断开时后端那边也停下
  };
  try {
    return toBrowser(request, await fetch(new URL(pathname + search, backend), init));
  } catch (error) {
    // 页面按「前面的代理写的 502」认作连不上后端（lib/connection.ts）。日志只写路径：查询串里可能有凭据
    if (!request.signal.aborted) console.error(`转给后端失败：${request.method} ${pathname}`, error);
    return new Response("Bad Gateway", { status: 502, headers: { "Content-Type": "text/plain" } });
  } finally {
    clearTimeout(timer);
  }
}
