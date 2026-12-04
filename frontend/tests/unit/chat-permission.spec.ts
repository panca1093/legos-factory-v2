import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useChats } from "../../src/stores/chats";
import type { ChatPermission } from "../../src/types/api";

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
const perm = (over: Partial<ChatPermission> = {}): ChatPermission => ({
  id: "perm_1",
  server: "docs",
  tool: "write_page",
  input: '{"title":"Hi"}',
  state: "pending",
  ...over,
});

afterEach(() => vi.unstubAllGlobals());

describe("permission events in the store", () => {
  beforeEach(() => setActivePinia(createPinia()));

  it("shows a pending card, updates it on resolution and keeps it after done", async () => {
    const enc = new TextEncoder();
    let ctl!: ReadableStreamDefaultController<Uint8Array>;
    const body = new ReadableStream<Uint8Array>({
      start: (c) => void (ctl = c),
    });
    const calls: { url: string; init?: { method?: string; body?: string } }[] =
      [];
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async (
          url: string,
          init?: { method?: string; body?: string },
        ): Promise<unknown> => {
          calls.push({ url, init });
          if (url.endsWith("/messages")) return { ok: true, body };
          if (url.includes("/permissions/"))
            return {
              ok: true,
              status: 204,
              headers: new Headers(),
              text: async () => "",
            };
          return { ok: true, text: async () => '{"chats":[]}' };
        },
      ),
    );
    const s = useChats();
    const sent = s.send("c", { content: "edit it" });
    ctl.enqueue(
      enc.encode(
        frame("user_message", { message: msg(1, "user", "edit it") }) +
          frame("permission", {
            id: "perm_1",
            server: "docs",
            tool: "write_page",
            input: '{"title":"Hi"}',
          }),
      ),
    );
    const reply = () => s.messages.c.at(-1)!;
    await vi.waitFor(() => expect(reply().permissions).toHaveLength(1));
    expect(reply().permissions![0]).toEqual(perm());

    const answered = s.answerPermission("c", "perm_1", "allow_all");
    expect(reply().permissions![0].state).toBe("answering");
    await answered;
    const post = calls.find((c) => c.url.includes("/permissions/"))!;
    expect(post.url).toBe("/api/v1/chats/c/permissions/perm_1");
    expect(JSON.parse(post.init!.body!)).toEqual({ decision: "allow_all" });

    ctl.enqueue(
      enc.encode(
        frame("permission_resolved", { id: "perm_1", outcome: "allowed" }) +
          frame("delta", { text: "Done." }) +
          frame("done", { message: msg(2, "assistant", "Done.") }),
      ),
    );
    ctl.close();
    await sent;
    expect(reply().id).toBe(2);
    expect(reply().permissions![0].state).toBe("allowed");
  });

  it("marks an expired request and ignores answers once it is no longer pending", async () => {
    const s = useChats();
    s.messages.c = [
      { ...msg(-2, "assistant", ""), role: "assistant", permissions: [perm()] },
    ] as never;
    const fetchMock = vi.fn(async () => {
      throw new Error("must not be called");
    });
    vi.stubGlobal("fetch", fetchMock);
    s.messages.c[0].permissions![0].state = "expired";
    await s.answerPermission("c", "perm_1", "allow");
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("falls back to expired on a 404 and to pending on another failure", async () => {
    const s = useChats();
    const seed = () =>
      (s.messages.c = [
        {
          ...msg(-2, "assistant", ""),
          role: "assistant",
          permissions: [perm()],
        },
      ] as never);
    const reply = (status: number) => ({
      ok: false,
      status,
      headers: new Headers(),
      text: async () => JSON.stringify({ error: { code: "X", message: "no" } }),
    });
    seed();
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => reply(404)),
    );
    await expect(s.answerPermission("c", "perm_1", "deny")).rejects.toThrow();
    expect(s.messages.c[0].permissions![0].state).toBe("expired");
    seed();
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => reply(500)),
    );
    await expect(s.answerPermission("c", "perm_1", "deny")).rejects.toThrow();
    expect(s.messages.c[0].permissions![0].state).toBe("pending");
  });
});

describe("permission cards when the turn ends", () => {
  beforeEach(() => setActivePinia(createPinia()));
  for (const end of ["done", "error"]) {
    it(`expires a card still open at ${end}`, async () => {
      const enc = new TextEncoder();
      const final =
        end === "done"
          ? frame("done", { message: msg(2, "assistant", "ok") })
          : frame("error", {
              message: msg(2, "assistant", "x"),
              error: "boom",
            });
      vi.stubGlobal(
        "fetch",
        vi.fn(async (url: string): Promise<unknown> =>
          url.endsWith("/messages")
            ? {
                ok: true,
                body: new ReadableStream({
                  start(c) {
                    c.enqueue(
                      enc.encode(
                        frame("user_message", {
                          message: msg(1, "user", "go"),
                        }) +
                          frame("permission", {
                            id: "p1",
                            server: "docs",
                            tool: "w",
                            input: "{}",
                          }) +
                          frame("permission", {
                            id: "p2",
                            server: "docs",
                            tool: "w",
                            input: "{}",
                          }) +
                          frame("permission_resolved", {
                            id: "p2",
                            outcome: "denied",
                          }) +
                          final,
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
      await s.send("c", { content: "go" });
      expect(s.messages.c.at(-1)!.permissions!.map((p) => p.state)).toEqual([
        "expired",
        "denied",
      ]);
    });
  }
});
