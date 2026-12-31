/**
 * 新界面用到的图标：线条图标用 lucide-react，AtlHyper 的星形自绘（设计稿里的 spark）。
 * 名字与设计稿原型里的图标名一致，页面只按名字取。
 */
import {
  AlignLeft, ArrowUp, BarChart3, Bell, Box, Check, CircleQuestionMark, ChevronLeft, ChevronRight, ChevronsUpDown, CircleX, Clock, Copy, Cpu, Database,
  FileText, Gauge, Globe, HardDrive, History, Info, KeyRound, Layers, LayoutGrid, List, ListTree, Lock, Menu, Plus, Search, Server,
  Share2, SlidersHorizontal, TriangleAlert, User, Users, X, type LucideIcon,
} from "lucide-react";

const LUCIDE = {
  home: LayoutGrid, alert: TriangleAlert, svc: Layers, server: Server, logs: AlignLeft, trace: ListTree, gauge: Gauge,
  set: SlidersHorizontal, search: Search, updown: ChevronsUpDown, up: ArrowUp, check: Check, question: CircleQuestionMark, bell: Bell, lock: Lock,
  x: X, clock: Clock, left: ChevronLeft, right: ChevronRight, plus: Plus, users: Users, key: KeyRound, list: List,
  graph: Share2, menu: Menu, copy: Copy, info: Info, err: CircleX, chip: Cpu, globe: Globe, flame: BarChart3,
  user: User, doc: FileText, history: History, box: Box, disk: HardDrive, database: Database,
} satisfies Record<string, LucideIcon>;

export type IconName = keyof typeof LUCIDE | "spark";

export function Icon({ name, className }: { name: IconName; className?: string }) {
  const cls = `ic${className ? ` ${className}` : ""}`;
  if (name === "spark") {
    return (
      <svg className={cls} viewBox="0 0 24 24" aria-hidden="true">
        <path d="M12 2.5c.7 5.6 3.4 8.3 9 9-5.6.7-8.3 3.4-9 9-.7-5.6-3.4-8.3-9-9 5.6-.7 8.3-3.4 9-9z" fill="currentColor" stroke="none" />
      </svg>
    );
  }
  const Lucide = LUCIDE[name];
  return <Lucide className={cls} aria-hidden="true" strokeWidth={1.7} />;
}
