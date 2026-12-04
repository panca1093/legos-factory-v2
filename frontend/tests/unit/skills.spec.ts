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
  last_synced_at: null,
  last_error: "",
  skill_count: 0,
  installed_count: 0,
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

  it("is unavailable on 503 and surfaces a failed source list", async () => {
    stubApi(
      { "GET /api/v1/skills": { skills: [] } },
      { "GET /api/v1/skill-sources": 503 },
    );
    const s = useSkills();
    await s.load();
    expect(s.unavailable).toBe(true);
    stubApi(
      { "GET /api/v1/skills": { skills: [] } },
      { "GET /api/v1/skill-sources": 500 },
    );
    await s.load();
    expect(s.unavailable).toBe(false);
    expect(s.loadError).toBe("nope");
  });

  it("keeps plugins from add responses and reloads after a failure", async () => {
    const calls = stubApi(
      {
        "POST /api/v1/skill-sources": {
          source: source(),
          skills: [],
          plugins: [
            { name: "q", description: "d", skills: [], skipped: ["x"] },
          ],
          skipped: ["bad"],
        },
      },
      { "POST /api/v1/skill-sources/src1/sync": 500 },
    );
    const s = useSkills();
    await s.addSource("marketplace", "o/r");
    expect(s.pluginsBySource.src1![0]!.name).toBe("q");
    expect(s.skipped).toEqual(["bad", "q: x"]);
    await expect(s.sync("src1")).rejects.toThrow();
    expect(calls.filter((c) => c.url === "/api/v1/skills")).toHaveLength(2);
  });

  it("installs by id and installs a plugin through the plugin endpoint", async () => {
    const calls = stubApi({});
    const s = useSkills();
    const selection = [{ id: "x", revision: "r1" }, { id: "y", revision: "r2" }];
    await s.install(selection);
    await s.installPlugin("src1", "my plugin", selection);
    const posts = calls.filter((c) => c.method === "POST").map((c) => c.url);
    expect(posts).toEqual([
      "/api/v1/skills/x/install",
      "/api/v1/skills/y/install",
      "/api/v1/skill-sources/src1/plugins/my%20plugin/install",
    ]);
    expect(calls.filter((c) => c.method === "POST").map((c) => c.body)).toEqual([
      { revision: "r1" },
      { revision: "r2" },
      { revisions: { x: "r1", y: "r2" } },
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
      "GET /api/v1/skill-sources": { sources: [source()] },
    });
    useSkills().pluginsBySource = {
      src1: [{ name: "quality", description: "QA tools", skills: ["lint"] }],
    };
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
      "GET /api/v1/skill-sources": { sources: [] },
      "POST /api/v1/skill-sources": {
        source: source({ id: "cc", name: "Claude Code", kind: "claude_code" }),
        skills: [
          skill("mine", { source_id: "cc", source_kind: "claude_code" }),
        ],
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

  const gitRoutes = {
    "GET /api/v1/skills": { skills: [] },
    "GET /api/v1/skill-sources": { sources: [] },
    "POST /api/v1/skill-sources": {
      source: source({ id: "g", kind: "git", ref: "o/g", name: "o/g" }),
      skills: [skill("gs", { source_id: "g", source_kind: "git" })],
      skipped: ["broken dir"],
    },
  };
  async function importGit(w: ReturnType<typeof mountPage>) {
    await w.find('input[aria-label^="Git repository"]').setValue("o/g");
    await w.findAll("form").at(-1)!.trigger("submit");
    await flushPromises();
  }

  it("confirms a git import before installing and shows what was skipped", async () => {
    const calls = stubApi(gitRoutes);
    const w = mountPage();
    await flushPromises();
    await importGit(w);
    expect(posts(calls)).toEqual(["/api/v1/skill-sources"]);
    expect(document.body.textContent).toContain("gs does things");
    expect(w.text()).toContain("broken dir");
    (
      document.querySelector('[data-test="confirm-install"]') as HTMLElement
    ).click();
    await flushPromises();
    expect(posts(calls)).toContain("/api/v1/skills/gs/install");
    w.unmount();
  });

  it("installs nothing when the confirm is cancelled", async () => {
    const calls = stubApi(gitRoutes);
    const w = mountPage();
    await flushPromises();
    await importGit(w);
    const cancel = [...document.querySelectorAll("button")].find(
      (b) => b.textContent === "Cancel",
    ) as HTMLElement;
    cancel.click();
    await flushPromises();
    expect(posts(calls)).toEqual(["/api/v1/skill-sources"]);
    w.unmount();
  });

  it("shows a rejected import in the alert next to the add form", async () => {
    stubApi(gitRoutes, { "POST /api/v1/skill-sources": 400 });
    const w = mountPage();
    await flushPromises();
    await importGit(w);
    expect(w.find('[data-test="add-error"]').text()).toBe("nope");
    w.unmount();
  });

  it("syncs an existing source instead of adding it again", async () => {
    const calls = stubApi({
      ...gitRoutes,
      "GET /api/v1/skill-sources": {
        sources: [source({ id: "g", kind: "git", ref: "o/g", name: "o/g" })],
      },
      "POST /api/v1/skill-sources/g/sync":
        gitRoutes["POST /api/v1/skill-sources"],
    });
    const w = mountPage();
    await flushPromises();
    await importGit(w);
    expect(posts(calls)).toEqual(["/api/v1/skill-sources/g/sync"]);
    expect(document.body.textContent).toContain("gs does things");
    w.unmount();
  });

  it("warns before uninstalling a skill agents use", async () => {
    const calls = stubApi({
      "GET /api/v1/skills": {
        skills: [skill("a", { installed: true, used_by: ["Kai", "Mo"] })],
      },
      "GET /api/v1/skill-sources": { sources: [source()] },
    });
    const confirm = vi.fn().mockReturnValueOnce(false).mockReturnValue(true);
    vi.stubGlobal("confirm", confirm);
    const w = mountPage();
    await flushPromises();
    const btn = w.find('button[aria-label="Uninstall a"]');
    await btn.trigger("click");
    expect(confirm).toHaveBeenCalledWith(
      "Used by Kai, Mo. They lose this skill.",
    );
    expect(posts(calls)).toEqual([]);
    await btn.trigger("click");
    await flushPromises();
    expect(posts(calls)).toEqual(["/api/v1/skills/a/uninstall"]);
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
  it("keeps the last restricted MCP server selected", async () => {
    stubApi({
      "GET /api/v1/mcp-servers": {
        servers: [{ id: "m1", name: "github" }, { id: "m2", name: "docs" }],
      },
    });
    const w = mount(AgentForm, {
      props: { initial: { ...draft, mcp_allow: ["github"] }, submitLabel: () => "Save" },
    });
    await flushPromises();
    await w.findAll(".lg-chipbtn").find((b) => b.text() === "github")!.trigger("click");
    expect(w.get('[role="alert"]').text()).toContain("Pick another server first.");
    await w.find("form").trigger("submit");
    expect(w.emitted("submit")?.[0]?.[0]).toMatchObject({ mcp_allow: ["github"] });
  });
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

describe("agent form missing skills", () => {
  it("shows a chosen but uninstalled skill as missing and lets it be removed", async () => {
    stubApi({
      "GET /api/v1/skills": { skills: [skill("a", { installed: true })] },
      "GET /api/v1/mcp-servers": { servers: [] },
    });
    const w = mount(AgentForm, {
      props: {
        initial: {
          name: "Kai",
          color: "brand",
          soul: "s",
          harness: "claude",
          model: "",
          permission: "edits",
          mcp_allow: [],
          skills: ["gone"],
        },
        submitLabel: (n: string) => `Create ${n}`,
      },
    });
    await flushPromises();
    const chip = w
      .findAll(".lg-chipbtn")
      .find((b) => b.text() === "gone (missing)")!;
    await chip.trigger("click");
    await w.find("form").trigger("submit");
    expect(w.emitted("submit")![0]![0]).toMatchObject({ skills: [] });
  });
});

describe("MCP agents allowed", () => {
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
  function setup(personaList: Persona[], confirm = true) {
    const calls = stubApi({
      "PATCH /api/v1/personas/p1": { persona: persona("p1") },
      "PATCH /api/v1/personas/p2": { persona: persona("p2") },
    });
    const ask = vi.fn().mockReturnValue(confirm);
    vi.stubGlobal("confirm", ask);
    const personas = usePersonas();
    personas.loaded = true;
    personas.personas = personaList;
    const w = mount(McpServerRow, {
      props: { server, canManage: true, serverNames: ["github", "jira"] },
    });
    const patches = () => calls.filter((c) => c.method === "PATCH");
    return { w, ask, patches, calls };
  }

  it("adds or removes the server, keeping other entries", async () => {
    const { w, patches } = setup([
      persona("p1", { mcp_allow: ["jira"] }),
      persona("p2", { mcp_allow: ["github", "jira", "mcp__jira__x"] }),
    ]);
    await w.find('[data-test="mcp-agent-p1"]').trigger("click");
    await flushPromises();
    await w.find('[data-test="mcp-agent-p2"]').trigger("click");
    await flushPromises();
    expect(patches()[0]!.body).toEqual({ mcp_allow: ["jira", "github"] });
    expect(patches()[1]!.body).toEqual({ mcp_allow: ["jira", "mcp__jira__x"] });
  });

  it("shows an agent with no entries as on and turning it off allows all other servers", async () => {
    const { w, ask, patches } = setup([persona("p1")]);
    const chip = w.find('[data-test="mcp-agent-p1"]');
    expect(chip.attributes("aria-pressed")).toBe("true");
    await chip.trigger("click");
    await flushPromises();
    expect(ask).toHaveBeenCalledWith(
      "p1 can use every server now. Allow all except github?",
    );
    expect(patches()[0]!.body).toEqual({ mcp_allow: ["jira"] });
  });

  it("changes nothing when the confirm is declined", async () => {
    const { w, patches } = setup([persona("p1")], false);
    await w.find('[data-test="mcp-agent-p1"]').trigger("click");
    await flushPromises();
    expect(patches()).toEqual([]);
  });

  it("shows tool-only entries as partial and asks before widening to the whole server", async () => {
    const { w, ask, patches } = setup([
      persona("p1", { mcp_allow: ["jira", "mcp__github__list"] }),
    ]);
    const p1 = w.find('[data-test="mcp-agent-p1"]');
    expect(p1.attributes("data-access")).toBe("partial");
    expect(p1.attributes("aria-pressed")).toBe("mixed");
    await p1.trigger("click");
    await flushPromises();
    expect(ask).toHaveBeenCalledOnce();
    expect(patches()[0]!.body).toEqual({ mcp_allow: ["jira", "github"] });
  });

  it("turning off removes the server and every tool entry of it", async () => {
    const { w, patches } = setup([
      persona("p1", {
        mcp_allow: ["jira", "github", "mcp__github__list", "mcp__jira__x"],
      }),
    ]);
    await w.find('[data-test="mcp-agent-p1"]').trigger("click");
    await flushPromises();
    expect(patches()[0]!.body).toEqual({
      mcp_allow: ["jira", "mcp__jira__x"],
    });
  });

  it("refuses to remove an agent's last server instead of widening it", async () => {
    const { w, patches } = setup([persona("p1", { mcp_allow: ["github"] })]);
    await w.find('[data-test="mcp-agent-p1"]').trigger("click");
    await flushPromises();
    expect(patches()).toHaveLength(0);
    expect(w.text()).toContain("Pick another server for");
  });

  it("disables an agent's chip while its patch runs", async () => {
    const { w } = setup([persona("p1", { mcp_allow: ["jira"] })]);
    usePersonas().pending.p1 = true;
    await flushPromises();
    expect(
      w.find('[data-test="mcp-agent-p1"]').attributes("disabled"),
    ).toBeDefined();
  });
});
