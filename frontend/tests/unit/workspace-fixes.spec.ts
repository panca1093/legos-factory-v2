import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import CommandPalette from "../../src/app/layouts/CommandPalette.vue";
import ShellSidebar from "../../src/app/layouts/ShellSidebar.vue";
import { useWorkspaceUi } from "../../src/composables/workspaceUi";
import AgentForm from "../../src/features/workspace/AgentForm.vue";
import AgentPanel from "../../src/features/workspace/AgentPanel.vue";
import ThreadView from "../../src/features/workspace/ThreadView.vue";
import ThreadMenu from "../../src/features/workspace/ThreadMenu.vue";
import ThreadTabs from "../../src/features/workspace/ThreadTabs.vue";
import { useChats, type Chat } from "../../src/stores/chats";
import { useFactory } from "../../src/stores/factory";
import { usePersonas } from "../../src/stores/personas";
import { useSession } from "../../src/stores/session";
import type { Harness, PersonaDraft } from "../../src/types/workspace";

const json = (body: unknown, status = 200) => ({
  ok: status < 400,
  status,
  text: async (): Promise<string> => JSON.stringify(body),
});
const chat = (id: string, over: Partial<Chat> = {}): Chat => ({
  id,
  user_id: "u",
  title: `T ${id}`,
  model: "",
  created_at: "",
  updated_at: "",
  ...over,
});
const approval = (id: string, state = "pending") => ({
  id,
  delivery_id: "d1",
  thread_id: "c1",
  persona_id: "a",
  action: "Run git push",
  server: "shell",
  tool: "exec",
  input: "{}",
  class: "write",
  reason: "",
  taint_sources: [],
  state,
});
const router = () =>
  createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/:pathMatch(.*)*", component: { render: () => null } },
      {
        path: "/spaces/:projectId/threads/:chatId",
        name: "thread",
        component: { render: () => null },
      },
    ],
  });
const user = (role: string) => ({
  id: "u",
  name: "P",
  email: "p@x",
  role,
});

