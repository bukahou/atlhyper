import { redirect } from "next/navigation";
import { paths } from "@/ui/paths";

export default function SettingsIndex() {
  redirect(paths.settings("notify"));
}
