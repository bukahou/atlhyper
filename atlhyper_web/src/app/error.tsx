"use client";

/** 整页画不出来时：外壳还在的留着外壳，内容换成「没取到」，换版后自己恢复（见 ui/states/BlockBoundary） */
import { Card } from "@/ui/primitives/layout";
import { Unreadable } from "@/ui/states/BlockBoundary";

export default function PageError({ reset }: { reset: () => void }) {
  return (
    <main className="content">
      <Card className="c12">
        <Unreadable retry={reset} />
      </Card>
    </main>
  );
}
