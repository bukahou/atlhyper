import { placeholderParams } from "@/lib/placeholder-params";
import { AICallPage } from "./_parts/AICallPage";

export const generateStaticParams = () => placeholderParams("traceId", "spanId");

export default function Page() {
  return <AICallPage />;
}
