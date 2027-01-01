import { redirect } from "next/navigation";
import { paths } from "@/lib/paths";

export default function SettingsIndex() {
  redirect(paths.settings("notify"));
}
