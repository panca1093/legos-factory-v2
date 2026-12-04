<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from "vue";
import Button from "../../components/ui/Button.vue";
import { useChats } from "../../stores/chats";
import { unwrap, usePersonas } from "../../stores/personas";
import { useSkills } from "../../stores/skills";
import { api, type McpServer } from "../../types/api";
import type { PermissionLevel, PersonaDraft } from "../../types/workspace";
import { permissionLabel, toggleName } from "./workspace";

const props = defineProps<{
  initial: PersonaDraft;
  defaultSoul?: string;
  submitLabel: (name: string) => string;
  busy?: boolean;
  error?: string;
}>();
const emit = defineEmits<{ submit: [draft: PersonaDraft] }>();
const personas = usePersonas(),
  chats = useChats(),
  skills = useSkills();
const form = reactive<PersonaDraft>({ ...props.initial });
const servers = ref<McpServer[]>([]);
const accessError = ref("");
const levels = Object.keys(permissionLabel) as PermissionLevel[];

const touched = ref(
  !!props.initial.soul && props.initial.soul !== props.defaultSoul,
);
const resolved = () =>
  props.defaultSoul?.replace(/\{name\}/g, form.name.trim() || "your agent") ??
  "";
function sync() {
  if (!touched.value && props.defaultSoul !== undefined) form.soul = resolved();
}
function reset() {
  touched.value = false;
  sync();
}
sync();
watch(() => [form.name, props.defaultSoul], sync);
watch(
  () => personas.harnesses,
  () => {
    if (form.harness) return;
    const first =
      personas.harnesses.find((h) => h.state === "signed_in") ??
      personas.harnesses.find((h) => h.installed);
    if (first) form.harness = first.id;
  },
  { immediate: true },
);
// One choice carries the harness and, for an API-key account, which account the agent runs on.
const runsOn = computed({
  get: () => (form.account ? `${form.harness}|${form.account}` : form.harness),
  set: (v: string) => {
    const [h, acct = ""] = v.split("|");
    form.harness = h as PersonaDraft["harness"];
    form.account = acct;
  },
});
const models = computed(() =>
  chats.models.filter((m) => m.harness === form.harness),
);
const harnessState = computed(
  () => personas.harnesses.find((h) => h.id === form.harness)?.state,
);
const valid = computed(
  () =>
    form.name.trim().length > 0 &&
    form.name.trim().length <= 40 &&
    form.soul.trim().length > 0 &&
    !!form.harness,
);
const allowed = computed(() => form.mcp_allow ?? []);
const chosenSkills = computed(() => form.skills ?? []);
const missingSkills = computed(() =>
  skills.loaded
    ? chosenSkills.value.filter(
        (n) => !skills.installed.some((k) => k.name === n),
      )
    : [],
);
const partialServer = (name: string) =>
  !allowed.value.includes(name) &&
  allowed.value.some((n) => n.startsWith(`mcp__${name}__`));
