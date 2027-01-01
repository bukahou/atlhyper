import { fill } from "@/lib/format/template";

/** 依赖图上一块的名字：库名是程序随机起的数据库写成「h2（随机库名 0a1b2c3d）」，其余原样 */
export const mapNodeName = (n: { name: string; randomDatabase?: { system: string; short: string } }, template: string): string => (n.randomDatabase ? fill(template, n.randomDatabase) : n.name);
