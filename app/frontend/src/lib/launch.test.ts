import { describe, expect, it } from "vitest";
import { originName } from "./launch";

describe("originName", () => {
  it("names Grok Bot and keeps unknown origins", () => {
    expect(originName("grokbot")).toBe("Grok Bot");
    expect(originName("other")).toBe("other");
    expect(originName(undefined)).toBe("");
  });
});
