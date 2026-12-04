import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import AgentForm from "../../src/features/workspace/AgentForm.vue";
import McpServerRow from "../../src/features/settings/McpServerRow.vue";
import SkillsSection from "../../src/features/settings/SkillsSection.vue";
import { usePersonas } from "../../src/stores/personas";
import { useSession } from "../../src/stores/session";
import { useSkills } from "../../src/stores/skills";
import type { McpServer } from "../../src/types/api";
import type { Persona, PersonaDraft, Skill } from "../../src/types/workspace";

type Call = { method: string; url: string; body?: unknown };
const skill = (id: string, over: Partial<Skill> = {}): Skill => ({
  id,
  name: id,
  description: `${id} does things`,
  source_id: "src1",
  source_kind: "marketplace",
  plugin: "",
  version: "",
  installed: false,
  orphaned: false,
  used_by: [],
  ...over,
});
const source = (over = {}) => ({
  id: "src1",
  kind: "marketplace",
  ref: "o/r",
  name: "o/r",
  last_error: "",
  ...over,
});
function stubApi(
  routes: Record<string, unknown>,
  status: Record<string, number> = {},
) {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      calls.push({
        method,
        url,
        body: init?.body ? JSON.parse(String(init.body)) : undefined,
      });
      const key = `${method} ${url}`;
      const st = status[key] ?? 200;
      const body =
        st >= 400 ? { error: { message: "nope" } } : (routes[key] ?? {});
      return {
        ok: st < 400,
        status: st,
        text: async () => JSON.stringify(body),
      };
    }),
  );
  return calls;
}
const router = () =>
  createRouter({
    history: createMemoryHistory(),
    routes: [{ path: "/:pathMatch(.*)*", component: { render: () => null } }],
  });
const persona = (id: string, over: Partial<Persona> = {}) =>
  ({ id, name: id, mcp_allow: [], skills: [], ...over }) as Persona;

