import { placeholderParams } from "@/lib/placeholder-params";
import { ServiceDetailPage } from "./_parts/ServiceDetailPage";

export const generateStaticParams = () => placeholderParams("ns", "name");

export default function Page() {
  return <ServiceDetailPage />;
}