beforeEach(() => setActivePinia(createPinia()));
afterEach(() => {
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

describe("approvals after a reload", () => {
  it("keeps only pending approvals the stream did not already show", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        json({
          approvals: [approval("p1"), approval("p2"), approval("p3", "denied")],
        }),
      ),
    );
    const s = useChats();
    s.messages.c1 = [
      {
        id: 2,
        chat_id: "c1",
        role: "assistant",
        content: "",
        attachments: [],
        created_at: "",
        permissions: [
          {
            id: "p2",
            server: "shell",
            tool: "exec",
            input: "",
            state: "pending",
          },
        ],
      },
    ];
    await s.loadApprovals("c1");
    expect(s.held.c1.map((p) => p.id)).toEqual(["p1"]);
  });

  it("answers a held approval through the permission endpoint and refreshes the chat", async () => {
    const calls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? "GET"} ${url}`);
        if (url.endsWith("/approvals"))
          return json({ approvals: [approval("p1")] });
        if (url === "/api/v1/chats")
          return json({ chats: [chat("c1", { pending_approvals: 0 })] });
        return json({});
      }),
    );
    const s = useChats();
    s.chats = [chat("c1", { pending_approvals: 1 })];
    await s.loadApprovals("c1");
    await s.answerPermission("c1", "p1", "allow");
    await flushPromises();
    expect(calls).toContain("POST /api/v1/chats/c1/permissions/p1");
    expect(s.held.c1[0].state).toBe("allowed");
    expect(s.chats[0].pending_approvals).toBe(0);
  });

  it("renders a held approval in the thread and posts the decision", async () => {
    const calls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? "GET"} ${url}`);
        if (url.endsWith("/approvals"))
          return json({ approvals: [approval("p1")] });
        if (url.endsWith("/messages")) return json({ messages: [] });
        if (url === "/api/v1/chats") return json({ chats: [chat("c1")] });
        return json({});
      }),
    );
    useSession().user = user("OWNER") as never;
    usePersonas().loaded = true;
    useChats().chats = [chat("c1")];
    const r = router();
    await r.push("/spaces/general/threads/c1");
    const w = mount(ThreadView, {
      global: { plugins: [r], stubs: { AgentPanel: true, ChatComposer: true } },
    });
    await flushPromises();
    expect(w.find('[data-test="held-approval"]').exists()).toBe(true);
    await w.find('[data-test="approval-approve"]').trigger("click");
    await flushPromises();
    expect(calls).toContain("POST /api/v1/chats/c1/permissions/p1");
    w.unmount();
  });

  it("opens threads as tabs and closing the current tab moves to its neighbour", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) =>
        url.endsWith("/messages") ? json({ messages: [] }) : json({}),
      ),
    );
    useWorkspaceUi().tabs.value = [];
    useChats().chats = [chat("c1"), chat("c2")];
    usePersonas().loaded = true;
    const r = router();
    await r.push("/spaces/general/threads/c1");
    const w = mount(ThreadView, {
      global: { plugins: [r], stubs: { AgentPanel: true, ChatComposer: true } },
    });
    await r.push("/spaces/general/threads/c2");
    await flushPromises();
    const tabs = mount(ThreadTabs, { global: { plugins: [r] } });
    expect(tabs.findAll(".lg-tab")).toHaveLength(2);
    await tabs.findAll(".lg-tab button")[1].trigger("click");
    await flushPromises();
    expect(useWorkspaceUi().tabs.value).toEqual(["c1"]);
    expect(r.currentRoute.value.path).toBe("/spaces/general/threads/c1");
    w.unmount();
  });

  it("moves a cold /chats/:id load to the chat's own space", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) =>
        url.endsWith("/messages") ? json({ messages: [] }) : json({}),
      ),
    );
    useChats().chats = [chat("c1", { project_id: "prj1" })];
    usePersonas().loaded = true;
    const r = router();
    await r.push("/spaces/general/threads/c1");
    const w = mount(ThreadView, {
      global: { plugins: [r], stubs: { AgentPanel: true, ChatComposer: true } },
    });
    await flushPromises();
    expect(r.currentRoute.value.path).toBe("/spaces/prj1/threads/c1");
    w.unmount();
  });
});

describe("sidebar approval flag", () => {
  it("lets the live count override the server count", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => json({})),
    );
    const f = useFactory();
    f.projects = [{ id: "prj1", name: "Loan", repo_url: "x/loan" } as never];
    const s = useChats();
    s.chats = [chat("c1", { project_id: "prj1", pending_approvals: 2 })];
    s.messages.c1 = [];
    const r = router();
    await r.push("/spaces/prj1/threads/c1");
    const w = mount(ShellSidebar, {
      global: { plugins: [r], stubs: { UsageCard: true } },
    });
    await flushPromises();
    expect(w.find(".flag").exists()).toBe(false);
    s.held.c1 = [
      { id: "p1", server: "s", tool: "t", input: "", state: "pending" },
    ];
    await flushPromises();
    expect(w.find(".flag").text()).toBe("1");
    w.unmount();
  });
});

