<script setup lang="ts">
import { computed, ref } from "vue";
import { RouterLink, useRoute } from "vue-router";
import { Folder, ListChecks, Plus, Search, Settings } from "lucide-vue-next";
import { useChats, type Chat } from "../../stores/chats";
import { useFactory } from "../../stores/factory";
import { usePersonas } from "../../stores/personas";
import { useWorkspaceUi } from "../../composables/workspaceUi";
import { chatTitle } from "../../features/chats/chatUtils";
import {
  GENERAL_SPACE,
  initial,
  personaColor,
  threadPath,
} from "../../features/workspace/workspace";
import UsageCard from "./UsageCard.vue";

const chats = useChats(),
  factory = useFactory(),
  personas = usePersonas(),
  route = useRoute(),
  ui = useWorkspaceUi();
const LIMIT = 8;
const toggled = ref<Record<string, boolean>>({}),
  more = ref<Record<string, boolean>>({});

const activeSpace = computed(() =>
  route.name === "thread" ? String(route.params.projectId) : "",
);
const pending = (c: Chat) =>
  c.id in chats.messages
    ? new Set(
        [
          ...chats.messages[c.id].flatMap((m) => m.permissions ?? []),
          ...(chats.held[c.id] ?? []),
        ]
          .filter((p) => p.state === "pending" || p.state === "answering")
          .map((p) => p.id),
      ).size
    : (c.pending_approvals ?? 0);
const spaces = computed(() => {
  const by = new Map<string, Chat[]>();
  for (const c of chats.chats) {
    const k = c.project_id || GENERAL_SPACE;
    by.set(k, [...(by.get(k) ?? []), c]);
  }
  const list = factory.projects.map((p) => ({
    id: p.id,
    name: p.name,
    path: p.repo_url.split("/").filter(Boolean).pop() ?? "",
    chats: by.get(p.id) ?? [],
  }));
  const loose = by.get(GENERAL_SPACE);
  return loose
    ? [...list, { id: GENERAL_SPACE, name: "No space", path: "", chats: loose }]
    : list;
});
const isOpen = (id: string) => toggled.value[id] ?? activeSpace.value === id;
const shown = (id: string, list: Chat[]) =>
  more.value[id] ? list : list.slice(0, LIMIT);

function status(p: { id: string; status: string }) {
  const mine = chats.chats.filter((c) => c.persona_id === p.id);
  if (mine.some((c) => pending(c))) return "waiting";
  if (mine.some((c) => chats.busy[c.id])) return "working";
  return p.status === "ready" ? "idle" : p.status;
}
const statusText: Record<string, string> = {
  working: "Working",
  waiting: "Waiting for you",
  idle: "Ready",
};
</script>
<template>
  <aside class="lg-side" aria-label="Workspace">
    <button
      type="button"
      class="lg-side-search"
      aria-label="Search"
      @click="ui.paletteOpen.value = true"
    >
      <Search class="icon" aria-hidden="true" />Search
      <span class="lg-kbd"><kbd>⌘</kbd><kbd>K</kbd></span>
    </button>
    <nav class="lg-side-group" aria-label="Workspace" style="margin-top: 8px">
      <RouterLink to="/tasks" class="lg-side-nav" active-class="on"
        ><ListChecks class="icon" aria-hidden="true" />Tasks<span class="soon"
          >soon</span
        ></RouterLink
      >
    </nav>

    <div class="lg-side-label">
      Agents
      <RouterLink
        to="/agents/new"
        class="lg-icon-btn"
        aria-label="Add an agent"
        title="Add an agent"
        ><Plus class="icon" aria-hidden="true"
      /></RouterLink>
    </div>
    <div class="lg-side-group">
      <RouterLink
        v-for="p in personas.personas"
        :key="p.id"
        :to="`/agents/${p.id}`"
        class="lg-agent-row"
        active-class="on"
      >
        <span
          class="lg-avatar sm"
          :style="{ background: personaColor(p.color) }"
          aria-hidden="true"
          >{{ initial(p.name) }}</span
        >
        <span class="tx"
          ><span class="nm">{{ p.name }}</span
          ><span class="st">{{ statusText[status(p)] ?? "Ready" }}</span></span
        >
        <i class="lg-sdot" :class="status(p)" aria-hidden="true"></i>
      </RouterLink>
      <p
        v-if="!personas.personas.length"
        class="lg-hint"
        style="padding: 4px 8px"
      >
        No agents yet.
      </p>
    </div>

    <div class="lg-side-label">
      Spaces
      <RouterLink
        to="/start"
        class="lg-icon-btn"
        aria-label="New thread in a space"
        title="New thread"
        ><Plus class="icon" aria-hidden="true"
      /></RouterLink>
    </div>
    <div class="lg-side-group">
      <template v-for="s in spaces" :key="s.id">
        <button
          type="button"
          class="lg-space"
          :class="{ on: activeSpace === s.id }"
          :aria-expanded="isOpen(s.id)"
          @click="toggled[s.id] = !isOpen(s.id)"
        >
          <Folder class="icon" aria-hidden="true" />{{ s.name
          }}<span class="path">{{ s.path }}</span>
        </button>
        <div v-if="isOpen(s.id)" class="lg-threads">
          <RouterLink
            v-for="c in shown(s.id, s.chats)"
            :key="c.id"
            :to="threadPath(c)"
            class="lg-thread-row"
            active-class="active"
          >
            <span>{{ chatTitle(c) }}</span>
            <i
              v-if="chats.busy[c.id]"
              class="lg-live"
              role="img"
              aria-label="Working"
            ></i>
            <span
              v-if="pending(c)"
              class="flag"
              :aria-label="`${pending(c)} waiting for you`"
              >{{ pending(c) }}</span
            >
          </RouterLink>
          <button
            v-if="s.chats.length > LIMIT && !more[s.id]"
            type="button"
            class="lg-thread-row"
            @click="more[s.id] = true"
          >
            Show {{ s.chats.length - LIMIT }} more
          </button>
          <p v-if="!s.chats.length" class="lg-hint" style="padding: 4px 8px">
            No threads yet.
          </p>
        </div>
      </template>
      <p v-if="!spaces.length" class="lg-hint" style="padding: 4px 8px">
        Add a folder as a space to start.
      </p>
    </div>

    <div class="lg-side-foot">
      <RouterLink to="/settings" class="lg-side-nav" active-class="on"
        ><Settings class="icon" aria-hidden="true" />Factory<span class="lg-kbd"
          ><kbd>⌘</kbd><kbd>,</kbd></span
        ></RouterLink
      >
      <UsageCard />
    </div>
  </aside>
</template>
