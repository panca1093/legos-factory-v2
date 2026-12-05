import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import ShellSidebar from "../../src/app/layouts/ShellSidebar.vue";
import ChatComposer from "../../src/features/chats/ChatComposer.vue";
import HeldApproval from "../../src/features/workspace/HeldApproval.vue";
import {
  modelLabel,
  pickerLabel,
  routeChipText,
  stepLabel,
  threadPath,
  workSummary,
} from "../../src/features/workspace/workspace";
import { useChats, type Chat } from "../../src/stores/chats";
import { useFactory } from "../../src/stores/factory";
import { usePersonas } from "../../src/stores/personas";
import { useSession } from "../../src/stores/session";
import type { Persona } from "../../src/types/workspace";

const persona = (id: string, name: string, over: Partial<Persona> = {}) =>
  ({
    id,
    name,
    color: "brand",
    soul: "Goal\nHelp.",
    template: "",
    harness: "claude",
    model: "",
    permission: "edits",
    mcp_allow: [],
    skills: [],
    greeting_rank: 0,
    status: "ready",
    ...over,
  }) as Persona;

const json = (body: unknown, ok = true) => ({
  ok,
  status: ok ? 200 : 404,
  text: async (): Promise<string> => JSON.stringify(body),
});

beforeEach(() => setActivePinia(createPinia()));
afterEach(() => vi.unstubAllGlobals());

describe("personas store", () => {
  it("asks for onboarding only when the list loads empty", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => json({ personas: [] })),
    );
    const s = usePersonas();
    await s.load();
    expect(s.needsOnboarding).toBe(true);
  });
  it("keeps the app usable when the endpoint is missing", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => json({}, false)),
    );
    const s = usePersonas();
    await s.load();
    expect(s.loaded).toBe(true);
    expect(s.needsOnboarding).toBe(false);
  });
  it("sorts by greeting rank and appends created agents", async () => {
    const fetchMock = vi.fn(async (_u: string, init?: { method?: string }) =>
      init?.method === "POST"
        ? json({ persona: persona("c", "Cleo", { greeting_rank: 0 }) })
        : json({
            personas: [
              persona("b", "Bo", { greeting_rank: 2 }),
              persona("a", "Kai", { greeting_rank: 1 }),
            ],
          }),
    );
    vi.stubGlobal("fetch", fetchMock);
    const s = usePersonas();
    await s.load();
    expect(s.personas.map((p) => p.name)).toEqual(["Kai", "Bo"]);
    await s.create({
      name: "Cleo",
      color: "brand",
      soul: "x",
      harness: "claude",
      model: "",
      permission: "ask",
    });
    expect(s.personas.map((p) => p.name)).toEqual(["Cleo", "Kai", "Bo"]);
    expect(s.byId("a")?.name).toBe("Kai");
  });
});

describe("work log summary", () => {
  it("counts commands and edited files from step tools", () => {
    expect(
      workSummary([
        { name: "Bash", target: "go test", failed: false },
        { name: "Bash", target: "git status", failed: false },
        { name: "Edit", target: "a.go", failed: false },
        { name: "Edit", target: "a.go", failed: false },
      ]),
    ).toBe("Ran 2 commands, edited 1 file");
  });
  it("prefers the gate class over the tool name", () => {
    expect(
      workSummary([
        { name: "custom", target: "x", failed: false, class: "shell" },
        { name: "custom", target: "y.go", failed: false, class: "write" },
        { name: "custom", target: "z.go", failed: false, class: "write" },
        { name: "Read", target: "r.go", failed: false },
      ]),
    ).toBe("Read 1 file, ran 1 command, edited 2 files");
  });
  it("is empty without steps", () => {
    expect(workSummary([])).toBe("");
  });

  it("labels steps as verb + target, without repeating the target", () => {
    const step = (name: string, target = "", cls?: string) =>
      stepLabel({ name, target, failed: false, class: cls });
    expect(step("File README.md", "README.md", "read")).toEqual({
      verb: "read",
      arg: "README.md",
    });
    expect(step("File Makefile", "", "read")).toEqual({
      verb: "read",
      arg: "Makefile",
    });
    expect(step("git status -sb", "", "shell_readonly")).toEqual({
      verb: "shell",
      arg: "git status -sb",
    });
    expect(step("grep retry", "backend", "read")).toEqual({
      verb: "search",
      arg: "backend",
    });
    expect(step("github__get_pr", "#121")).toEqual({
      verb: "github__get_pr",
      arg: "#121",
    });
    expect(modelLabel("antigravity/gemini-4-neon")).toBe("gemini-4-neon");
  });
});

