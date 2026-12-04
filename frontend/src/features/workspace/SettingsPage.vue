<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { RouterLink, useRoute, useRouter } from "vue-router";
import { ArrowLeft, ArrowDown, ArrowUp } from "lucide-vue-next";
import Button from "../../components/ui/Button.vue";
import SearchField from "../../components/ui/SearchField.vue";
import { useFactory } from "../../stores/factory";
import { useSession } from "../../stores/session";
import { usePersonas } from "../../stores/personas";
import type { RuntimeInfo, Settings } from "../../types/api";
import AgentsSection from "../settings/AgentsSection.vue";
import ConnectionsSection from "../settings/ConnectionsSection.vue";
import "../settings/settings.css";
import { permissionLabel } from "./workspace";

const factory = useFactory(),
  session = useSession(),
  personas = usePersonas(),
  route = useRoute(),
  router = useRouter();
const query = ref(""),
  settings = ref<Settings | null>(null),
  runtime = ref<RuntimeInfo | null>(null),
  error = ref("");

const READ_ONLY_SHELL = [
  "ls",
  "cat",
  "head",
  "tail",
  "wc",
  "grep",
  "rg",
  "find",
  "pwd",
  "echo",
  "which",
  "tree",
  "stat",
  "du",
  "diff",
  "git status",
  "git diff",
  "git log",
  "git show",
  "git branch",
  "go test",
  "go vet",
];
const nav = [
  { group: "Agents", id: "agents", label: "Agents" },
  { group: "Agents", id: "harnesses", label: "Harnesses and accounts" },
  { group: "Connections", id: "mcp", label: "MCP servers" },
  { group: "Connections", id: "skills", label: "Skills" },
  { group: "Knowledge", id: "memory", label: "Memory" },
  { group: "Safety", id: "permissions", label: "Permissions" },
];
const page = computed(() => String(route.params.page || "agents"));
const shown = computed(() => {
  const q = query.value.trim().toLowerCase();
  return q
    ? nav.filter((n) => `${n.label} ${n.group}`.toLowerCase().includes(q))
    : nav;
});
const groups = computed(() => [...new Set(shown.value.map((n) => n.group))]);
const title = computed(
  () => nav.find((n) => n.id === page.value)?.label ?? "Settings",
);

