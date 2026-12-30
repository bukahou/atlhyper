import { placeholderParams } from "@/lib/placeholder-params";
import { MachinePage } from "./_parts/MachinePage";

export const generateStaticParams = () => placeholderParams("name");

export default function Page() {
  return <MachinePage />;
}
