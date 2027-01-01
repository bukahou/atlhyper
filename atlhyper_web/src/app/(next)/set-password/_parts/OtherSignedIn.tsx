"use client";

/** 这个浏览器现在登录着的是另一个人：设好之后会换掉，先说一声 */
import { useI18n } from "@/i18n/context";
import { sameEmail } from "@/lib/members/member-input";
import { useAuthStore } from "@/store/authStore";
import { fill } from "@/lib/format/template";
import { Note } from "@/ui/primitives/layout";

export function OtherSignedIn({ loginName }: { loginName: string }) {
  const { t } = useI18n();
  const user = useAuthStore((s) => s.user);
  if (!user || user.username === loginName || sameEmail(user.email, loginName)) return null;
  return <Note tone="warn">{fill(t.ui.account.setup.otherSignedIn, { name: user.name })}</Note>;
}
