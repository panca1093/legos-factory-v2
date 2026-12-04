import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { readFileSync } from "node:fs";
import NewWorkOrderDrawer from "../../src/features/factory/work-orders/NewWorkOrderDrawer.vue";
import { useFactory } from "../../src/stores/factory";
import { useChats, type Chat, type ChatMessage } from "../../src/stores/chats";
import { useSession } from "../../src/stores/session";
import { createFrameParser } from "../../src/services/api/chatStream";

const chat: Chat = {
  id: "c1",
  user_id: "u",
  title: "Retry plan",
  model: "m",
  project_id: "p1",
  created_at: "",
  updated_at: "",
};
const msg = (
  id: number,
  role: "user" | "assistant",
  over = {},
): ChatMessage => ({
  id,
  chat_id: "c1",
  role,
  content: role === "user" ? "q" : "a",
  attachments: [],
  created_at: "",
  ...over,
});
const projects = [
  { id: "p1", name: "Payments", github_repo: "acme/pay", publish_via: "gh" },
  { id: "p2", name: "Scratch", publish_via: "none" },
];
const workOrders = [
  {
    id: "w1",
    project_id: "p1",
    title: "Make retries safe",
    state: "CREATED",
    source_chat_id: "c1",
  },
  { id: "w2", title: "Other", state: "CREATED" },
];
const draft = { title: "Drafted", objective: "Do it", acceptance: "Works" };

type Handler = (body: unknown) => unknown;
let calls: { method: string; url: string; body: unknown }[];
let handlers: Record<string, Handler>;
function stubFetch() {
  calls = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = init?.body ? JSON.parse(init.body as string) : undefined;
      calls.push({ method, url, body });
      const h = handlers[`${method} ${url}`];
      const out = h ? h(body) : {};
      const status = (out as { __status?: number }).__status;
      return {
        ok: !status,
        status: status ?? 200,
        text: async () => JSON.stringify(out),
      };
    }),
  );
}
beforeEach(() => {
  setActivePinia(createPinia());
  useSession().user = { id: "u", name: "P", email: "p@x", role: "OWNER" };
  handlers = {
    "GET /api/v1/projects": () => ({ projects }),
    "GET /api/v1/work-orders": () => ({ work_orders: workOrders }),
  };
  stubFetch();
  useChats().chats = [chat];
});
afterEach(() => {
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
});

describe("title frame", () => {
  it("is parsed from the stream", () => {
    const out: unknown[] = [];
    const p = createFrameParser((e) => out.push(e));
    p.push('event: title\ndata: {"title":"Short"}\n\n');
    expect(out).toEqual([{ event: "title", data: { title: "Short" } }]);
  });

  it("updates the chat title before the done frame is processed", async () => {
    const enc = new TextEncoder();
    const f = (e: string, d: unknown) =>
      `event: ${e}\ndata: ${JSON.stringify(d)}\n\n`;
    let ctl!: ReadableStreamDefaultController<Uint8Array>;
    const stream = new ReadableStream<Uint8Array>({
      start(c) {
        ctl = c;
      },
    });
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_url: string, init?: RequestInit) =>
        init?.method === "POST"
          ? { ok: true, body: stream }
          : new Promise(() => {}),
      ),
    );
    const s = useChats();
    s.chats = [{ ...chat, title: "" }];
    const sending = s.send("c1", { content: "q" });
    ctl.enqueue(
      enc.encode(
        f("user_message", { message: msg(1, "user") }) +
          f("title", { title: "Short title" }),
      ),
    );
    await vi.waitFor(() => expect(s.chats[0].title).toBe("Short title"));
    expect(s.busy.c1).toBe(true);
    expect(s.messages.c1.at(-1)?.pending).toBe(true);
    ctl.enqueue(enc.encode(f("done", { message: msg(2, "assistant") })));
    ctl.close();
    await sending;
    expect(s.messages.c1.at(-1)?.id).toBe(2);
  });
});

describe("rail recent chats sizing", () => {
  it("applies align-content: start to the rail's growing nav", () => {
    const style = document.createElement("style");
    style.textContent = readFileSync("src/styles/shell.css", "utf8");
    document.head.append(style);
    document.body.innerHTML =
      '<aside class="rail"><nav class="lg-nav grow"></nav></aside>';
    const nav = document.querySelector(".lg-nav")!;
    const align = [...(style.sheet?.cssRules ?? [])]
      .map((r) => r as CSSStyleRule)
      .filter((r) => r.selectorText && nav.matches(r.selectorText))
      .map((r) => r.cssText)
      .join(" ");
    style.remove();
    expect(align).toMatch(/align-content:\s*start/);
  });
});

describe("new work order drawer from a chat", () => {
  it("leaves the project empty instead of defaulting to the first one", async () => {
    const f = useFactory();
    f.projects = projects as never;
    const w = mount(NewWorkOrderDrawer, {
      props: {
        open: true,
        sourceChatID: "c1",
        prefill: draft,
      },
      attachTo: document.body,
    });
    await flushPromises();
    expect(
      document.body.querySelector<HTMLSelectElement>("#wo-project")!.value,
    ).toBe("");
    w.unmount();
  });
});
