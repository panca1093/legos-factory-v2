<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import Button from "../../components/ui/Button.vue";
import { useToast } from "../../composables/useToast";
import { usePersonas } from "../../stores/personas";
import type { PersonaDraft, Template } from "../../types/workspace";
import AgentForm from "./AgentForm.vue";
import { initial as letter, personaColor } from "./workspace";

const personas = usePersonas(),
  route = useRoute(),
  router = useRouter(),
  { toast } = useToast();
const picked = ref<Template | null>(null),
  busy = ref(false),
  error = ref(""),
  confirming = ref(false);

const id = computed(() => String(route.params.id ?? ""));
const creating = computed(() => route.name === "agent-new");
const existing = computed(() => personas.byId(id.value));
const tplFor = (key: string) => personas.templates.find((t) => t.id === key);
const initial = computed<PersonaDraft>(() => {
  if (existing.value) return { ...existing.value };
  const t = picked.value;
  return {
    name: t && t.id !== "default" && t.id !== "blank" ? t.name : "",
    color: t?.color ?? "brand",
    soul: t?.soul ?? "",
    template: t?.id ?? "",
    harness: "",
    model: "",
    permission: t?.permission ?? "edits",
  };
});
const defaultSoul = computed(
  () => tplFor(existing.value?.template ?? picked.value?.id ?? "")?.soul,
);

watch(id, () => {
  confirming.value = false;
  error.value = "";
});
onMounted(() => {
  void personas.loadTemplates();
  void personas.loadHarnesses();
  if (!personas.loaded) void personas.load();
});

async function save(draft: PersonaDraft) {
  busy.value = true;
  error.value = "";
  try {
    if (existing.value) {
      await personas.update(existing.value.id, draft);
      toast("Saved");
    } else {
      await personas.create(draft);
      toast(`${draft.name} is ready`);
      await router.push("/");
    }
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    busy.value = false;
  }
}
async function remove() {
  if (!existing.value) return;
  try {
    await personas.remove(existing.value.id);
    await router.replace("/");
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}
</script>
<template>
  <div class="lg-page">
    <template v-if="creating && !picked">
      <h1 class="lg-display" style="margin: 0; font-weight: 500">
        Add an agent
      </h1>
      <p class="lg-hint">
        Start from a template. You can edit everything after.
      </p>
      <div class="lg-tpl">
        <button
          v-for="t in personas.templates"
          :key="t.id"
          type="button"
          @click="picked = t"
        >
          <span style="display: flex; align-items: center; gap: 8px">
            <span
              class="lg-avatar sm"
              :style="{ background: personaColor(t.color) }"
              aria-hidden="true"
              >{{ letter(t.name) }}</span><b>{{ t.name }}</b>
          </span>
          <small>{{ t.blurb }}</small>
        </button>
        <p v-if="!personas.templates.length" class="lg-hint">
          Templates did not load.
          <button
            type="button"
            class="btn small text"
            @click="
              picked = {
                id: 'blank',
                name: 'Blank',
                color: 'brand',
                blurb: '',
                soul: '',
                permission: 'edits',
              }
            "
          >
            Start from blank
          </button>
        </p>
      </div>
    </template>
    <template v-else-if="creating || existing">
      <h1 class="lg-display" style="margin: 0; font-weight: 500">
        {{ existing ? existing.name : `New ${picked?.name ?? ""} agent` }}
      </h1>
      <AgentForm
        :key="existing?.id ?? picked?.id"
        :initial="initial"
        :default-soul="defaultSoul"
        :submit-label="(n) => (existing ? 'Save' : `Create ${n}`)"
        :busy="busy"
        :error="error"
        @submit="save"
      />
      <div v-if="existing">
        <Button
          v-if="!confirming"
          variant="danger"
          small
          @click="confirming = true"
          >Delete agent</Button
        >
        <span v-else style="display: flex; gap: 8px; align-items: center">
          <span class="lg-hint">Threads keep their history.</span>
          <Button variant="danger" small @click="remove"
            >Delete {{ existing.name }}</Button
          >
          <Button variant="ghost" small @click="confirming = false"
            >Cancel</Button
          >
        </span>
      </div>
    </template>
    <p v-else class="lg-hint">
      {{ personas.loaded ? "That agent does not exist." : "Loading…" }}
    </p>
  </div>
</template>
