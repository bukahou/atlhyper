/**
 * 表头里能点的列名：点了按这一列排（排序由后端做，这里只把选中的键交回去）。选中的列加粗并带 ↓。
 */
"use client";

export function SortHeader<K extends string>({ label, sortKey, current, onSort, hint }: { label: string; sortKey: K; current: K; onSort: (key: K) => void; hint: string }) {
  const on = sortKey === current;
  return (
    <button type="button" className={`thsort${on ? " on" : ""}`} aria-pressed={on} title={hint} onClick={() => onSort(sortKey)}>
      {label}
      {on ? " ↓" : ""}
    </button>
  );
}
