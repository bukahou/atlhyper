"use client";

/**
 * 根布局本身抛错时的兜底。
 *
 * 它会替换整个根布局，所以拿不到主题与语言的 Provider：
 * 不用主题变量；语言直接读存着的偏好（没选过按浏览器），字在 ROOT_TEXTS。
 */
import { useSyncExternalStore } from "react";
import { HTML_LANG, languagePreferenceStore } from "@/i18n/language-preference";
import { ROOT_TEXTS } from "@/i18n/locales/root-texts";

export default function GlobalError({ reset }: { error: Error & { digest?: string }; reset: () => void }) {
  const language = useSyncExternalStore(languagePreferenceStore.subscribe, languagePreferenceStore.getSnapshot, languagePreferenceStore.getServerSnapshot);
  const s = ROOT_TEXTS[language];
  return (
    <html lang={HTML_LANG[language]}>
      <body
        style={{
          margin: 0,
          minHeight: "100vh",
          display: "flex",
          flexDirection: "column",
          alignItems: "center",
          justifyContent: "center",
          gap: "16px",
          fontFamily: "system-ui, sans-serif",
          background: "#0f172a",
          color: "#e2e8f0",
        }}
      >
        <h2 style={{ margin: 0, fontSize: "20px" }}>{s.crashed}</h2>
        <button
          onClick={reset}
          style={{
            padding: "10px 20px",
            borderRadius: "8px",
            border: "none",
            background: "#14b8a6",
            color: "#fff",
            fontSize: "14px",
            cursor: "pointer",
          }}
        >
          {s.retry}
        </button>
      </body>
    </html>
  );
}
