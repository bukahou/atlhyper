/** 一组控件（星期几的七个按钮、时长与常用值）的标题、说明与填错的提示：里面不止一个控件，不能用 label 包着 */
import type { ReactNode } from "react";

export function FormGroup({ label, hint, error, children }: { label: string; hint?: ReactNode; error?: string; children: ReactNode }) {
  return (
    <div className="field" role="group" aria-label={label}>
      <span>{label}</span>
      {children}
      {error ? <small className="field-error" role="alert">{error}</small> : hint && <small>{hint}</small>}
    </div>
  );
}
