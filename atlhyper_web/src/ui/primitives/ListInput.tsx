"use client";

/**
 * 多个值的输入（收件人、集群 ID）：回车或逗号加一项，点 ✕ 去掉。格式不对的不加，给出提示。
 */
import { useState } from "react";

export function ListInput({ values, onChange, placeholder, validate, invalidText, duplicateText, label }: { values: string[]; onChange: (v: string[]) => void; placeholder: string; validate?: (v: string) => boolean; invalidText: string; duplicateText: string; label: string }) {
  const [text, setText] = useState("");
  const [problem, setProblem] = useState("");
  const add = () => {
    const v = text.trim();
    if (!v) return;
    if (values.includes(v)) return setProblem(duplicateText);
    if (validate && !validate(v)) return setProblem(invalidText);
    onChange([...values, v]);
    setText("");
    setProblem("");
  };
  return (
    <div className="field">
      <div className="chips">
        {values.map((v) => (
          <button key={v} type="button" className="chip on" onClick={() => onChange(values.filter((x) => x !== v))} aria-label={`${label}: ${v} ✕`}>
            {v} ✕
          </button>
        ))}
      </div>
      <input
        className="input"
        value={text}
        placeholder={placeholder}
        aria-label={label}
        onChange={(e) => {
          setText(e.target.value);
          setProblem("");
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === ",") {
            e.preventDefault();
            add();
          }
        }}
        onBlur={add}
      />
      {problem && <small className="field-error">{problem}</small>}
    </div>
  );
}
