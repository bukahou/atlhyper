import { placeholderParams } from "@/lib/placeholder-params";
import { AskThreadPage } from "./_parts/AskThreadPage";

export const generateStaticParams = () => placeholderParams("id");

export default function Page() {
  return <AskThreadPage />;
}
