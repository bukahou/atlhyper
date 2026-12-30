import { describe, expect, it } from "vitest";
import type { EnvironmentGroup } from "@/api/service-directory";
import { chosenEnv, groupOfEnv, parseRemembered } from "./env-choice";

const env = (group: string, ...names: string[]): EnvironmentGroup => ({ group, names, services: 1, openIncidents: 0 });
const directory = (...environments: EnvironmentGroup[]) => ({ environments, production: "production" });
const three = directory(env("production", "", "prod"), env("dev", "dev"), env("next", "next"));

describe("chosenEnv", () => {
  it("没选过看正式；没有正式的集群看全部", () => {
    expect(chosenEnv(three, undefined, null)).toBe("production");
    expect(chosenEnv(directory(env("dev", "dev"), env("next", "next")), undefined, null)).toBe("");
  });
  it("记着的照记着的，「全部」也算选过；那一组不在了就当没选过", () => {
    expect(chosenEnv(three, "dev", null)).toBe("dev");
    expect(chosenEnv(three, "", null)).toBe("");
    expect(chosenEnv(three, "gone", null)).toBe("production");
  });
  it("链接里带的盖过记着的：按环境名找它那一组", () => {
    expect(chosenEnv(three, "dev", "prod")).toBe("production");
    expect(chosenEnv(three, "dev", "")).toBe("production");
    expect(chosenEnv(three, "dev", "never-seen")).toBe("");
  });
  it("只有一组环境：不筛", () => {
    expect(chosenEnv(directory(env("dev", "dev")), "dev", "dev")).toBe("");
  });
});

describe("groupOfEnv", () => {
  it("没有写环境的在两组里都有：说不准，看全部", () => {
    expect(groupOfEnv([env("production", ""), env("dev", "", "dev")], "")).toBe("");
  });
});

describe("parseRemembered", () => {
  it("坏了的、别的样子的当没记过", () => {
    expect(parseRemembered("{")).toEqual({});
    expect(parseRemembered('["dev"]')).toEqual({ 0: "dev" });
    expect(parseRemembered('{"c1":"dev","c2":3}')).toEqual({ c1: "dev" });
  });
});