describe("route chip and thread paths", () => {
  it("names the agent and why", () => {
    expect(routeChipText("Kai", "only agent")).toBe("Kai · your only agent");
    expect(routeChipText("Kai", "picked")).toBe("Kai · you picked");
    expect(routeChipText("Kai")).toBe("Kai");
  });
  it("puts threads without a space under general", () => {
    expect(threadPath({ id: "c1", project_id: "p1" })).toBe(
      "/spaces/p1/threads/c1",
    );
    expect(threadPath({ id: "c1" })).toBe("/spaces/general/threads/c1");
  });
});

describe("composer agent picker", () => {
  const two = [
    persona("a", "Kai"),
    persona("b", "Ines", { permission: "ask" }),
  ];
  it("says Auto with several agents and the name with one", () => {
    expect(pickerLabel(two, "")).toBe("Auto");
    expect(pickerLabel(two, "b")).toBe("Ines");
    expect(pickerLabel([two[0]], "")).toBe("Kai");
  });
  it("shows the picked agent's model and permission as read-only labels", async () => {
    const w = mount(ChatComposer, {
      props: { models: [], personas: two, persona: "b" },
    });
    expect(w.find('[data-test="agent-picker"]').text()).toBe("Ines");
    expect(w.find('[data-test="agent-permission"]').text()).toContain(
      "Ask first",
    );
    const auto = mount(ChatComposer, { props: { models: [], personas: two } });
    expect(auto.find('[data-test="agent-picker"]').text()).toBe("Auto");
    expect(auto.find('[data-test="agent-permission"]').exists()).toBe(false);
    const one = mount(ChatComposer, {
      props: { models: [], personas: [two[0]] },
    });
    expect(
      one.find('[data-test="agent-picker"]').attributes("disabled"),
    ).toBeDefined();
    expect(one.find('[data-test="agent-model"]').text()).toBe("Default model");
  });
  it("sends the picked agent with the message", async () => {
    const w = mount(ChatComposer, {
      props: { models: [], personas: two, persona: "b" },
    });
    await w.find("textarea").setValue("hello");
    await w.find(".ch-send").trigger("click");
    expect(w.emitted("send")?.[0][0]).toMatchObject({
      content: "hello",
      persona_id: "b",
    });
  });
});

describe("sidebar", () => {
  async function mountSidebar(path = "/") {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => json({ agents: [] })),
    );
    const router = createRouter({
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
    await router.push(path);
    await router.isReady();
    const f = useFactory();
    f.projects = [{ id: "prj1", name: "Loan", repo_url: "x/loan" } as never];
    usePersonas().personas = [persona("a", "Kai")];
    const w = mount(ShellSidebar, {
      global: { plugins: [router], stubs: { UsageCard: true } },
    });
    await flushPromises();
    return w;
  }
  const chat = (id: string, over: Partial<Chat> = {}): Chat => ({
    id,
    user_id: "u",
    title: `T ${id}`,
    model: "",
    project_id: "prj1",
    created_at: "",
    updated_at: "",
    ...over,
  });

  it("shows the space name once and keeps its location in the tooltip", async () => {
    const w = await mountSidebar();
    useFactory().projects = [
      {
        id: "prj1",
        name: "loan-platform",
        repo_url: "/code/loan-platform",
      } as never,
    ];
    await flushPromises();
    const space = w.get(".lg-space");
    expect(space.text()).toBe("loan-platform");
    expect(space.attributes("title")).toBe("/code/loan-platform");
    w.unmount();
  });

  it("opens a new thread scoped to the chosen space", async () => {
    useSession().user = { id: "u", name: "Tester", role: "OWNER" } as never;
    const w = await mountSidebar();
    const action = w.get('a[aria-label="Start a thread in Loan"]');
    expect(action.attributes("href")).toBe("/start?space=prj1");
    expect(w.get(".lg-space").attributes("aria-expanded")).toBe("false");
    w.unmount();
  });

  it("orders Search, Tasks, Agents, Spaces, then settings and theme icons", async () => {
    const w = await mountSidebar();
    const order = w
      .findAll(".lg-side-search, .lg-side-nav, .lg-side-label")
      .map((e) =>
        e
          .text()
          .replace(/\s*(soon|⌘.*)$/, "")
          .trim(),
      );
    expect(order).toEqual(["Search", "Tasks", "Agents", "Spaces"]);
    expect(
      w
        .findAll(".lg-side-icons [aria-label]")
        .map((e) => e.attributes("aria-label")),
    ).toEqual(["Settings", "Switch theme"]);
    expect(w.find(".lg-side-nav .soon").text()).toBe("soon");
    expect(w.find('a[href="/agents/new"]').exists()).toBe(true);
    expect(w.find('a[href="/agents/a"]').text()).toContain("Kai");
    w.unmount();
  });
  it("lists the open space's threads with a live dot and an approval flag", async () => {
    const w = await mountSidebar("/spaces/prj1/threads/c2");
    const chats = useChats();
    chats.chats = [
      chat("c1"),
      chat("c2", { pending_approvals: 2 }),
      chat("c3"),
    ];
    chats.busy = { c1: true };
    await flushPromises();
    const rows = w.findAll(".lg-thread-row");
    expect(rows.map((r) => r.find("span").text())).toEqual([
      "T c1",
      "T c2",
      "T c3",
    ]);
    expect(rows[0].find(".lg-live").exists()).toBe(true);
    expect(rows[1].find(".flag").text()).toBe("2");
    expect(rows[2].find(".flag").exists()).toBe(false);
    w.unmount();
  });
});

