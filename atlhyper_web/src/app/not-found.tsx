import type { Metadata } from "next";
import { NotFoundView } from "@/ui/states/NotFoundView";

/** 没匹配上的地址：返回 404 状态码 */
export const metadata: Metadata = {
  title: "404 · AtlHyper",
};

export default function NotFound() {
  return <NotFoundView />;
}
