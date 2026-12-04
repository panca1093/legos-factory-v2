import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { stepLine } from "../../src/features/chats/chatUtils";
import { useChats } from "../../src/stores/chats";

const SHA = "0123456789abcdef0123456789abcdef01234567";
const frame = (event: string, data: unknown) =>
  `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`;
const msg = (id: number, role: string, content: string) => ({
  id,
  chat_id: "c",
  role,
  content,
  attachments: [],
  created_at: "",
});

afterEach(() => vi.unstubAllGlobals());

describe("repo chat stream in the store", () => {
  beforeEach(() => setActivePinia(createPinia()));
  it("keeps the latest step while streaming and the commit after done", async () => {
    const enc = new TextEncoder();
    let ctl!: ReadableStreamDefaultController<Uint8Array>;
    const body = new ReadableStream<Uint8Array>({
      start: (c) => void (ctl = c),
    });
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_url: string, init?: { method?: string }) =>
        init?.method === "POST"
          ? { ok: true, body }
          : { ok: true, text: async () => '{"chats":[]}' },
      ),
    );
    const s = useChats();
    const sent = s.send("c", { content: "where?" });
    ctl.enqueue(
      enc.encode(
        frame("user_message", { message: msg(1, "user", "where?") }) +
          frame("repo", { project_id: "p1", sha: SHA }) +
          frame("step", {
            tools: [{ name: "Read File", target: "a.go", failed: false }],
          }) +
          frame("step", {
            tools: [{ name: "grep", target: "decidePlanGate", failed: false }],
          }),
      ),
    );
    const reply = () => s.messages.c.at(-1)!;
    await vi.waitFor(() => expect(reply().step?.name).toBe("grep"));
    expect(reply().pending).toBe(true);
    expect(reply().repo).toEqual({ project_id: "p1", sha: SHA });
    expect(reply().step).toEqual({
      name: "grep",
      target: "decidePlanGate",
      failed: false,
    });
    ctl.enqueue(enc.encode(frame("delta", { text: "See a.go:1" })));
    await vi.waitFor(() => expect(reply().content).toBe("See a.go:1"));
    expect(reply().step).toBeUndefined();
    ctl.enqueue(
      enc.encode(frame("done", { message: msg(2, "assistant", "See a.go:1") })),
    );
    ctl.close();
    await sent;
    expect(reply().id).toBe(2);
    expect(reply().repo).toEqual({ project_id: "p1", sha: SHA });
    expect(reply().step).toBeUndefined();
    expect(s.messages.c[0].repo).toBeUndefined();
  });

  it("leaves a plain chat reply without a commit or step", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_url: string, init?: { method?: string }) =>
        init?.method === "POST"
          ? {
              ok: true,
              body: new ReadableStream({
                start(c) {
                  c.enqueue(
                    new TextEncoder().encode(
                      frame("user_message", { message: msg(1, "user", "hi") }) +
                        frame("delta", { text: "yo" }) +
                        frame("done", { message: msg(2, "assistant", "yo") }),
                    ),
                  );
                  c.close();
                },
              }),
            }
          : { ok: true, text: async () => '{"chats":[]}' },
      ),
    );
    const s = useChats();
    await s.send("c", { content: "hi" });
    expect(s.messages.c.at(-1)).toEqual(msg(2, "assistant", "yo"));
  });
});

describe("step line", () => {
  it("says a failed step could not be done", () => {
    expect(stepLine({ name: "Read File", target: "a.go", failed: true })).toBe(
      "Could not read a.go",
    );
    expect(stepLine({ name: "grep", target: "x", failed: true })).toBe(
      "Could not search x",
    );
    expect(stepLine({ name: "Read File", target: "", failed: true })).toBe(
      "Could not read",
    );
  });

  it("decides read or search from the first word of the tool name only", () => {
    expect(stepLine({ name: "todoread", target: "", failed: false })).toBe(
      "todoread",
    );
    expect(
      stepLine({ name: "Thread summary", target: "x", failed: false }),
    ).toBe("Thread summary x");
    expect(
      stepLine({ name: "Update the grep list", target: "", failed: false }),
    ).toBe("Update the grep list");
    expect(stepLine({ name: "Read File", target: "a", failed: false })).toBe(
      "Reading a",
    );
  });

  it("names what the agent reads or searches", () => {
    expect(
      stepLine({
        name: "Read File",
        target: "backend/internal/usecase/chat.go",
        failed: false,
      }),
    ).toBe("Reading backend/internal/usecase/chat.go");
    expect(
      stepLine({ name: "grep", target: "decidePlanGate", failed: false }),
    ).toBe("Searching decidePlanGate");
    expect(stepLine({ name: "Glob", target: "**/*.vue", failed: false })).toBe(
      "Searching **/*.vue",
    );
    expect(stepLine({ name: "Read File", target: "", failed: false })).toBe(
      "Reading",
    );
    expect(stepLine({ name: "think", target: "", failed: false })).toBe(
      "think",
    );
  });
});
