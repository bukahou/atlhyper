import { describe, expect, it } from "vitest";
import { composeExample, dockerRunExample, firewallCommand, plainExample } from "./app-address";

const moved = { httpPort: 14318, grpcPort: 14317, dockerAddress: "172.18.0.1" };

describe("应用往哪里送", () => {
  it("端口与地址写那台机器上真的那个，容器里的不写 127.0.0.1", () => {
    expect(plainExample(moved)).toContain("http://127.0.0.1:14318");
    for (const text of [dockerRunExample(moved), composeExample(moved)]) {
      expect(text).toContain("http://host.docker.internal:14318");
      expect(text).toContain("host.docker.internal:host-gateway");
      expect(text).not.toContain("127.0.0.1");
    }
    expect(firewallCommand(moved)).toBe("sudo ufw allow proto tcp from 172.16.0.0/12 to 172.18.0.1 port 14317,14318");
  });
});
