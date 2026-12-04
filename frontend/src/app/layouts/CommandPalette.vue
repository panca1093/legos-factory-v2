<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useRouter } from "vue-router";
import AppDialog from "../../components/ui/AppDialog.vue";
import SearchField from "../../components/ui/SearchField.vue";
import { useChats } from "../../stores/chats";
import { useFactory } from "../../stores/factory";
import { usePersonas } from "../../stores/personas";
import { useWorkspaceUi } from "../../composables/workspaceUi";
import { chatTitle } from "../../features/chats/chatUtils";
import { threadPath } from "../../features/workspace/workspace";
import { woPath } from "../../features/projects/rail";

interface Item {
  group: string;
  label: string;
  hint?: string;
  run: () => void;
}
const router = useRouter(),
  chats = useChats(),
  factory = useFactory(),
  personas = usePersonas(),
  ui = useWorkspaceUi();
const query = ref(""),
  active = ref(0);

const go = (path: string) => () => void router.push(path);
const items = computed<Item[]>(() => [
  {
    group: "Actions",
    label: "Add an agent",
    run: go("/agents/new"),
  },
  {
    group: "Actions",
    label: "Add folder as space…",
    run: () => {
      ui.addSpaceStart.value = "";
      ui.addSpaceOpen.value = true;
    },
  },
  { group: "Actions", label: "New thread", run: go("/start") },
  { group: "Actions", label: "Open Factory settings", run: go("/settings") },
  {
    group: "Actions",
    label: "Add a skill marketplace",
    run: go("/settings/skills?add=marketplace"),
  },
  {
    group: "Actions",
    label: "Import skills from Claude Code",
    run: go("/settings/skills?add=claude_code"),
  },
  ...chats.chats.map((c) => ({
    group: "Threads",
    label: chatTitle(c),
    hint: factory.projects.find((p) => p.id === c.project_id)?.name,
    run: go(threadPath(c)),
  })),
  ...personas.personas.map((p) => ({
    group: "Agents",
    label: p.name,
    hint: p.harness,
    run: go(`/agents/${p.id}`),
  })),
  { group: "Views", label: "Projects", run: go("/projects") },
  { group: "Views", label: "Reviews", run: go("/reviews") },
  { group: "Views", label: "Knowledge", run: go("/knowledge") },
  { group: "Views", label: "Overview", run: go("/overview") },
  ...factory.projects.flatMap((p) => [
    {
      group: "Views",
      label: `${p.name} · work orders`,
      run: go(`/projects/${p.id}`),
    },
    {
      group: "Views",
      label: `${p.name} · editor`,
      run: go(`/projects/${p.id}/code`),
    },
  ]),
  ...factory.workOrders.map((w) => ({
    group: "Work orders",
    label: w.title,
    hint: w.id,
    run: go(woPath(w.project_id, w.id)),
  })),
]);
const results = computed(() => {
  const q = query.value.trim().toLowerCase();
  const hit = q
    ? items.value.filter((i) =>
        `${i.label} ${i.hint ?? ""}`.toLowerCase().includes(q),
      )
    : items.value.filter((i) => i.group !== "Work orders");
  const seen: Record<string, number> = {};
  return hit.filter((i) => (seen[i.group] = (seen[i.group] ?? 0) + 1) <= 8);
});
const groups = computed(() => {
  const out: { name: string; items: { item: Item; index: number }[] }[] = [];
  results.value.forEach((item, index) => {
    let g = out.find((x) => x.name === item.group);
    if (!g) out.push((g = { name: item.group, items: [] }));
    g.items.push({ item, index });
  });
  return out;
});

watch(
  () => ui.paletteOpen.value,
  (open) => {
    if (open) query.value = "";
  },
);
watch(query, () => (active.value = 0));
function choose(i: Item | undefined) {
  if (!i) return;
  ui.paletteOpen.value = false;
  i.run();
}
function key(e: KeyboardEvent) {
  const n = results.value.length;
  if (e.key === "ArrowDown") active.value = (active.value + 1) % Math.max(n, 1);
  else if (e.key === "ArrowUp")
    active.value = (active.value - 1 + Math.max(n, 1)) % Math.max(n, 1);
  else if (e.key === "Enter") choose(results.value[active.value]);
  else return;
  e.preventDefault();
}
</script>
<template>
  <AppDialog
    :open="ui.paletteOpen.value"
    title="Search everything"
    subtitle="Threads, agents, views and actions"
    @close="ui.paletteOpen.value = false"
  >
    <div @keydown="key">
      <SearchField
        v-model="query"
        style="margin-bottom: 12px"
        label="Search threads, agents and actions"
        placeholder="Search threads, agents, actions…"
      />
      <div class="lg-palette" role="listbox" aria-label="Results">
        <template v-for="g in groups" :key="g.name">
          <div class="grp">{{ g.name }}</div>
          <button
            v-for="r in g.items"
            :key="r.index"
            type="button"
            role="option"
            :aria-selected="r.index === active"
            :class="{ on: r.index === active }"
            @click="choose(r.item)"
            @mousemove="active = r.index"
          >
            {{ r.item.label
            }}<small v-if="r.item.hint">{{ r.item.hint }}</small>
          </button>
        </template>
        <p v-if="!results.length" class="lg-hint" style="padding: 8px">
          Nothing matches.
        </p>
      </div>
    </div>
  </AppDialog>
</template>
