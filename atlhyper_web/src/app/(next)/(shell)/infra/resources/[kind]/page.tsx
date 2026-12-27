import { placeholderParams } from "@/lib/placeholder-params";
import { ResourcesPage } from "./_parts/ResourcesPage";

export const generateStaticParams = () => placeholderParams("kind");

export default function Page() {
  return <ResourcesPage />;
}