async function move(i: number, by: -1 | 1) {
  const list = [...personas.personas];
  [list[i], list[i + by]] = [list[i + by], list[i]];
  try {
    await Promise.all(
      list.flatMap((p, rank) =>
        p.greeting_rank === rank
          ? []
          : [personas.update(p.id, { greeting_rank: rank })],
      ),
    );
    await personas.load();
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}
onMounted(async () => {
  if (!personas.loaded) void personas.load();
  void personas.loadHarnesses();
  void personas.loadTemplates();
  const [s, r] = await Promise.allSettled([
    factory.loadSettings(),
    factory.loadRuntime(),
  ]);
  if (s.status === "fulfilled") settings.value = s.value;
  if (r.status === "fulfilled") runtime.value = r.value;
});
</script>
<template>
  <div class="lg lg-settings-wrap">
    <header class="lg-titlebar">
      <RouterLink to="/" class="lg-btn ghost small"
        ><ArrowLeft class="icon" aria-hidden="true" />Back to app</RouterLink
      >
      <div class="crumb">
        <b>Factory</b><span aria-hidden="true">/</span><span>{{ title }}</span>
      </div>
    </header>
    <div class="lg-settings">
      <nav class="lg-set-nav" aria-label="Settings">
        <SearchField
          v-model="query"
          label="Search settings"
          placeholder="Search settings"
        />
        <template v-for="g in groups" :key="g">
          <div class="grp">{{ g }}</div>
          <RouterLink
            v-for="n in shown.filter((x) => x.group === g)"
            :key="n.id"
            :to="`/settings/${n.id}`"
            :class="{ on: page === n.id }"
            :aria-current="page === n.id ? 'page' : undefined"
            >{{ n.label }}</RouterLink
          >
        </template>
      </nav>
      <div class="lg-set-body">
        <p v-if="error" class="notice" role="alert">{{ error }}</p>
        <div class="lg-set-page">
          <template v-if="page === 'agents'">
            <div class="lg-set-group">
              <h2>Agents</h2>
              <div class="lg-set-list">
                <div
                  v-for="p in personas.personas"
                  :key="p.id"
                  class="lg-set-row"
                >
                  <div class="txt">
                    <b>{{ p.name }}</b><span
                      >{{ p.harness }} · {{ p.model || "default model" }} ·
                      {{ permissionLabel[p.permission] }}</span
                    >
                  </div>
                  <RouterLink :to="`/agents/${p.id}`" class="lg-btn small"
                    >Edit</RouterLink
                  >
                </div>
                <div v-if="!personas.personas.length" class="lg-set-row">
                  <div class="txt"><span>No agents yet.</span></div>
                </div>
              </div>
              <div>
                <RouterLink to="/agents/new" class="lg-btn small primary"
                  >Add an agent</RouterLink
                >
              </div>
            </div>
            <div class="lg-set-group">
              <h2>Templates</h2>
              <div class="lg-set-list">
                <div class="lg-set-row">
                  <div class="txt">
                    <b>{{ personas.templates.length }} templates</b
                    ><span>{{
                      personas.templates.map((t) => t.name).join(", ") ||
                      "Not loaded"
                    }}</span>
                  </div>
                  <RouterLink to="/agents/new" class="lg-btn small"
                    >Browse</RouterLink
                  >
                </div>
              </div>
            </div>
            <div class="lg-set-group">
              <h2>Greeting order</h2>
              <p class="lg-hint">
                When you do not pick an agent, the first one here answers.
              </p>
              <div class="lg-set-list">
                <div
                  v-for="(p, i) in personas.personas"
                  :key="p.id"
                  class="lg-set-row"
                >
                  <div class="txt">
                    <b>{{ i + 1 }}. {{ p.name }}</b>
                  </div>
                  <button
                    type="button"
                    class="lg-icon-btn"
                    :aria-label="`Move ${p.name} up`"
                    :disabled="i === 0"
                    @click="move(i, -1)"
                  >
                    <ArrowUp class="icon" />
                  </button>
                  <button
                    type="button"
                    class="lg-icon-btn"
                    :aria-label="`Move ${p.name} down`"
                    :disabled="i === personas.personas.length - 1"
                    @click="move(i, 1)"
                  >
                    <ArrowDown class="icon" />
                  </button>
                </div>
              </div>
            </div>
          </template>

          <template v-else-if="page === 'harnesses'">
            <div class="lg-set-group">
              <h2>Detected on this machine</h2>
              <div class="lg-set-list">
                <div
                  v-for="h in personas.harnesses"
                  :key="h.id"
                  class="lg-set-row"
                >
                  <div class="txt">
                    <b>{{ h.name }}</b><span
                      >{{
                        h.state === "signed_in"
                          ? "Signed in"
                          : h.state === "signed_out"
                            ? "Not signed in"
                            : "Not installed"
                      }}
                      · used by {{ h.used_by.join(", ") || "no agent" }}</span
                    >
                  </div>
                  <Button small @click="personas.loadHarnesses()"
                    >Check again</Button
                  >
                </div>
                <div v-if="!personas.harnesses.length" class="lg-set-row">
                  <div class="txt"><span>No harness list available.</span></div>
                </div>
              </div>
            </div>
            <AgentsSection
              v-if="settings"
              :settings="settings"
              :editable="session.isAdmin"
              :can-write="session.canWrite"
              :credentials-configured="runtime?.credentials_configured ?? true"
              @saved="(p) => Object.assign(settings!, p)"
            />
          </template>

          <ConnectionsSection
            v-else-if="page === 'mcp'"
            :credentials-configured="runtime?.credentials_configured ?? true"
          />

          <div v-else-if="page === 'skills'" class="lg-set-group">
            <h2>Skills</h2>
            <p class="lg-hint">
              A catalog of skills per agent is coming. Until then agents use the
              skills of their harness.
            </p>
          </div>

          <div v-else-if="page === 'memory'" class="lg-set-group">
            <h2>Memory</h2>
            <p class="lg-hint">
              Per-agent and personal memory, with review of personal writes, is
              coming.
            </p>
          </div>

          <template v-else-if="page === 'permissions'">
            <div class="lg-set-group">
              <h2>Outside content</h2>
              <div class="lg-set-list">
                <div class="lg-set-row">
                  <div class="txt">
                    <b>Outside content always asks</b
                    ><span
                      >After an agent reads something from outside, any change
                      waits for your approval.</span
                    >
                  </div>
                  <button
                    type="button"
                    class="lg-toggle on"
                    role="switch"
                    aria-checked="true"
                    aria-label="Outside content always asks (always on)"
                    disabled
                  ></button>
                </div>
              </div>
            </div>
            <div class="lg-set-group">
              <h2>Read-only shell commands</h2>
              <p class="lg-hint">These run without asking, at every level.</p>
              <p>
                <code
                  v-for="c in READ_ONLY_SHELL"
                  :key="c"
                  class="lg-cmd"
                  style="margin: 0 4px 4px 0; display: inline-block"
                  >{{ c }}</code
                >
              </p>
            </div>
          </template>

          <p v-else class="lg-hint">
            That settings page does not exist.
            <button
              type="button"
              class="btn small text"
              @click="router.replace('/settings')"
            >
              Go to Agents
            </button>
          </p>
        </div>
      </div>
    </div>
  </div>
</template>
