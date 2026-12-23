/**
 * 页面上有没有还没保存的内容：人打过字或选过、现在还在页面上的输入框（清空了的不算），带输入的弹窗开着，或 AI 正在回答。
 * 分不清是不是筛选框：都算，宁可少刷新一次
 */
type Field = HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;

const touched = new Set<Field>();
let holds = 0;

function isField(x: EventTarget | null): x is Field {
  return x instanceof HTMLInputElement || x instanceof HTMLTextAreaElement || x instanceof HTMLSelectElement;
}

/** 开始记人动过哪些输入框；返回停止 */
export function trackInput(): () => void {
  const note = (e: Event) => void (isField(e.target) && touched.add(e.target));
  document.addEventListener("input", note, true);
  return () => {
    document.removeEventListener("input", note, true);
    touched.clear();
  };
}

/** 正在进行、刷新就会断掉的事（如 AI 正在回答）：开始时调用，结束时调用返回的函数 */
export function holdReload(): () => void {
  holds++;
  let released = false;
  return () => {
    if (!released) holds--;
    released = true;
  };
}

const OPEN_FORM = '[role="dialog"] :is(input, textarea, select, [role="switch"])';

export function hasUnsavedInput(): boolean {
  for (const field of touched) if (!field.isConnected) touched.delete(field);
  return holds > 0 || document.querySelector(OPEN_FORM) !== null || [...touched].some((f) => f.value !== "");
}
