import { flushPromises } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import { renderMarkdown } from "../../src/features/chats/chatUtils";
import { enhance } from "../../src/features/chats/richBlocks";

const render = vi.fn(async (_id: string, src: string) => {
  if (src.includes("bad")) throw new Error("Parse error on line 1\nmore");
  return { svg: "<svg data-test='drawn'></svg>" };
});
vi.mock("mermaid", () => ({ default: { initialize: vi.fn(), render } }));

const host = (md: string) => {
  const el = document.createElement("div");
  el.innerHTML = renderMarkdown(md);
  return el;
};

describe("rich blocks", () => {
  it("draws mermaid blocks, keeps the code behind a toggle, and shows the code when drawing fails", async () => {
    const el = host("```mermaid\ngraph TD; A-->B\n```\n```mermaid\nbad\n```");
    enhance(el);
    await flushPromises();
    const [ok, bad] = el.querySelectorAll(".md-diagram");
    expect(ok.querySelector("[data-test=drawn]")).not.toBeNull();
    expect((ok.querySelector("pre") as HTMLElement).hidden).toBe(true);
    (ok.querySelector("button") as HTMLButtonElement).click();
    expect((ok.querySelector("pre") as HTMLElement).hidden).toBe(false);
    expect(bad.querySelector(".md-diagram-err")?.textContent).toBe(
      "Diagram could not be drawn: Parse error on line 1",
    );
    expect((bad.querySelector("pre") as HTMLElement).hidden).toBe(false);
  });

  it("adds a resize grip to every column but the last, once", () => {
    const el = host("| a | b | c |\n| --- | --- | --- |\n| 1 | 2 | 3 |");
    enhance(el);
    enhance(el);
    expect(el.querySelectorAll(".md-col-grip")).toHaveLength(2);
  });
});
