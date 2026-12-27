import { placeholderParams } from "@/lib/placeholder-params";
import { ErrorDetailPage } from "./_parts/ErrorDetailPage";

export const generateStaticParams = () => placeholderParams("fingerprint");

export default function Page() {
  return <ErrorDetailPage />;
}
