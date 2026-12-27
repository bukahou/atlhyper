import { placeholderParams } from "@/lib/placeholder-params";
import { IncidentDetailPage } from "./_parts/IncidentDetailPage";

export const generateStaticParams = () => placeholderParams("id");

export default function Page() {
  return <IncidentDetailPage />;
}