describe("held approval", () => {
  const base = {
    id: "r1",
    server: "repo",
    tool: "bash",
    input: "",
    state: "pending" as const,
  };
  it("shows action, level and taint when present and answers", async () => {
    const w = mount(HeldApproval, {
      props: {
        permission: {
          ...base,
          action: "Run: git push origin fix/x",
          reason: "outside content",
          taint_sources: ["github: get_pull_request #121"],
        },
        persona: persona("a", "Kai"),
      },
    });
    expect(w.find('[data-test="approval-action"]').text()).toBe(
      "Run: git push origin fix/x",
    );
    expect(w.text()).toContain("Kai · Accept edits");
    expect(w.find('[data-test="approval-taint"]').text()).toContain(
      "get_pull_request #121",
    );
    expect(w.find('[data-test="approval-approve"]').text()).toBe(
      "Approve and run",
    );
    await w.find('[data-test="approval-deny"]').trigger("click");
    expect(w.emitted("answer")?.[0]).toEqual(["deny"]);
  });
  it("degrades to the tool name without the new fields and drops buttons once decided", async () => {
    const w = mount(HeldApproval, { props: { permission: base } });
    expect(w.find('[data-test="approval-action"]').text()).toBe("repo · bash");
    expect(w.find('[data-test="approval-taint"]').exists()).toBe(false);
    expect(w.find('[data-test="approval-approve"]').text()).toBe("Approve");
    await w.setProps({ permission: { ...base, state: "allowed" } });
    expect(w.find('[data-test="approval-approve"]').exists()).toBe(false);
    expect(w.find('[data-test="approval-outcome"]').text()).toBe("Approved");
  });
});

describe("chat stream events for the thread view", () => {
  it("collects steps, the route and the new permission fields on the reply", async () => {
    const enc = new TextEncoder();
    const frame = (event: string, data: unknown) =>
      `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`;
    const body = [
      frame("route", { persona_id: "a", reason: "only agent" }),
      frame("step", {
        tools: [
          {
            name: "Bash",
            target: "ls",
            failed: false,
            class: "shell_readonly",
          },
        ],
      }),
      frame("step", {
        tools: [{ name: "Edit", target: "a.go", failed: false }],
      }),
      frame("permission", {
        id: "r1",
        server: "repo",
        tool: "bash",
        input: "",
        approval_id: "ap1",
        action: "Run: git push",
        reason: "ask approval",
        taint_sources: ["web"],
      }),
      frame("done", {
        message: {
          id: 9,
          chat_id: "c",
          role: "assistant",
          content: "ok",
          attachments: [],
          created_at: "",
          persona_id: "a",
        },
      }),
    ].join("");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (u: string) =>
        u.endsWith("/messages") && body
          ? {
              ok: true,
              body: new ReadableStream({
                start(c) {
                  c.enqueue(enc.encode(body));
                  c.close();
                },
              }),
              text: async (): Promise<string> => '{"chats":[]}',
            }
          : json({ chats: [] }),
      ),
    );
    const s = useChats();
    await s.send("c", { content: "go", persona_id: "a" });
    const reply = s.messages.c.at(-1)!;
    expect(reply.persona_id).toBe("a");
    expect(reply.route).toEqual({ persona_id: "a", reason: "only agent" });
    expect(reply.steps?.map((x) => x.name)).toEqual(["Bash", "Edit"]);
    expect(reply.permissions?.[0]).toMatchObject({
      approval_id: "ap1",
      action: "Run: git push",
      taint_sources: ["web"],
    });
  });
});