beforeEach(() => setActivePinia(createPinia()));
afterEach(() => {
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

describe("skills store", () => {
  it("loads skills and sources and splits installed from available", async () => {
    stubApi({
      "GET /api/v1/skills": {
        skills: [skill("a", { installed: true }), skill("b")],
      },
      "GET /api/v1/skill-sources": { sources: [source()] },
    });
    const s = useSkills();
    await s.load();
    expect(s.installed.map((k) => k.name)).toEqual(["a"]);
    expect(s.available.map((k) => k.name)).toEqual(["b"]);
    expect(s.sources).toHaveLength(1);
    expect(s.unavailable).toBe(false);
  });

  it("is unavailable, not an error, when the endpoints 404", async () => {
    stubApi(
      {},
      { "GET /api/v1/skills": 404, "GET /api/v1/skill-sources": 404 },
    );
    const s = useSkills();
    await s.load();
    expect(s.unavailable).toBe(true);
    expect(s.skills).toEqual([]);
  });

  it("installs by id and installs a plugin through the plugin endpoint", async () => {
    const calls = stubApi({});
    const s = useSkills();
    await s.install(["x", "y"]);
    await s.installPlugin("src1", "my plugin");
    const posts = calls.filter((c) => c.method === "POST").map((c) => c.url);
    expect(posts).toEqual([
      "/api/v1/skills/x/install",
      "/api/v1/skills/y/install",
      "/api/v1/skill-sources/src1/plugins/my%20plugin/install",
    ]);
  });
});

describe("skills settings page", () => {
  const mountPage = () => {
    useSession().user = {
      id: "u",
      name: "P",
      email: "p@x",
      role: "OWNER",
    } as never;
    return mount(SkillsSection, { global: { plugins: [router()] } });
  };
  const posts = (calls: Call[]) =>
    calls.filter((c) => c.method === "POST").map((c) => c.url);

  it("asks with the skills and the warning before installing a plugin", async () => {
    const calls = stubApi({
      "GET /api/v1/skills": {
        skills: [
          skill("lint", { plugin: "quality", description: "Lints code" }),
        ],
      },
      "GET /api/v1/skill-sources": {
        sources: [
          source({ plugins: [{ name: "quality", description: "QA tools" }] }),
        ],
      },
    });
    const w = mountPage();
    await flushPromises();
    await w.find('[data-plugin="quality"] button').trigger("click");
    expect(posts(calls)).toEqual([]);
    const dialog = document.body.textContent ?? "";
    expect(dialog).toContain(
      "Skills are instructions your agents will follow. Install only what you trust.",
    );
    expect(dialog).toContain("Lints code");
    (
      document.querySelector('[data-test="confirm-install"]') as HTMLElement
    ).click();
    await flushPromises();
    expect(posts(calls)).toEqual([
      "/api/v1/skill-sources/src1/plugins/quality/install",
    ]);
    w.unmount();
  });

  it("lists what a Claude Code import found and installs only after confirm", async () => {
    const calls = stubApi({
      "GET /api/v1/skills": {
        skills: [
          skill("mine", { source_id: "cc", source_kind: "claude_code" }),
        ],
      },
      "GET /api/v1/skill-sources": {
        sources: [
          source({ id: "cc", kind: "claude_code", name: "Claude Code" }),
        ],
      },
      "POST /api/v1/skill-sources": {
        source: source({ id: "cc", name: "Claude Code", kind: "claude_code" }),
      },
    });
    const w = mountPage();
    await flushPromises();
    await w
      .findAll("button")
      .filter((b) => b.text() === "Import")
      .at(-1)!
      .trigger("click");
    await flushPromises();
    expect(posts(calls)).toEqual(["/api/v1/skill-sources"]);
    expect(document.body.textContent).toContain("mine does things");
    (
      document.querySelector('[data-test="confirm-install"]') as HTMLElement
    ).click();
    await flushPromises();
    expect(posts(calls)).toContain("/api/v1/skills/mine/install");
    w.unmount();
  });

  it("shows a short note when the catalog endpoints are missing", async () => {
    stubApi(
      {},
      { "GET /api/v1/skills": 404, "GET /api/v1/skill-sources": 404 },
    );
    const w = mountPage();
    await flushPromises();
    expect(w.find('[data-test="skills-unavailable"]').exists()).toBe(true);
    w.unmount();
  });
});

describe("agent form skills and servers", () => {
  const draft: PersonaDraft = {
    name: "Kai",
    color: "brand",
    soul: "s",
    harness: "claude",
    model: "",
    permission: "edits",
    mcp_allow: [],
    skills: [],
  };
  it("toggles installed skill names and says empty MCP means all", async () => {
    stubApi({
      "GET /api/v1/skills": {
        skills: [skill("a", { installed: true }), skill("b")],
      },
      "GET /api/v1/mcp-servers": { servers: [{ id: "m1", name: "github" }] },
    });
    const w = mount(AgentForm, {
      props: { initial: draft, submitLabel: (n: string) => `Create ${n}` },
    });
    await flushPromises();
    const chip = (t: string) =>
      w.findAll(".lg-chipbtn").find((b) => b.text() === t)!;
    expect(w.findAll(".lg-chipbtn").map((b) => b.text())).toEqual([
      "github",
      "a",
    ]);
    expect(w.text()).toContain(
      "None selected: this agent can use every server.",
    );
    await chip("a").trigger("click");
    await chip("github").trigger("click");
    await w.find("form").trigger("submit");
    expect(w.emitted("submit")![0]![0]).toMatchObject({
      skills: ["a"],
      mcp_allow: ["github"],
    });
  });
});

describe("MCP agents allowed", () => {
  it("patches the persona with the server added or removed, keeping other entries", async () => {
    const calls = stubApi({
      "PATCH /api/v1/personas/p1": { persona: persona("p1") },
    });
    const personas = usePersonas();
    personas.loaded = true;
    personas.personas = [
      persona("p1", { mcp_allow: ["jira", "mcp__github__list"] }),
      persona("p2", { mcp_allow: ["github", "jira"] }),
    ];
    const server = {
      id: "s1",
      name: "github",
      transport: "http",
      url: "u",
      args: [],
      roles: [],
      tools: [],
      secret_keys: [],
      status: "active",
      auth: "none",
    } as unknown as McpServer;
    const w = mount(McpServerRow, { props: { server, canManage: true } });
    await w.find('[data-test="mcp-agent-p1"]').trigger("click");
    await flushPromises();
    await w.find('[data-test="mcp-agent-p2"]').trigger("click");
    await flushPromises();
    const patches = calls.filter((c) => c.method === "PATCH");
    expect(patches[0]).toMatchObject({
      url: "/api/v1/personas/p1",
      body: { mcp_allow: ["jira", "mcp__github__list", "github"] },
    });
    expect(patches[1]).toMatchObject({
      url: "/api/v1/personas/p2",
      body: { mcp_allow: ["jira"] },
    });
  });
});
