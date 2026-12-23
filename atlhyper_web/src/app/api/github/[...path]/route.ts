import { backendUrl } from "@/config/backend";
import { forwardToBackend } from "@/lib/backend-proxy";

export const dynamic = "force-dynamic";

/** /api/github/ 下的请求都转给后端 */
const forward = (request: Request) => forwardToBackend(request, backendUrl());

export { forward as DELETE, forward as GET, forward as HEAD, forward as OPTIONS, forward as PATCH, forward as POST, forward as PUT };