function toggleServer(name: string) {
  accessError.value = "";
  const rest = allowed.value.filter(
    (n) => n !== name && !n.startsWith(`mcp__${name}__`),
  );
  if (allowed.value.includes(name)) {
    if (!rest.length) {
      accessError.value =
        "An empty selection grants access to every server. Pick another server first.";
      return;
    }
    form.mcp_allow = rest;
  } else if (partialServer(name)) {
    if (
      !window.confirm(
        `This agent can use only some ${name} tools. Allow the whole server?`,
      )
    )
      return;
    form.mcp_allow = [...rest, name];
  } else form.mcp_allow = toggleName(allowed.value, name);
}
function submit() {
  if (valid.value) emit("submit", { ...form, name: form.name.trim() });
}
onMounted(() => {
  void chats.loadModels().catch(() => undefined);
  if (!skills.loaded) void skills.load().catch(() => undefined);
  api
    .get<unknown>("/api/v1/mcp-servers")
    .then((r) => (servers.value = unwrap<McpServer>(r, "servers")))
    .catch(() => undefined);
});
</script>
<template>
  <form class="lg-form" @submit.prevent="submit">
    <label
      >Name
      <input v-model="form.name" class="lg-field" maxlength="40" required />
    </label>
    <label
      >Soul
      <textarea
        v-model="form.soul"
        class="lg-field"
        required
        @input="touched = true"
      ></textarea>
    </label>
    <div v-if="defaultSoul !== undefined">
      <Button
        small
        type="button"
        :disabled="form.soul === resolved()"
        @click="reset"
        >Reset to default</Button
      >
    </div>
    <label
      >Runs on
      <select v-model="runsOn" class="lg-field" required>
        <template v-for="h in personas.harnesses" :key="h.id">
          <option :value="h.id">
            {{ h.name
            }}{{
              h.state === "signed_in"
                ? ""
                : h.state === "missing"
                  ? " (not installed)"
                  : " (signed out)"
            }}
          </option>
          <option
            v-for="a in h.accounts ?? []"
            :key="a.id"
            :value="`${h.id}|${a.id}`"
          >
            {{ a.label }} · via {{ h.name }} ({{ a.host }})
          </option>
        </template>
        <option
          v-if="
            form.harness &&
            !personas.harnesses.some((h) => h.id === form.harness)
          "
          :value="form.harness"
        >
          {{ form.harness }}
        </option>
      </select>
      <span v-if="harnessState && harnessState !== 'signed_in'" class="lg-hint"
        >This harness is
        {{ harnessState === "missing" ? "not installed" : "signed out" }};
        replies will fail until it is ready.</span
      >
    </label>
    <label
      >Model
      <input
        v-model="form.model"
        class="lg-field"
        list="agent-models"
        placeholder="Harness default"
      />
      <datalist id="agent-models">
        <option v-for="m in models" :key="m.id" :value="m.id">
          {{ m.name }}
        </option>
      </datalist>
    </label>
    <div
      role="group"
      aria-label="Permission level"
      style="display: grid; gap: 6px"
    >
      <span class="lg-hint" style="font-weight: 600">Permission level</span>
      <div class="lg-perm">
        <button
          v-for="l in levels"
          :key="l"
          type="button"
          :class="{ on: form.permission === l }"
          :aria-pressed="form.permission === l"
          @click="form.permission = l"
        >
          {{ permissionLabel[l] }}
        </button>
      </div>
    </div>
    <details>
      <summary>Advanced</summary>
      <div style="display: grid; gap: 12px; margin-top: 12px">
        <div>
          <span id="agent-mcp-label" class="lg-hint" style="font-weight: 600"
            >MCP servers this agent may use</span
          >
          <div
            class="lg-chips"
            role="group"
            aria-labelledby="agent-mcp-label"
            style="justify-content: flex-start; margin-top: 6px"
          >
            <button
              v-for="s in servers"
              :key="s.id"
              type="button"
              class="lg-chipbtn"
              :class="{ on: allowed.includes(s.name) }"
              :aria-pressed="
                partialServer(s.name) ? 'mixed' : allowed.includes(s.name)
              "
              @click="toggleServer(s.name)"
            >
              {{ s.name
              }}<template v-if="partialServer(s.name)"> (some tools)</template>
            </button>
            <span v-if="!servers.length" class="lg-hint"
              >No MCP servers connected.</span
            >
          </div>
          <p v-if="servers.length" class="lg-hint">
            {{
              allowed.length
                ? "Only the selected servers."
                : "None selected: this agent can use every server."
            }}
          </p>
          <p v-if="accessError" class="form-error" role="alert">
            {{ accessError }}
          </p>
        </div>
        <div>
          <span id="agent-skills-label" class="lg-hint" style="font-weight: 600"
            >Skills</span
          >
          <div
            class="lg-chips"
            role="group"
            aria-labelledby="agent-skills-label"
            style="justify-content: flex-start; margin-top: 6px"
          >
            <button
              v-for="k in skills.installed"
              :key="k.id"
              type="button"
              class="lg-chipbtn"
              :class="{ on: chosenSkills.includes(k.name) }"
              :aria-pressed="chosenSkills.includes(k.name)"
              :title="k.description"
              @click="form.skills = toggleName(chosenSkills, k.name)"
            >
              {{ k.name }}
            </button>
            <button
              v-for="n in missingSkills"
              :key="`missing-${n}`"
              type="button"
              class="lg-chipbtn on"
              aria-pressed="true"
              title="Not installed. Click to remove."
              @click="form.skills = toggleName(chosenSkills, n)"
            >
              {{ n }} (missing)
            </button>
            <span
              v-if="!skills.installed.length && !missingSkills.length"
              class="lg-hint"
              >No skills installed. Add some in Factory settings.</span
            >
          </div>
        </div>
      </div>
    </details>
    <p v-if="error" class="form-error" role="alert">{{ error }}</p>
    <div>
      <Button variant="primary" type="submit" :disabled="!valid || busy">{{
        submitLabel(form.name.trim() || "agent")
      }}</Button>
    </div>
  </form>
</template>
