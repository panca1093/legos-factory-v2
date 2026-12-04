<script setup lang="ts">
import { ref, watch } from "vue";
import { Check, Settings } from "lucide-vue-next";
import { useRouter } from "vue-router";
import Popover from "../../components/ui/Popover.vue";
import {
  THREAD_WIDTHS,
  useWorkspaceUi,
  type ThreadWidth,
} from "../../composables/workspaceUi";
import { useChats, type WorkOrderDraft } from "../../stores/chats";
import { useFactory } from "../../stores/factory";
import { useSession } from "../../stores/session";
import NewWorkOrderDrawer from "../factory/work-orders/NewWorkOrderDrawer.vue";
import { woPathFor } from "../projects/rail";

const props = defineProps<{
  chatId: string;
  projectId?: string;
  draftBlocker?: string;
}>();
const emit = defineEmits<{ remove: []; error: [message: string] }>();
const store = useChats(),
  factory = useFactory(),
  session = useSession(),
  router = useRouter(),
  ui = useWorkspaceUi();
const open = ref(false),
  confirming = ref(false),
  drafting = ref(false),
  saved = ref<WorkOrderDraft | null>(null),
  drawerOpen = ref(false);
let abort: AbortController | undefined;
const widths = Object.keys(THREAD_WIDTHS) as ThreadWidth[];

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
watch(open, (o) => {
  if (!o) confirming.value = false;
});
</script>
<template>
  <div class="lg-thread-menu">
    <Popover v-model:open="open">
      <template #trigger="{ toggle }">
        <button
          type="button"
          class="lg-tb-btn"
          aria-label="Thread settings"
          :aria-expanded="open"
          data-test="thread-menu"
          @click="toggle"
        >
          <Settings class="icon" aria-hidden="true" />
        </button>
      </template>
      <div class="head"><small>Width</small></div>
      <button
        v-for="w in widths"
        :key="w"
        type="button"
        :aria-pressed="ui.threadWidth.value === w"
        @click="ui.threadWidth.value = w"
      >
        <Check
          class="icon"
          :style="{ opacity: ui.threadWidth.value === w ? 1 : 0 }"
        />{{ w[0].toUpperCase() + w.slice(1) }}
      </button>
      <template v-if="session.canWrite">
        <hr />
        <button
          type="button"
          data-test="start-sdlc"
          :disabled="!!draftBlocker || drafting"
          :title="draftBlocker"
          @click="startSdlc"
        >
          {{
            drafting
              ? "Drafting…"
              : saved
                ? "Open the draft"
                : "Start the SDLC procedure"
          }}
        </button>
        <button
          v-if="!confirming"
          type="button"
          class="danger"
          @click.stop="confirming = true"
        >
          Delete thread
        </button>
        <button
          v-else
          type="button"
          class="danger"
          data-test="confirm-delete"
          @click="emit('remove')"
        >
          Delete this thread for good
        </button>
      </template>
    </Popover>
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
  </div>
</template>
