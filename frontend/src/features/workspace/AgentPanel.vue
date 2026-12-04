<script setup lang="ts">
import { ref, watch } from "vue";
import { useRouter } from "vue-router";
import Button from "../../components/ui/Button.vue";
import { ApiError, api } from "../../types/api";
import { unwrap } from "../../stores/personas";
import { useChats, type WorkOrderDraft } from "../../stores/chats";
import { useFactory } from "../../stores/factory";
import { useSession } from "../../stores/session";
import NewWorkOrderDrawer from "../factory/work-orders/NewWorkOrderDrawer.vue";
import { woPathFor } from "../projects/rail";
import type { Delivery, Persona } from "../../types/workspace";
import {
  initial,
  permissionLabel,
  personaColor,
  soulSummary,
} from "./workspace";

const props = defineProps<{
  chatId: string;
  personas: Persona[];
  refreshKey: string;
  projectId?: string;
  draftBlocker?: string;
}>();
const emit = defineEmits<{ remove: []; error: [message: string] }>();
const store = useChats(),
  factory = useFactory(),
  session = useSession(),
  router = useRouter();
const deliveries = ref<Delivery[]>([]),
  available = ref(true),
  confirming = ref(false),
  drafting = ref(false),
  saved = ref<WorkOrderDraft | null>(null),
  drawerOpen = ref(false);
let abort: AbortController | undefined;

const origin = (d: Delivery) => (d.origin === "user" ? "You" : d.origin);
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
async function startSdlc() {
  if (props.draftBlocker || drafting.value) return;
  if (saved.value) {
    drawerOpen.value = true;
    return;
  }
  const ctl = (abort = new AbortController());
  drafting.value = true;
  try {
    const d = await store.draftWorkOrder(props.chatId, ctl.signal);
    if (ctl.signal.aborted) return;
    saved.value = d;
    drawerOpen.value = true;
  } catch (e) {
    if (!ctl.signal.aborted)
      emit("error", e instanceof Error ? e.message : String(e));
  } finally {
    if (abort === ctl) drafting.value = false;
  }
}
function created(r: { id: string; planningError: string }) {
  saved.value = null;
  drawerOpen.value = false;
  void router.push({
    path: woPathFor(factory.workOrders, r.id),
    query: r.planningError ? { planningError: r.planningError } : {},
  });
}
watch(
  () => props.chatId,
  () => {
    abort?.abort();
    drafting.value = false;
    saved.value = null;
    drawerOpen.value = false;
    confirming.value = false;
  },
);
async function retry(d: Delivery) {
  try {
    await api.post(`/api/v1/chats/${props.chatId}/deliveries/${d.id}/retry`);
    await load();
  } catch (e) {
    emit("error", e instanceof Error ? e.message : String(e));
  }
}
watch(() => `${props.chatId}|${props.refreshKey}`, load, { immediate: true });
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
        <div>
          <b>{{ p.name }}</b>
          <div class="lg-hint">{{ soulSummary(p.soul) }}</div>
        </div>
      </div>
      <dl class="lg-kv">
        <dt>Harness</dt>
        <dd>{{ p.harness }}</dd>
        <dt>Model</dt>
        <dd>{{ p.model || "Default" }}</dd>
        <dt>MCP</dt>
        <dd>{{ p.mcp_allow.join(", ") || "None" }}</dd>
        <dt>Skills</dt>
        <dd>{{ p.skills.join(", ") || "None" }}</dd>
        <dt>Permission</dt>
        <dd>{{ permissionLabel[p.permission] }}</dd>
      </dl>
    </section>
    <p v-if="!personas.length" class="lg-hint">
      No agent has answered in this thread yet.
    </p>
    <section v-if="available" data-test="mailbox">
      <h2 style="margin: 0 0 6px; font-size: 13px">Mailbox</h2>
      <div v-for="d in deliveries" :key="d.id" class="lg-delivery">
        <span class="k">{{ d.kind || "msg" }}</span>
        <span>{{
          d.lane === "human"
            ? "to you"
            : `to ${personas.find((p) => `agent:${p.id}` === d.lane)?.name ?? d.lane}`
        }}</span>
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
          >{{ d.state }}</span
        >
        <span class="d"
          >{{ origin(d) }} · {{ d.trust
          }}<template v-if="d.hop > 1"> · hop {{ d.hop }}</template
          ><template v-if="d.error"> · {{ d.error }}</template></span
        >
        <Button
          v-if="d.state === 'interrupted'"
          small
          style="grid-column: 2 / 4"
          @click="retry(d)"
          >Retry</Button
        >
      </div>
      <p v-if="!deliveries.length" class="lg-hint">Nothing delivered yet.</p>
    </section>
    <section v-if="session.canWrite" style="display: grid; gap: 6px">
      <Button
        small
        data-test="start-sdlc"
        :disabled="!!draftBlocker || drafting"
        :title="draftBlocker"
        @click="startSdlc"
        >{{
          drafting
            ? "Drafting…"
            : saved
              ? "Open the draft"
              : "Start the SDLC procedure"
        }}</Button
      >
      <Button
        v-if="!confirming"
        variant="danger"
        small
        @click="confirming = true"
        >Delete thread</Button
      >
      <span v-else style="display: flex; gap: 8px; align-items: center">
        <span class="lg-hint">Delete this thread?</span>
        <Button
          variant="danger"
          small
          data-test="confirm-delete"
          @click="$emit('remove')"
          >Delete</Button
        >
        <Button variant="ghost" small @click="confirming = false"
          >Cancel</Button
        >
      </span>
    </section>
    <NewWorkOrderDrawer
      v-if="drawerOpen && saved"
      open
      :project-i-d="projectId"
      :prefill="saved"
      :source-chat-i-d="chatId"
      @edit="saved = $event"
      @close="drawerOpen = false"
      @created="created"
    />
  </aside>
</template>
