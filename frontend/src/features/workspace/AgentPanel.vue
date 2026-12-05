<script setup lang="ts">
import { ref, watch } from "vue";
import Button from "../../components/ui/Button.vue";
import { ApiError, api } from "../../types/api";
import { unwrap, usePersonas } from "../../stores/personas";
import type { Delivery, Persona } from "../../types/workspace";
import {
  initial,
  modelLabel,
  permissionLabel,
  personaColor,
  runsOn,
  soulSummary,
} from "./workspace";

const props = defineProps<{
  chatId: string;
  personas: Persona[];
  refreshKey: string;
  routeWhy?: string;
}>();
const emit = defineEmits<{ error: [message: string] }>();
const all = usePersonas();
const deliveries = ref<Delivery[]>([]),
  available = ref(true);

const KIND: Record<string, string> = {
  question: "Asked",
  handoff: "Handed off",
  finding: "Reported a finding",
  approval: "Asked for approval",
  result: "Sent a result",
};
const STATE: Record<string, string> = {
  queued: "waiting",
  running: "working",
  held: "needs you",
  done: "done",
  failed: "failed",
  interrupted: "interrupted",
  cancelled: "cancelled",
};
const nameOf = (id: string) =>
  id === "user" || id === "human"
    ? "You"
    : (all.byId(id)?.name ?? (id.startsWith("persona_") ? "an agent" : id));
const target = (d: Delivery) =>
  d.lane === "human" ? "You" : nameOf(d.to_id || d.lane.split(":")[1] || "");
const sentence = (d: Delivery) => `${nameOf(d.origin)} → ${target(d)}`;

async function load() {
  const id = props.chatId;
  try {
    const r = unwrap<Delivery>(
      await api.get<unknown>(`/api/v1/chats/${id}/deliveries`),
      "deliveries",
    );
    if (id !== props.chatId) return;
    deliveries.value = r;
    available.value = true;
  } catch (e) {
    if (id === props.chatId && e instanceof ApiError && e.status === 404)
      available.value = false;
  }
}
async function retry(d: Delivery) {
  try {
    await api.post(`/api/v1/chats/${props.chatId}/deliveries/${d.id}/retry`);
    await load();
  } catch (e) {
    emit("error", e instanceof Error ? e.message : String(e));
  }
}
watch(() => `${props.chatId}|${props.refreshKey}`, load, { immediate: true });
if (!all.harnesses.length) void all.loadHarnesses();
</script>
<template>
  <aside class="lg-inspector" aria-label="Agent panel">
    <section
      v-for="p in personas"
      :key="p.id"
      style="display: grid; gap: 10px"
      data-test="persona-card"
    >
      <div style="display: flex; align-items: center; gap: 10px">
        <span
          class="lg-avatar"
          :style="{ background: personaColor(p.color) }"
          aria-hidden="true"
          >{{ initial(p.name) }}</span
        >
        <div style="min-width: 0">
          <b>{{ p.name }}</b>
          <div class="lg-hint">{{ soulSummary(p.soul) }}</div>
        </div>
      </div>
      <p
        v-if="routeWhy && personas.length === 1"
        class="lg-hint"
        style="margin: 0"
      >
        {{ routeWhy }}
      </p>
      <dl class="lg-kv">
        <dt>Runs on</dt>
        <dd>{{ runsOn(p, all.harnesses) }}</dd>
        <dt>Model</dt>
        <dd>{{ p.model ? modelLabel(p.model) : "Default" }}</dd>
        <dt>Access</dt>
        <dd>{{ permissionLabel[p.permission] }}</dd>
        <dt>Tools</dt>
        <dd>{{ p.mcp_allow.join(", ") || "All connected servers" }}</dd>
        <dt>Skills</dt>
        <dd>{{ p.skills.join(", ") || "None" }}</dd>
      </dl>
    </section>
    <p v-if="!personas.length" class="lg-hint">
      No agent has answered in this thread yet.
    </p>
    <section v-if="available" data-test="mailbox">
      <h2 style="margin: 0 0 2px; font-size: 13px">Messages</h2>
      <p class="lg-hint" style="margin: 0 0 6px">
        Who asked whom in this thread, and whether it is answered.
      </p>
      <div v-for="d in deliveries" :key="d.id" class="lg-delivery">
        <span class="who">{{ KIND[d.kind ?? ""] ?? "Sent a message" }}</span>
        <span
          class="lg-pill"
          :class="
            d.state === 'done'
              ? 'success'
              : d.state === 'failed' || d.state === 'interrupted'
                ? 'danger'
                : d.state === 'held'
                  ? 'warning'
                  : 'info'
          "
          >{{ STATE[d.state] ?? d.state }}</span
        >
        <span class="d"
          >{{ sentence(d)
          }}<template v-if="d.trust === 'untrusted'">
            · read outside content</template
          ><template v-if="d.error"> · {{ d.error }}</template></span
        >
        <Button
          v-if="d.state === 'interrupted'"
          small
          style="grid-column: 1 / -1"
          @click="retry(d)"
          >Retry</Button
        >
      </div>
      <p v-if="!deliveries.length" class="lg-hint">No messages yet.</p>
    </section>
  </aside>
</template>