describe("agent form", () => {
  const draft = (over: Partial<PersonaDraft> = {}): PersonaDraft => ({
    name: "Kai",
    color: "brand",
    soul: "You are {name}.",
    harness: "",
    model: "",
    permission: "edits",
    ...over,
  });
  const mountForm = (initial: PersonaDraft, defaultSoul?: string) =>
    mount(AgentForm, {
      props: {
        initial,
        defaultSoul,
        submitLabel: (n: string) => `Create ${n}`,
      },
    });
  const soul = (w: ReturnType<typeof mountForm>) =>
    (w.find("textarea").element as HTMLTextAreaElement).value;

  beforeEach(() => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => json({})),
    );
  });

  it("puts the typed name into the template soul until the soul is edited", async () => {
    const w = mountForm(draft(), "You are {name}.");
    expect(soul(w)).toBe("You are Kai.");
    await w.find("input").setValue("Ada");
    expect(soul(w)).toBe("You are Ada.");
    await w.find("textarea").setValue("Custom {name}");
    await w.find("input").setValue("Bo");
    expect(soul(w)).toBe("Custom {name}");
    const reset = w
      .findAll("button")
      .find((b) => b.text() === "Reset to default")!;
    expect(reset.attributes("disabled")).toBeUndefined();
    await reset.trigger("click");
    expect(soul(w)).toBe("You are Bo.");
    expect(reset.attributes("disabled")).toBeDefined();
  });

  it("keeps edits when the initial draft changes and fills a late template", async () => {
    const w = mountForm(draft({ soul: "" }), undefined);
    await w.find("input").setValue("Ada");
    await w.setProps({
      initial: draft({ name: "Kai" }),
      defaultSoul: "Hi {name}",
    });
    expect((w.find("input").element as HTMLInputElement).value).toBe("Ada");
    expect(soul(w)).toBe("Hi Ada");
  });

  it("picks a default harness once harnesses load late", async () => {
    const w = mountForm(draft());
    usePersonas().harnesses = [
      { id: "claude", name: "Claude", state: "signed_in", installed: true },
    ] as Harness[];
    await flushPromises();
    expect((w.find("select").element as HTMLSelectElement).value).toBe(
      "claude",
    );
  });
});

describe("agent panel", () => {
  it("confirms before deleting and hides delete from viewers", async () => {
    useSession().user = user("OWNER") as never;
    const w = mount(ThreadMenu, {
      props: { chatId: "c1" },
      global: { plugins: [router()] },
      attachTo: document.body,
    });
    const del = () =>
      w.findAll("button").find((b) => b.text() === "Delete thread");
    await w.find('[data-test="thread-menu"]').trigger("click");
    await del()!.trigger("click");
    expect(w.emitted("remove")).toBeUndefined();
    await w.find('[data-test="confirm-delete"]').trigger("click");
    expect(w.emitted("remove")).toHaveLength(1);
    useSession().user = user("VIEWER") as never;
    await w.find('[data-test="thread-menu"]').trigger("click");
    await flushPromises();
    expect(del()).toBeUndefined();
    w.unmount();
  });
});

describe("agent panel messages", () => {
  it("names sender and receiver instead of raw lane ids", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        json({
          deliveries: [
            {
              id: "d1",
              kind: "question",
              lane: "agent:persona_1:chat_1",
              to_id: "persona_1",
              origin: "user",
              trust: "trusted",
              hop: 1,
              state: "done",
              error: "",
            },
          ],
        }),
      ),
    );
    usePersonas().personas = [{ id: "persona_1", name: "Alfred" } as never];
    const w = mount(AgentPanel, {
      props: { chatId: "c1", personas: [], refreshKey: "x" },
    });
    await flushPromises();
    const text = w.find('[data-test="mailbox"]').text();
    expect(text).toContain("You → Alfred");
    expect(text).not.toContain("agent:persona_1");
    w.unmount();
  });
});

describe("command palette", () => {
  it("caps each group so Views show with many threads", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => json({})),
    );
    useChats().chats = Array.from({ length: 50 }, (_, i) => chat(`c${i}`));
    useWorkspaceUi().paletteOpen.value = true;
    const w = mount(CommandPalette, { global: { plugins: [router()] } });
    await flushPromises();
    const groups = [...document.body.querySelectorAll(".grp")].map(
      (g) => g.textContent,
    );
    expect(groups).toContain("Views");
    expect(
      document.body.querySelectorAll('[role="option"]').length,
    ).toBeLessThan(40);
    useWorkspaceUi().paletteOpen.value = false;
    w.unmount();
  });
});
