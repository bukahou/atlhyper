import { placeholderParams } from "@/lib/placeholder-params";
import { NodePage } from "./_parts/NodePage";

export const generateStaticParams = () => placeholderParams("name");

export default function Page() {
  return <NodePage />;
}
