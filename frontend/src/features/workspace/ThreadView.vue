<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from "vue";
import { X } from "lucide-vue-next";
import { useRoute, useRouter } from "vue-router";
import { useToast } from "../../composables/useToast";
import { useWorkspaceUi } from "../../composables/workspaceUi";
import { useSession } from "../../stores/session";
import { useChats, type ChatMessage } from "../../stores/chats";
import { usePersonas } from "../../stores/personas";
import { ApiError, type ChatPermissionDecision } from "../../types/api";
import type { PermissionLevel } from "../../types/workspace";
import AttachmentChip from "../chats/AttachmentChip.vue";
import ChatComposer from "../chats/ChatComposer.vue";
import { chatTitle, type ChatUpload } from "../chats/chatUtils";
import "../chats/chats.css";
import AgentPanel from "./AgentPanel.vue";
import AgentReply from "./AgentReply.vue";
import HeldApproval from "./HeldApproval.vue";
import { initial, personaColor, routeChipText, threadPath } from "./workspace";

const store = useChats(),
  personas = usePersonas(),
  session = useSession(),
  route = useRoute(),
  router = useRouter(),
  ui = useWorkspaceUi(),
  { toast } = useToast();
const scroller = ref<HTMLElement>(),
  composer = ref<InstanceType<typeof ChatComposer>>(),
  picked = ref(""),
  announce = ref("");
let stick = true;

const chatId = computed(() => String(route.params.chatId ?? ""));
const tabChats = computed(() =>
  ui.tabs.value.flatMap((id) => store.chats.find((c) => c.id === id) ?? []),
);
watch(
  chatId,
  (id) => {
    if (id && !ui.tabs.value.includes(id)) ui.tabs.value.push(id);
  },
  { immediate: true },
);
function closeTab(id: string) {
  const open = tabChats.value;
  const at = open.findIndex((c) => c.id === id);
  ui.tabs.value = ui.tabs.value.filter((t) => t !== id);
  if (id !== chatId.value) return;
  const next = open[at + 1] ?? open[at - 1];
  router.push(next ? threadPath(next) : "/start");
}
const chat = computed(() => store.chats.find((c) => c.id === chatId.value));
const messages = computed(() => store.messages[chatId.value] ?? []);
const busy = computed(() => !!store.busy[chatId.value]);
const only = computed(() =>
  personas.personas.length === 1 ? personas.personas[0] : undefined,
);
const personaOf = (m?: ChatMessage) =>
  personas.byId(
    m?.persona_id || m?.route?.persona_id || chat.value?.persona_id,
  ) ?? only.value;
const lastRoute = computed(
  () => [...messages.value].reverse().find((m) => m.route)?.route,
);
const routedPersona = computed(
  () =>
    personas.byId(lastRoute.value?.persona_id) ??
    personas.byId(chat.value?.persona_id) ??
    (messages.value.length ? only.value : undefined),
);
const chip = computed(() =>
  routedPersona.value
    ? routeChipText(
        routedPersona.value.name,
        lastRoute.value?.reason ??
          (personas.personas.length === 1 ? "only agent" : "thread"),
      )
    : "",
);
const threadPersonas = computed(() => {
  const ids = new Set(
    [
      chat.value?.persona_id,
      ...messages.value.map((m) => m.persona_id || m.route?.persona_id),
    ].filter(Boolean),
  );
  const hit = personas.personas.filter((p) => ids.has(p.id));
  return !hit.length && only.value && messages.value.length
    ? [only.value]
    : hit;
});
const held = computed(() => {
  const shown = new Set(
    messages.value.flatMap((m) => (m.permissions ?? []).map((p) => p.id)),
  );
  return (store.held[chatId.value] ?? []).filter((p) => !shown.has(p.id));
});
const heldPersona = computed(() =>
  personaOf([...messages.value].reverse().find((m) => m.role === "assistant")),
);
const draftBlocker = computed(() =>
  !session.canWrite
    ? "You have read-only access."
    : !chat.value?.project_id
      ? "Choose a space first."
      : busy.value
        ? "Wait for the reply to finish."
        : !messages.value.some(
              (m) =>
                m.role === "assistant" && !m.pending && !m.error && m.content,
            )
          ? "Wait for a first reply before capturing the conversation."
          : "",
);
const lastErrorId = computed(() => {
  const last = messages.value.at(-1);
  return last?.role === "assistant" && last.error && !busy.value ? last.id : 0;
});

