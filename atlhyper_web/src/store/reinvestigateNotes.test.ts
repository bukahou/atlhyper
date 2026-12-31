import { expect, it } from "vitest";
import type { UserInfo } from "@/types/auth";
import { useAuthStore } from "./authStore";
import { useReinvestigateNotes } from "./reinvestigateNotes";

const signIn = (username: string) => useAuthStore.setState({ user: { username } as UserInfo });

it("各起事件各留各的，交出去的那一条不留；换了人都不留", () => {
  signIn("alice");
  const { keep, drop } = useReinvestigateNotes.getState();
  keep("inc-1", "one");
  keep("inc-2", "two");
  drop("inc-1");
  expect(useReinvestigateNotes.getState().notes).toEqual({ "inc-2": "two" });
  signIn("bob");
  expect(useReinvestigateNotes.getState().notes).toEqual({});
});
