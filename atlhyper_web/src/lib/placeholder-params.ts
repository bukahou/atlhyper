/**
 * 带参数的页面（app 下的 [id]、[ns]/[name] 这些）导出成静态文件时用的占位值。
 *
 * 参数的真值导出时还不知道：每个这样的页面只导出一份，参数的位置写成 __参数名__。
 * 主控收到地址后找到这一份，把占位换成地址里的值再发（atlhyper_master/api/webui/params.go）。
 * page.tsx 里要自己写一个组件把页面包一层：直接把 "use client" 的组件当默认导出，Next 不理会 generateStaticParams。
 */
export function placeholderParams<Name extends string>(...names: Name[]): Record<Name, string>[] {
  return [Object.fromEntries(names.map((name) => [name, `__${name}__`])) as Record<Name, string>];
}
