import { notFound } from "next/navigation";

// 两套根布局并存时没有全站的 not-found：没匹配上的地址落到这里，交给本组的 not-found
export default function Missing() {
  notFound();
}