const fail = (e: unknown) =>
  toast(
    e instanceof ApiError && e.code === "CHAT_BUSY"
      ? "A reply is still running in this thread. Try again in a moment."
      : e instanceof Error
        ? e.message
        : String(e),
  );
async function send(p: {
  content: string;
  files: ChatUpload[];
  persona_id?: string;
}) {
  const body = {
    content: p.content,
    ...(p.files.length ? { file_ids: p.files.map((f) => f.id!) } : {}),
    ...(p.persona_id ? { persona_id: p.persona_id } : {}),
    idem_key: crypto.randomUUID?.() ?? `${Date.now()}-${Math.random()}`,
  };
  const attachments = p.files.map((f) => ({
    kind: f.kind,
    name: f.name,
    size: f.size,
    file_id: f.id,
  }));
  try {
    stick = true;
    await store.send(chatId.value, body, attachments);
  } catch (e) {
    if (e instanceof ApiError)
      composer.value?.restore(chatId.value, p.content, p.files);
    fail(e);
  }
}
function retry() {
  const last = [...messages.value].reverse().find((m) => m.role === "user");
  const body = store.lastBody[chatId.value] ?? { content: last?.content ?? "" };
  if (!body.content) return;
  if (body.file_ids?.length) {
    composer.value?.restore(chatId.value, body.content, []);
    toast("Attach the files again to retry.");
  } else
    void send({
      content: body.content,
      files: [],
      persona_id: body.persona_id,
    });
}
const answer = (reqId: string, d: ChatPermissionDecision) =>
  store.answerPermission(chatId.value, reqId, d).catch(fail);
const updatePersona = (p: {
  id: string;
  model?: string;
  permission?: PermissionLevel;
}) =>
  personas
    .update(p.id, {
      ...(p.model !== undefined ? { model: p.model } : {}),
      ...(p.permission ? { permission: p.permission } : {}),
    })
    .catch(fail);
