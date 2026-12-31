import { placeholderParams } from "@/lib/placeholder-params";
import { SystemPage } from "./_parts/SystemPage";

export const generateStaticParams = () => placeholderParams("kind", "ns", "name");

export default function Page() {
  return <SystemPage />;
}
