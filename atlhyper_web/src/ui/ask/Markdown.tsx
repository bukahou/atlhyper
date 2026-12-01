"use client";

/**
 * 回答里的 Markdown（GFM：表格、列表、代码块）。不渲染原始 HTML（不启用 rehype-raw），模型输出里的 HTML 按文字显示。
 * 样式在 .ans 下（pages.css），跟随主题。
 */
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";

export function Markdown({ text }: { text: string }) {
  return (
    <div className="md">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        components={{
          a: ({ children, href }) => (
            <a href={href} target="_blank" rel="noopener noreferrer">
              {children}
            </a>
          ),
        }}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
}
