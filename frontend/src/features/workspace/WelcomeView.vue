<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { RouterLink, useRouter } from "vue-router";
import Button from "../../components/ui/Button.vue";
import { api, type AgentsResponse } from "../../types/api";
import { usePersonas } from "../../stores/personas";
import type { Harness, HarnessId, PersonaDraft } from "../../types/workspace";
import AgentForm from "./AgentForm.vue";

const personas = usePersonas(),
  router = useRouter();
const step = ref<"connect" | "meet">("connect"),
  harness = ref(""),
  open = ref<Record<string, "login" | "install" | undefined>>({}),
  hints = ref<Record<string, string>>({}),
  busy = ref(false),
  error = ref(""),
  loading = ref(true);

const tpl = computed(() => personas.templates.find((t) => t.id === "default"));
const initial = computed<PersonaDraft>(() => ({
  name: "Kai",
  color: tpl.value?.color ?? "brand",
  soul: tpl.value?.soul ?? "",
  template: "default",
  harness: harness.value as HarnessId,
  model: "",
  permission: tpl.value?.permission ?? "edits",
}));

const loginCmds: Record<string, string> = {
  claude: "claude auth login",
  codex: "codex login --device-auth",
  opencode: "opencode auth login --standalone",
  antigravity: "agy acp --login",
};
const loginCmd = (h: Harness) =>
  h.login_cmd || loginCmds[h.id] || `${h.cli} login`;

async function refresh() {
  loading.value = true;
  await personas.loadHarnesses();
  loading.value = false;
}
onMounted(async () => {
  if (!personas.loaded) await personas.load();
  if (personas.personas.length) return void router.replace("/");
  void personas.loadTemplates();
  api
    .get<AgentsResponse>("/api/v1/agents")
    .then((r) => {
      hints.value = Object.fromEntries(
        (r.agents ?? []).map((a) => [a.id, a.install_hint ?? ""]),
      );
    })
    .catch(() => undefined);
  await refresh();
});
function use(id: string) {
  harness.value = id;
  step.value = "meet";
}
const toggle = (id: string, what: "login" | "install") =>
  (open.value = {
    ...open.value,
    [id]: open.value[id] === what ? undefined : what,
  });
async function create(draft: PersonaDraft) {
  busy.value = true;
  error.value = "";
  try {
    await personas.create(draft);
    await router.replace("/");
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <div class="lg-full lg">
    <div class="lg-center-col">
      <div class="lg-mark" aria-hidden="true">L</div>
      <template v-if="step === 'connect'">
        <h1 class="lg-display" style="margin: 0; font-weight: 500">
          Connect an agent
        </h1>
        <p class="lg-hint">
          Legos uses the agent CLIs already on this machine.
        </p>
        <div style="display: grid; gap: 8px; width: 100%">
          <div
            v-for="h in personas.harnesses"
            :key="h.id"
            style="display: grid; gap: 6px"
          >
            <div class="lg-rowline">
              <span class="grow"
                ><b>{{ h.name }}</b
                ><small>{{
                  h.state === "signed_in"
                    ? "Signed in"
                    : h.state === "signed_out"
                      ? "Not signed in"
                      : "Not installed"
                }}</small></span
              >
              <Button
                v-if="h.state === 'signed_in'"
                variant="primary"
                small
                @click="use(h.id)"
                >Use</Button
              >
              <Button
                v-else-if="h.state === 'signed_out'"
                small
                @click="toggle(h.id, 'login')"
                >Sign in in Terminal</Button
              >
              <Button v-else small @click="toggle(h.id, 'install')"
                >How to install</Button
              >
            </div>
            <p v-if="open[h.id] === 'login'" class="lg-hint">
              Run <code class="lg-cmd">{{ loginCmd(h) }}</code> in a terminal,
              then
              <button type="button" class="btn small text" @click="refresh">
                check again</button
              >.
            </p>
            <p v-if="open[h.id] === 'install'" class="lg-hint">
              <template v-if="hints[h.id]"
                >Install it with <code class="lg-cmd">{{ hints[h.id] }}</code>,
                then
                <button type="button" class="btn small text" @click="refresh">
                  check again</button
                >.</template
              >
              <template v-else
                >Install the {{ h.name }} CLI, then
                <button type="button" class="btn small text" @click="refresh">
                  check again</button
                >.</template
              >
            </p>
          </div>
          <p v-if="!personas.harnesses.length" class="lg-hint">
            {{
              loading
                ? "Looking for agent CLIs…"
                : personas.harnessError ||
                  "No agent CLI was detected. Install one, then check again."
            }}
            <button type="button" class="btn small text" @click="refresh">
              Check again
            </button>
          </p>
        </div>
        <p class="lg-hint">
          <RouterLink to="/settings/harnesses"
            >Use an API key instead</RouterLink
          >
        </p>
      </template>
      <template v-else>
        <h1 class="lg-display" style="margin: 0; font-weight: 500">
          Meet your first agent
        </h1>
        <p class="lg-hint">
          One agent can do most things. You can add more later.
        </p>
        <AgentForm
          :initial="initial"
          :default-soul="tpl?.soul"
          :submit-label="(n) => `Create ${n}`"
          :busy="busy"
          :error="error"
          @submit="create"
        />
        <p>
          <button
            type="button"
            class="btn small text"
            @click="step = 'connect'"
          >
            Back
          </button>
        </p>
      </template>
    </div>
  </div>
</template>
