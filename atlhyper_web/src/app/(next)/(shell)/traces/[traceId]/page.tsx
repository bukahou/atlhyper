import { placeholderParams } from "@/lib/placeholder-params";
import { TraceDetailPage } from "./_parts/TraceDetailPage";

export const generateStaticParams = () => placeholderParams("traceId");

export default function Page() {
  return <TraceDetailPage />;
}
