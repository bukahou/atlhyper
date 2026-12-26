import { NextResponse } from "next/server";
import { env } from "@/config/env";

/** 现在提供网页的是哪一版（与镜像标签一致）：开着的旧网页认不出回应时来问，不一样就该刷新了 */
export const dynamic = "force-dynamic";

export function GET() {
  return NextResponse.json({ version: env.appVersion }, { headers: { "Cache-Control": "no-store" } });
}
