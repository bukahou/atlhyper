/**
 * 迷你曲线的几何（纯函数）：值 → SVG 路径。上下留一点余量，平的线画在中间。
 */
export interface SparkGeometry {
  line: string;
  area: string;
  /** 末点（画圆点用） */
  end: { x: number; y: number };
}

export function sparkGeometry(values: number[], width = 120, height = 28): SparkGeometry | null {
  const vs = values.filter((v) => Number.isFinite(v));
  if (vs.length < 2) return null;
  const max = Math.max(...vs);
  const min = Math.min(...vs);
  const pad = (max - min) * 0.12 || 1;
  const y = (v: number) => height - 2 - ((v - min + pad) / (max - min + pad * 2)) * (height - 4);
  const pts = vs.map((v, i) => [(i / (vs.length - 1)) * width, y(v)] as const);
  const line = "M" + pts.map(([x, py]) => `${x.toFixed(1)},${py.toFixed(1)}`).join("L");
  const [ex, ey] = pts[pts.length - 1];
  return { line, area: `${line}L${width},${height}L0,${height}Z`, end: { x: ex, y: ey } };
}
