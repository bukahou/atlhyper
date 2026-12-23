/** 另起一份构建好的网页服务，连自己给的后端（用例默认的那一份连不上后端，也开着设计规范页） */
import { spawn, type ChildProcess } from "node:child_process";
import { once } from "node:events";
import { createServer, type RequestListener, type Server } from "node:http";
import type { AddressInfo } from "node:net";

export interface WebServer {
  url: string;
  stop: () => Promise<void>;
}

const NEXT_START = ["node_modules/.bin/next", "start", "-H", "127.0.0.1", "-p", "0"];
/** 镜像里跑的是这一份（deploy/docker/Dockerfile.web） */
const STANDALONE = [".next/standalone/server.js"];

function launch(args: string[], env: Record<string, string>): ChildProcess {
  const { API_URL: _url, KIT_PAGE: _kit, ...inherited } = process.env;
  return spawn(process.execPath, args, {
    env: { ...inherited, ...env, HOSTNAME: "127.0.0.1", PORT: "0", NEXT_TELEMETRY_DISABLED: "1" } as unknown as NodeJS.ProcessEnv,
    stdio: ["ignore", "pipe", "pipe"],
  });
}

/** 起一份网页服务，后端按 handle 回应 */
export async function startWebServer(handle: RequestListener): Promise<WebServer> {
  const backend: Server = createServer(handle);
  backend.listen(0, "127.0.0.1");
  await once(backend, "listening");
  const web = launch(NEXT_START, { API_URL: `http://127.0.0.1:${(backend.address() as AddressInfo).port}` });
  const url = await new Promise<string>((resolve, reject) => {
    let output = "";
    const read = (chunk: Buffer) => {
      output += chunk;
      const address = output.match(/http:\/\/127\.0\.0\.1:\d+/)?.[0];
      if (address && output.includes("Ready")) resolve(address);
    };
    web.stdout!.on("data", read);
    web.stderr!.on("data", read);
    web.on("exit", (code) => reject(new Error(`网页服务退出（${code}）：${output}`)));
  });
  return {
    url,
    stop: async () => {
      web.removeAllListeners("exit");
      web.kill();
      await once(web, "exit");
      backend.closeAllConnections();
      backend.close();
    },
  };
}

/** 镜像里跑的那一份按这样的环境变量启动：退出码与输出；limitMs 内没退出时停掉它，退出码为 null */
export async function startStandalone(env: Record<string, string>, limitMs = 10_000): Promise<{ code: number | null; output: string }> {
  const web = launch(STANDALONE, env);
  let output = "";
  for (const stream of [web.stdout!, web.stderr!]) stream.on("data", (chunk: Buffer) => (output += chunk));
  const timer = setTimeout(() => web.kill("SIGKILL"), limitMs);
  const [code] = (await once(web, "exit")) as [number | null];
  clearTimeout(timer);
  return { code, output };
}
