<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { RouterView, useRoute, useRouter } from "vue-router";
import { LogOut, Moon, PanelLeft, PanelRight, Sun } from "lucide-vue-next";
import { inMonaco } from "./inMonaco";
import { useSession } from "../../stores/session";
import { useFactory } from "../../stores/factory";
import { useChats } from "../../stores/chats";
import { usePersonas } from "../../stores/personas";
import { useTheme } from "../../composables/useTheme";
import { useWorkspaceUi } from "../../composables/workspaceUi";
import { chatTitle } from "../../features/chats/chatUtils";
import { GENERAL_SPACE } from "../../features/workspace/workspace";
import AddProjectDialog from "../../features/factory/work-orders/AddProjectDialog.vue";
import ProjectRail from "../../features/projects/ProjectRail.vue";
import IconButton from "../../components/ui/IconButton.vue";
import Popover from "../../components/ui/Popover.vue";
import Toast from "../../components/ui/Toast.vue";
import CommandPalette from "./CommandPalette.vue";
import ShellSidebar from "./ShellSidebar.vue";

const session = useSession(),
  factory = useFactory(),
  chats = useChats(),
  personas = usePersonas(),
  route = useRoute(),
  router = useRouter(),
  ui = useWorkspaceUi();
const { theme, toggleTheme } = useTheme();
const menuOpen = ref(false),
  error = ref("");

const isThread = computed(() => route.name === "thread");
const inProject = computed(() => /^\/projects\/[^/]+/.test(route.path));
const bare = computed(() => !!route.meta.bare);
const crumb = computed(() => {
  if (!isThread.value) {
    const title = String(route.meta.title ?? "Legos");
    return title === "Legos" ? ["Legos"] : ["Legos", title];
  }
  const space = String(route.params.projectId);
  const chat = chats.chats.find((c) => c.id === route.params.chatId);
  return [
    space === GENERAL_SPACE
      ? "No space"
      : (factory.projects.find((p) => p.id === space)?.name ?? space),
    chatTitle(chat),
  ];
});
const initials = computed(
  () =>
    session.user?.name
      .split(" ")
      .slice(0, 2)
      .map((n) => n[0])
      .join("") ?? "?",
);

function shortcut(e: KeyboardEvent) {
  if (!(e.metaKey || e.ctrlKey) || inMonaco(e)) return;
  const key = e.key.toLowerCase();
  const target: Record<string, () => void> = {
    k: () => (ui.paletteOpen.value = !ui.paletteOpen.value),
    ",": () => void router.push("/settings"),
    n: () => void router.push("/start"),
    o: () => {
      ui.addSpaceStart.value = "";
      ui.addSpaceOpen.value = true;
    },
  };
  if (!target[key]) return;
  e.preventDefault();
  target[key]();
}
onMounted(async () => {
  document.addEventListener("keydown", shortcut);
  const [, ...rest] = await Promise.allSettled([
    personas.load(),
    factory.refreshProjects(),
    factory.refreshWorkOrders(),
    factory.refreshUsage(),
    chats.refresh(),
  ]);
  if (personas.needsOnboarding && route.name !== "welcome")
    void router.replace("/welcome");
  const bad = rest.find(
    (r) => r.status === "rejected" && r.reason instanceof Error,
  ) as PromiseRejectedResult | undefined;
  if (bad) error.value = (bad.reason as Error).message;
});
onBeforeUnmount(() => document.removeEventListener("keydown", shortcut));
async function logout() {
  try {
    await session.logout();
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}
</script>
<template>
  <a class="skip" href="#main">Skip to content</a>
  <div class="lg-app">
    <header class="lg-titlebar">
      <IconButton
        class="lg-tb-btn"
        :label="ui.sideOpen.value ? 'Hide sidebar' : 'Show sidebar'"
        :aria-pressed="ui.sideOpen.value"
        @click="ui.sideOpen.value = !ui.sideOpen.value"
        ><PanelLeft class="icon"
      /></IconButton>
      <div class="crumb">
        <template v-for="(c, i) in crumb" :key="i">
          <span v-if="i" aria-hidden="true">/</span>
          <b v-if="i === crumb.length - 1">{{ c }}</b>
          <span v-else>{{ c }}</span>
        </template>
      </div>
      <IconButton
        v-if="isThread"
        class="lg-tb-btn"
        :class="{ on: ui.panelOpen.value }"
        label="Toggle agent panel"
        :aria-pressed="ui.panelOpen.value"
        @click="ui.panelOpen.value = !ui.panelOpen.value"
        ><PanelRight class="icon"
      /></IconButton>
      <IconButton class="lg-tb-btn" label="Switch theme" @click="toggleTheme"
        ><Moon v-if="theme === 'light'" class="icon" /><Sun v-else class="icon"
      /></IconButton>
      <Popover v-model:open="menuOpen">
        <template #trigger="{ toggle }">
          <button
            type="button"
            class="lg-avatar sm"
            style="border: 0; cursor: pointer"
            aria-label="Account menu"
            :aria-expanded="menuOpen"
            @click="toggle"
          >
            {{ initials }}
          </button>
        </template>
        <div class="head">
          <strong>{{ session.user?.name }}</strong><small>{{
            session.user?.role.toLowerCase()
          }}</small>
        </div>
        <button type="button" @click="logout">
          <LogOut class="icon" />Sign out
        </button>
      </Popover>
    </header>
    <div class="lg-shell" :class="{ 'no-side': !ui.sideOpen.value }">
      <template v-if="ui.sideOpen.value">
        <aside v-if="inProject" class="lg-side" aria-label="Project sidebar">
          <ProjectRail @hide="ui.sideOpen.value = false" />
        </aside>
        <ShellSidebar v-else />
      </template>
      <main id="main" class="lg-content" tabindex="-1">
        <div v-if="error" class="error-state" role="alert">
          {{ error
          }}<button class="btn small" @click="router.go(0)">
            Reload workspace
          </button>
        </div>
        <RouterView v-if="bare" />
        <div v-else class="lg-legacy">
          <div class="page"><RouterView /></div>
        </div>
      </main>
    </div>
  </div>
  <Toast />
  <CommandPalette />
  <AddProjectDialog
    v-if="ui.addSpaceOpen.value"
    :open="ui.addSpaceOpen.value"
    :start="ui.addSpaceStart.value || undefined"
    @close="ui.addSpaceOpen.value = false"
    @created="
      (id) => {
        ui.addSpaceOpen.value = false;
        ui.addSpaceStart.value = '';
        router.push({ path: '/start', query: { space: id } });
      }
    "
  />
</template>
