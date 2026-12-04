import { createRouter, createWebHistory } from "vue-router";
import AppShell from "../layouts/AppShell.vue";
import { api, type WorkOrder } from "../../types/api";
import { legacyTabPath, woPath } from "../../features/projects/rail";
import { useChats } from "../../stores/chats";
import { threadPath } from "../../features/workspace/workspace";

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: "/welcome",
      name: "welcome",
      component: () => import("../../features/workspace/WelcomeView.vue"),
    },
    {
      path: "/settings/:page?",
      name: "settings",
      beforeEnter: (to) => {
        if (to.params.page) return true;
        if (to.query.mcp_oauth)
          return { path: "/settings/mcp", query: to.query };
        if (to.query.section === "connections") return "/settings/integrations";
        if (to.hash === "#agents") return "/settings/harnesses";
        return true;
      },
      component: () => import("../../features/workspace/SettingsPage.vue"),
    },
    {
      path: "/",
      component: AppShell,
      children: [
        {
          path: "",
          alias: "start",
          name: "start",
          meta: { bare: true, title: "New thread" },
          component: () => import("../../features/workspace/StartView.vue"),
        },
        {
          path: "spaces/:projectId/threads/:chatId",
          name: "thread",
          meta: { bare: true },
          component: () => import("../../features/workspace/ThreadView.vue"),
        },
        {
          path: "chats/:id?",
          name: "chats",
          redirect: (to) => {
            const id = String(to.params.id ?? "");
            if (!id) {
              const project = to.query.project;
              return {
                path: "/start",
                query: typeof project === "string" ? { space: project } : {},
              };
            }
            const chat = useChats().chats.find((c) => c.id === id);
            return threadPath({ id, project_id: chat?.project_id });
          },
        },
        {
          path: "tasks",
          name: "tasks",
          meta: { bare: true, title: "Tasks" },
          component: () => import("../../features/workspace/TasksView.vue"),
        },
        {
          path: "agents/new",
          name: "agent-new",
          meta: { bare: true, title: "Add an agent" },
          component: () => import("../../features/workspace/AgentFormView.vue"),
        },
        {
          path: "agents/:id",
          name: "agent",
          meta: { bare: true, title: "Agent" },
          component: () => import("../../features/workspace/AgentFormView.vue"),
        },
        {
          path: "overview",
          name: "overview",
          component: () => import("../../features/overview/OverviewView.vue"),
        },
        {
          path: "projects",
          name: "projects",
          component: () => import("../../features/projects/ProjectsView.vue"),
        },
        {
          path: "projects/:id",
          component: () =>
            import("../../features/projects/ProjectWorkspace.vue"),
          children: [
            {
              path: "",
              name: "project",
              component: () =>
                import("../../features/projects/FactoryOverview.vue"),
            },
            {
              path: "wo/:wo",
              name: "project-wo",
              component: () =>
                import("../../features/factory/work-orders/WorkOrderView.vue"),
            },
            {
              path: "pulls",
              name: "project-pulls",
              component: () =>
                import("../../features/projects/pulls/PullsView.vue"),
            },
            {
              path: "pulls/:number(\\d+)",
              name: "project-pull",
              component: () =>
                import("../../features/projects/pulls/PRView.vue"),
            },
            {
              path: "code/:folder?",
              name: "project-code",
              component: () => import("../../features/editor/CodeView.vue"),
            },
          ],
        },
        {
          path: "reviews",
          name: "reviews",
          component: () => import("../../features/projects/ReviewsView.vue"),
        },
        {
          path: "factory",
          redirect: (to) => {
            const { project, ...query } = to.query;
            return typeof project === "string" && project
              ? { path: `/projects/${project}`, query }
              : { path: "/projects", query };
          },
        },
        {
          path: "factory/:wo",
          name: "legacy-work-order",
          component: { render: () => null },
          beforeEnter: async (to) => {
            const id = String(to.params.wo);
            try {
              const res = await api.get<{ work_order: WorkOrder }>(
                `/api/v1/work-orders/${encodeURIComponent(id)}`,
              );
              return {
                path: woPath(res.work_order.project_id, id),
                query: to.query,
                replace: true,
              };
            } catch {
              return { path: "/projects", replace: true };
            }
          },
        },
        {
          path: "knowledge",
          name: "knowledge",
          component: () => import("../../features/knowledge/KnowledgeView.vue"),
        },
      ],
    },
    { path: "/:pathMatch(.*)*", redirect: "/" },
  ],
});

router.beforeEach((to) => {
  if (to.name !== "project" || !to.query.tab) return true;
  const target = legacyTabPath(String(to.params.id), to.query.tab);
  if (!target) return true;
  const query = { ...to.query };
  delete query.tab;
  return { path: target, query, replace: true };
});
