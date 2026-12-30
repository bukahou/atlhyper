import { describe, expect, it } from "vitest";
import { installCommand, readMasterAddress, updateCommand } from "./machine-command";

describe("命令里的地址", () => {
  it.each([
    ["https://atlhyper.example.com", "https://atlhyper.example.com", null, false],
    [" https://atlhyper.example.com/ ", "https://atlhyper.example.com", null, false],
    ["http://192.0.2.10:30080/", "http://192.0.2.10:30080", null, true],
    ["https://example.com/infra?open=x#a", "https://example.com", null, false],
    ["https://example.com/$(reboot)", "https://example.com", null, false],
    ["http://localhost:8080", "http://localhost:8080", "own_computer", true],
    ["http://127.0.0.1:8080", "http://127.0.0.1:8080", "own_computer", true],
    ["http://[::1]:8080", "http://[::1]:8080", "own_computer", true],
    ["http://[2001:db8::1]:8080", "http://[2001:db8::1]:8080", null, true],
    ["https://127.0.0.1.example.com", "https://127.0.0.1.example.com", null, false],
  ])("%s", (text, url, problem, plain) => {
    expect(readMasterAddress(text)).toEqual({ url, problem, plain });
  });

  it.each(["", "atlhyper.example.com", "ftp://example.com", "https://", "https://a:b@example.com", "https://$(reboot)", "https://a;b", "https://a'b"])("认不出、或放进命令行不安全的不要：%s", (text) => {
    expect(readMasterAddress(text)).toEqual({ url: "", problem: "invalid", plain: false });
  });
});

describe("命令", () => {
  it("先存成文件再跑", () => {
    expect(installCommand("https://atlhyper.example.com", "atlm_placeholder")).toBe(
      "curl -fsSLo atlhyper-machine.sh https://atlhyper.example.com/machines/install.sh && sudo sh atlhyper-machine.sh --to https://atlhyper.example.com --token atlm_placeholder",
    );
  });
  it("再跑一次的不带令牌", () => {
    expect(updateCommand("https://atlhyper.example.com")).toBe("curl -fsSLo atlhyper-machine.sh https://atlhyper.example.com/machines/install.sh && sudo sh atlhyper-machine.sh --update");
  });
  it("IPv6 的地址加引号", () => {
    expect(installCommand("http://[2001:db8::1]:8080", "atlm_placeholder")).toContain("'http://[2001:db8::1]:8080/machines/install.sh'");
  });
});