async function remove() {
  try {
    await store.remove(chatId.value);
    await router.replace("/start");
    toast("Thread deleted");
  } catch (e) {
    fail(e);
  }
}
function scrolled() {
  const el = scroller.value;
  if (el) stick = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
}
function toBottom() {
  void nextTick(() => {
    if (stick && scroller.value)
      scroller.value.scrollTop = scroller.value.scrollHeight;
  });
}
watch(
  chatId,
  async (id) => {
    stick = true;
    picked.value = "";
    if (!id) return;
    try {
      if (!store.busy[id]) await store.loadMessages(id);
      await store.loadApprovals(id).catch(() => undefined);
      toBottom();
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) {
        await router.replace("/start");
        toast("That thread no longer exists");
      } else fail(e);
    }
  },
  { immediate: true },
);
watch(
  () => [chat.value?.id, chat.value?.project_id],
  () => {
    const c = chat.value;
    if (c && c.id === chatId.value && route.path !== threadPath(c))
      void router.replace(threadPath(c));
  },
  { immediate: true },
);
watch(
  () => [
    messages.value.length,
    messages.value.at(-1)?.content,
    messages.value.at(-1)?.steps?.length,
  ],
  toBottom,
);
watch(busy, (now, was) => {
  if (!was || now) return;
  const last = messages.value.at(-1);
  if (last?.role === "assistant")
    announce.value = last.error
      ? "The reply failed."
      : `Reply finished. ${last.content.slice(0, 160)}`;
});
onMounted(() => {
  if (!store.chats.length) void store.refresh().catch(fail);
  if (!personas.loaded) void personas.load();
  void store.loadModels().catch(() => undefined);
});
</script>
<template>
  <div class="lg-thread-pane">
    <section class="lg-main" aria-label="Thread">
      <div class="lg-thread-head">
        <h1 class="sr-only">{{ chatTitle(chat) }}</h1>
        <nav class="lg-tabs" aria-label="Open threads">
          <div
            v-for="c in tabChats"
            :key="c.id"
            class="lg-tab"
            :class="{ on: c.id === chatId }"
          >
            <RouterLink
              :to="threadPath(c)"
              :title="chatTitle(c)"
              :aria-current="c.id === chatId ? 'page' : undefined"
              ><i v-if="store.busy[c.id]" class="live" aria-hidden="true"></i
              ><span>{{ chatTitle(c) }}</span></RouterLink
            >
            <button
              type="button"
              :aria-label="`Close ${chatTitle(c)}`"
              @click="closeTab(c.id)"
            >
              <X class="icon" aria-hidden="true" />
            </button>
          </div>
        </nav>
        <span v-if="chip" class="lg-route" data-test="route-chip">
          <span
            class="lg-avatar sm"
            :style="{
              background: personaColor(routedPersona?.color ?? 'brand'),
              width: '22px',
              height: '22px',
            }"
            aria-hidden="true"
            >{{ initial(routedPersona?.name ?? "") }}</span
          >
          <b>{{ routedPersona?.name }}</b>
          <small>{{
            chip.includes(" · ") ? chip.split(" · ").slice(1).join(" · ") : ""
          }}</small>
        </span>
      </div>
      <div ref="scroller" class="lg-scroll" @scroll="scrolled">
        <div v-if="!messages.length" class="lg-center">
          <p class="lg-hint">Ask anything to get started.</p>
        </div>
        <div class="lg-msgs">
          <template v-for="m in messages" :key="m.id">
            <div
              v-if="m.role === 'user'"
              style="display: grid; gap: 6px; justify-items: end"
            >
              <div v-if="m.attachments?.length" class="atts">
                <AttachmentChip
                  v-for="a in m.attachments"
                  :key="
                    a.kind +
                    (a.kind === 'kb' ? a.doc_id : (a.file_id ?? a.name))
                  "
                  :a="a"
                  :chat-id="chatId"
                  thumb
                />
              </div>
              <p class="lg-usermsg">{{ m.content }}</p>
            </div>
            <AgentReply
              v-else
              :message="m"
              :chat-id="chatId"
              :persona="personaOf(m)"
              :can-retry="m.id === lastErrorId && session.canWrite"
              @answer="answer"
              @retry="retry"
            />
          </template>
          <HeldApproval
            v-for="p in held"
            :key="p.id"
            :permission="p"
            :persona="heldPersona"
            @answer="(d) => answer(p.id, d)"
          />
        </div>
      </div>
      <div class="lg-dock">
        <ChatComposer
          ref="composer"
          v-model:persona="picked"
          :chat-id="chatId"
          :models="store.models"
          :personas="personas.personas"
          :placeholder="
            routedPersona ? `Reply to ${routedPersona.name}` : 'Reply…'
          "
          :busy="busy"
          :can-stop="session.canWrite"
          :stopping="!!store.stopping[chatId]"
          :readonly="!session.canWrite"
          @send="send"
          @stop="store.stop(chatId).catch(fail)"
          @update-persona="updatePersona"
          @error="toast"
        />
      </div>
    </section>
    <AgentPanel
      v-if="ui.panelOpen.value"
      :chat-id="chatId"
      :personas="threadPersonas"
      :refresh-key="`${busy}:${messages.length}`"
      :project-id="chat?.project_id"
      :draft-blocker="draftBlocker"
      @remove="remove"
      @error="toast"
    />
    <div role="status" aria-live="polite" class="ch-sr">{{ announce }}</div>
  </div>
</template>
