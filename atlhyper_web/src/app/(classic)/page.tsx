import { redirect } from "next/navigation";

// 首页进新界面；旧界面不引用新界面的代码（引用边界测试），地址写在这里，随旧界面一起删
export default function Home() {
  redirect("/next");
}
