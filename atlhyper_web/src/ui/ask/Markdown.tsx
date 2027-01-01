"use client";

/**
 * 回答里的 Markdown（GFM：表格、列表、代码块）。不渲染原始 HTML（不启用 rehype-raw），模型输出里的 HTML 按文字显示。
 * 回答可能带着日志、提交说明里别人写的地址：图片一律不加载（一加载就会去请求那个地址），站外链接不能点，都写成文字并把地址露出来；站内链接照常。
 * 样式在 .ans 下（pages.css），跟随主题。
 */
import type { ReactNode } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { isInternalPath } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";

/** 名字就是地址本身：直接写的网址解析后会转码（后面紧跟的中文、日文也算进去）、补上 http:// 或 mailto: */
function namesItself(name: ReactNode, address: string): boolean {
  let readable = address;
  try {
    readable = decodeURI(address);
  } catch {
    // 转码不完整的照原样比
  }
  return [address, readable].some((a) => name === a || name === a.replace(/^(http:\/\/|mailto:)/, ""));
}

/** 站外的地址：写成文字。名字与地址相同（直接写的网址）或没有地址（页内锚点、不认的协议）时只写名字 */
function OutsideAddress({ name, address }: { name: ReactNode; address: string }) {
  const shown = address && !address.startsWith("#") && !namesItself(name, address);
  return (
    <span>
      {name}
      {shown && <> <span className="mono mut">{address}</span></>}
    </span>
  );
}

export function Markdown({ text }: { text: string }) {
  return (
    <div className="md">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        components={{
          a: ({ children, href = "" }) => (isInternalPath(href) ? <UiLink href={href} prefetch={false}>{children}</UiLink> : <OutsideAddress name={children} address={href} />),
          img: ({ alt, src }) => <OutsideAddress name={alt} address={typeof src === "string" ? src : ""} />,
        }}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
}
