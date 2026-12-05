<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import {
  Check,
  ChevronDown,
  Folder,
  FolderPlus,
  GitFork,
} from "lucide-vue-next";
import Button from "../../components/ui/Button.vue";
import Popover from "../../components/ui/Popover.vue";
import { useToast } from "../../composables/useToast";
import { useWorkspaceUi } from "../../composables/workspaceUi";
import { useSession } from "../../stores/session";
import { useChats } from "../../stores/chats";
import { useFactory } from "../../stores/factory";
import { usePersonas } from "../../stores/personas";
import type { PermissionLevel } from "../../types/workspace";
import ChatComposer from "../chats/ChatComposer.vue";
import type { ChatUpload } from "../chats/chatUtils";
import "../chats/chats.css";
import { threadPath } from "./workspace";

const store = useChats(),
  factory = useFactory(),
  personas = usePersonas(),
  session = useSession(),
  route = useRoute(),
  router = useRouter(),
  ui = useWorkspaceUi(),
  { toast } = useToast();
const spaceKey = "legos-last-space";
const space = ref(""),
  picked = ref(""),
  menu = ref(false),
  busy = ref(false),
  composer = ref<InstanceType<typeof ChatComposer>>();
let started: Promise<string> | null = null;
let startedFor = "";

const spaceName = computed(
  () =>
    factory.projects.find((p) => p.id === space.value)?.name ??
    "Choose a space",
);
const first = computed(() => session.user?.name.split(" ")[0] ?? "");
const greeting = computed(() => {
  const h = new Date().getHours();
  const part =
    h < 12 ? "Good morning" : h < 18 ? "Good afternoon" : "Good evening";
  return first.value ? `${part}, ${first.value}` : part;
});
const starters = [
  "Explain how this codebase is laid out",
  "What changed in the last week?",
  "Find the riskiest part of this code",
];

function openAdd(start: "" | "clone" = "") {
  ui.addSpaceStart.value = start;
  ui.addSpaceOpen.value = true;
}
function chooseSpace(id: string) {
  space.value = id;
  try {
    localStorage.setItem(spaceKey, id);
  } catch {
    /* Browser storage can be disabled. */
  }
}
function initSpace() {
  const q = route.query.space;
  if (typeof q === "string" && q) return chooseSpace(q);
  if (space.value) return;
  let last = "";
  try {
    last = localStorage.getItem(spaceKey) ?? "";
  } catch {
    /* Browser storage can be disabled. */
  }
  space.value = factory.projects.some((p) => p.id === last)
    ? last
    : (factory.projects[0]?.id ?? "");
}
watch(() => [route.query.space, factory.projects.length], initSpace);
onMounted(() => {
  initSpace();
  void store.loadModels().catch(() => undefined);
});
function updatePersona(p: {
  id: string;
  model?: string;
  permission?: PermissionLevel;
}) {
  void personas
    .update(p.id, {
      ...(p.model !== undefined ? { model: p.model } : {}),
      ...(p.permission ? { permission: p.permission } : {}),
    })
    .catch((e) => toast(e instanceof Error ? e.message : String(e)));
}
onBeforeUnmount(() => {
  if (started)
    void started.then((id) => store.remove(id)).catch(() => undefined);
});

function ensureChat() {
  const projectId = space.value;
  return (started ??= store
    .create({
      project_id: projectId,
      ...(picked.value ? { persona_id: picked.value } : {}),
    })
    .then((c) => {
      startedFor = projectId;
      return c.id;
    })
    .catch((e) => {
      started = null;
      throw e;
    }));
}
async function send(p: {
  content: string;
  files: ChatUpload[];
  persona_id?: string;
}) {
  busy.value = true;
  try {
    const id = await ensureChat();
    if (startedFor !== space.value)
      await store.update(id, { project_id: space.value });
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
    const chat = store.chats.find((c) => c.id === id) ?? {
      id,
      project_id: space.value,
    };
    started = null;
    void store
      .send(id, body, attachments)
      .catch((e) => toast(e instanceof Error ? e.message : String(e)));
    await router.push(threadPath(chat));
  } catch (e) {
    composer.value?.restore("", p.content, []);
    toast(e instanceof Error ? e.message : String(e));
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <div class="lg-scroll" style="flex: 1">
    <div class="lg-center lg-start">
      <div class="lg-center-col">
        <div class="lg-mark" aria-hidden="true">L</div>
        <h1 class="lg-display" style="margin: 0">
          {{ greeting }}
        </h1>
        <ChatComposer
          ref="composer"
          v-model:persona="picked"
          style="width: 100%"
          :models="store.models"
          :personas="personas.personas"
          :ensure-chat="ensureChat"
          :busy="busy"
          :readonly="!session.canWrite"
          @send="send"
          @update-persona="updatePersona"
          @error="toast"
        />
        <div class="lg-start-space">
          <Popover v-model:open="menu" up>
            <template #trigger="{ toggle }">
              <Button
                variant="ghost"
                small
                class="lg-space-trigger"
                data-test="space-picker"
                :aria-expanded="menu"
                @click="toggle"
                ><Folder class="icon" />{{ spaceName
                }}<ChevronDown class="icon"
              /></Button>
            </template>
            <button
              v-for="p in factory.projects"
              :key="p.id"
              type="button"
              :aria-pressed="p.id === space"
              @click="
                router.replace({ query: { ...route.query, space: p.id } });
                menu = false;
              "
            >
              <Check
                class="icon"
                :style="{ opacity: p.id === space ? 1 : 0 }"
              />{{ p.name }}
            </button>
            <button type="button" @click="openAdd()">
              <FolderPlus class="icon" />Add folder as space…
              <span class="lg-kbd"><kbd>⌘</kbd><kbd>O</kbd></span>
            </button>
            <button type="button" @click="openAdd('clone')">
              <GitFork class="icon" />Clone a repository…
            </button>
          </Popover>
        </div>
        <div class="lg-chips" aria-label="Starters">
          <button
            v-for="s in starters"
            :key="s"
            type="button"
            class="lg-chipbtn"
            @click="composer?.fill(s)"
          >
            {{ s }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
