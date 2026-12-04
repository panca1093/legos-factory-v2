import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { beforeEach, expect, it, vi } from "vitest";
import AppShell from "../../src/app/layouts/AppShell.vue";
import { useFactory } from "../../src/stores/factory";
import { useSession } from "../../src/stores/session";
beforeEach(() => {
  setActivePinia(createPinia());
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue({
      ok: true,
      text: async () =>
        JSON.stringify({
          projects: [],
          work_orders: [],
          metrics: {},
          budget: {},
          usage: {},
        }),
    }),
  );
});
it("shows the desktop shell: sidebar, titlebar, palette shortcut and theme toggle", async () => {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div />" } }],
  });
  await router.push("/tasks");
  await router.isReady();
  useSession().user = { id: "u", name: "Panca", email: "p@x", role: "OWNER" };
  const f = useFactory();
  vi.spyOn(f, "refreshProjects").mockResolvedValue();
  vi.spyOn(f, "refreshWorkOrders").mockResolvedValue();
  vi.spyOn(f, "refreshOverview").mockResolvedValue();
  const w = mount(AppShell, {
    global: { plugins: [router] },
    attachTo: document.body,
  });
  await flushPromises();
  expect(w.find(".lg-titlebar").exists()).toBe(true);
  expect(w.find(".lg-side-search").exists()).toBe(true);
  expect(w.find('[aria-label="Account menu"]').exists()).toBe(true);
  document.dispatchEvent(
    new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true }),
  );
  await flushPromises();
  expect(document.querySelector('[role="dialog"]')?.textContent).toContain(
    "Search everything",
  );
  document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
  await flushPromises();
  await w.find('[aria-label="Switch theme"]').trigger("click");
  expect(document.documentElement.dataset.theme).toBe("dark");
  w.unmount();
  document.body.innerHTML = "";
});
it("lists API-key accounts with their last 7 days of usage", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => ({
      ok: true,
      text: async () =>
        JSON.stringify(
          url.endsWith("/agents")
            ? {
                agents: [
                  {
                    id: "claude",
                    name: "Claude",
                    installed: true,
                    enabled: true,
                    accounts: [
                      {
                        id: "system",
                        label: "System default",
                        active: true,
                        status: "signed_in",
                        usage: { session: { used_pct: 2 } },
                      },
                      {
                        id: "ds",
                        label: "deepseek",
                        active: false,
                        status: "signed_in",
                        api: { host: "api.deepseek.com", models: {} },
                      },
                    ],
                  },
                ],
              }
            : url.includes("/usage/summary")
              ? {
                  accounts: [
                    {
                      agent: "claude",
                      account_id: "ds",
                      tokens_in: 269000,
                      tokens_out: 625,
                      runs: 2,
                    },
                  ],
                }
              : { projects: [], work_orders: [] },
        ),
    })),
  );
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div />" } }],
  });
  await router.push("/");
  await router.isReady();
  const f = useFactory();
  vi.spyOn(f, "refreshProjects").mockResolvedValue();
  vi.spyOn(f, "refreshWorkOrders").mockResolvedValue();
  vi.spyOn(f, "refreshOverview").mockResolvedValue();
  vi.spyOn(f, "refreshUsage").mockResolvedValue();
  const w = mount(AppShell, { global: { plugins: [router] } });
  await flushPromises();
  const row = w.find('[data-api-account="claude/ds"]');
  expect(row.text()).toContain("deepseek");
  expect(row.findAll(".uc-mini").map((m) => m.text())).toEqual([
    "7d 270K",
    "2 runs",
  ]);
  expect(row.attributes("title")).toContain("api.deepseek.com");
  expect(row.find(".uc-ava").text()).toBe("D");
  expect(row.text()).not.toContain("$");
  w.unmount();
});

it("shows compact agent limits and opens the detail panel", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => ({
      ok: true,
      text: async () =>
        JSON.stringify(
          url.endsWith("/agents")
            ? {
                agents: [
                  {
                    id: "claude",
                    name: "Claude",
                    installed: true,
                    enabled: true,
                    accounts: [
                      {
                        id: "a",
                        label: "System default",
                        active: true,
                        status: "signed_in",
                        usage: {
                          session: { used_pct: 42 },
                          week: { used_pct: 93 },
                        },
                      },
                    ],
                  },
                  {
                    id: "codex",
                    name: "Codex",
                    installed: true,
                    enabled: false,
                    accounts: [],
                  },
                ],
              }
            : { projects: [], work_orders: [] },
        ),
    })),
  );
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div />" } }],
  });
  await router.push("/");
  await router.isReady();
  const f = useFactory();
  vi.spyOn(f, "refreshProjects").mockResolvedValue();
  vi.spyOn(f, "refreshWorkOrders").mockResolvedValue();
  vi.spyOn(f, "refreshOverview").mockResolvedValue();
  vi.spyOn(f, "refreshUsage").mockResolvedValue();
  const w = mount(AppShell, {
    global: { plugins: [router] },
    attachTo: document.body,
  });
  await flushPromises();
  const rows = w.findAll(".uc-row");
  expect(rows.map((r) => r.attributes("data-agent"))).toEqual(["claude"]);
  expect(rows[0].text()).toContain("5h");
  expect(rows[0].text()).toContain("42%");
  expect(rows[0].text()).toContain("93%");
  expect(w.find(".usage-card").text()).not.toContain("$");
  await rows[0].trigger("click");
  const panel = document.body.querySelector(".uc-panel")!;
  expect(panel.textContent).toContain("System default");
  expect(
    [...panel.querySelectorAll('[role="progressbar"]')].map((b) =>
      b.getAttribute("aria-label"),
    ),
  ).toEqual(["Claude Session limit used", "Claude Weekly limit used"]);
  expect(panel.querySelectorAll("i.high")).toHaveLength(1);
  document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
  await flushPromises();
  expect(document.body.querySelector(".uc-panel")).toBeNull();
  w.unmount();
});
