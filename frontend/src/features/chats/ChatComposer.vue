<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from "vue";
import {
  AlertCircle,
  ArrowUp,
  Camera,
  Check,
  ChevronDown,
  FileText,
  FolderGit2,
  Link2,
  Mic,
  Paperclip,
  Plus,
  Shield,
  Sparkles,
  Square,
  X,
} from "lucide-vue-next";
import Button from "../../components/ui/Button.vue";
import Popover from "../../components/ui/Popover.vue";
import type { ChatModel } from "../../stores/chats";
import type { PermissionLevel, Persona } from "../../types/workspace";
import {
  initial,
  modelLabel,
  permissionLabel,
  personaColor,
  pickerLabel,
} from "../workspace/workspace";
import { deleteChatFile, uploadChatFile } from "../../services/api/chatFiles";
import {
  MAX_MESSAGE_BYTES,
  byteLength,
  fileSig,
  formatSize,
  precheckFile,
  type ChatUpload,
} from "./chatUtils";
const props = defineProps<{
  models: ChatModel[];
  busy?: boolean;
  canStop?: boolean;
  stopping?: boolean;
  readonly?: boolean;
  placeholder?: string;
  chatId?: string;
  ensureChat?: () => Promise<string>;
  dragging?: boolean;
  projects?: { id: string; name: string }[];
  personas?: Persona[];
}>();
const model = defineModel<string>("model", { default: "" });
const project = defineModel<string>("project", { default: "" });
const persona = defineModel<string>("persona", { default: "" });
const emit = defineEmits<{
  send: [
    payload: { content: string; files: ChatUpload[]; persona_id?: string },
  ];
  stop: [];
  updatePersona: [
    payload: { id: string; model?: string; permission?: PermissionLevel },
  ];
  error: [message: string];
}>();
const draft = ref(""),
  files = ref<ChatUpload[]>([]),
  menuOpen = ref(false),
  projectOpen = ref(false),
  plusOpen = ref(false),
  agentOpen = ref(false),
  agentModelOpen = ref(false),
  agentPermOpen = ref(false),
  linkOpen = ref(false),
  linkText = ref(""),
  ta = ref<HTMLTextAreaElement>(),
  picker = ref<HTMLInputElement>();
const ctrls = new Map<string, AbortController>();
let uploadChat = "";
let seq = 0;
const bytes = computed(() => byteLength(draft.value));
const tooLong = computed(() => bytes.value > MAX_MESSAGE_BYTES);
const locked = computed(() => props.busy || props.readonly);
const failed = computed(() => files.value.find((f) => f.status === "error"));
const uploading = computed(() =>
  files.value.filter((f) => f.status === "uploading"),
);
const fileBlock = computed(() =>
  failed.value
    ? `Upload failed for ${failed.value.name}. Remove it to send.`
    : uploading.value.length
      ? uploading.value.length === 1
        ? `Uploading ${uploading.value[0].name}…`
        : `Uploading ${uploading.value.length} files…`
      : "",
);
const canSend = computed(
  () =>
    !locked.value &&
    !tooLong.value &&
    !fileBlock.value &&
    draft.value.trim().length > 0,
);
const modelName = computed(
  () => props.models.find((m) => m.id === model.value)?.name ?? "Auto",
);
const projectName = computed(
  () => props.projects?.find((p) => p.id === project.value)?.name ?? "Project",
);
const workspace = computed(() => props.personas !== undefined);
const agentName = computed(() =>
  pickerLabel(props.personas ?? [], persona.value),
);
const picked = computed(
  () =>
    props.personas?.find((p) => p.id === persona.value) ??
    (props.personas?.length === 1 ? props.personas[0] : undefined),
);
const agentModels = computed(() => {
  const real = props.models.filter((m) => m.id);
  const h = picked.value?.harness;
  const scoped = h ? real.filter((m) => !m.harness || m.harness === h) : real;
  return [
    { id: "", name: "Default model" },
    ...(scoped.length ? scoped : real),
  ];
});
const agentModelName = computed(() => {
  const id = picked.value?.model ?? "";
  if (!id) return "Default model";
  return agentModels.value.find((m) => m.id === id)?.name ?? modelLabel(id);
});
const permLevels: PermissionLevel[] = ["ask", "edits", "full"];
function addLink() {
  const url = linkText.value.trim();
  if (!url) return;
  draft.value = draft.value ? `${draft.value}\n${url}` : url;
  linkText.value = "";
  linkOpen.value = false;
  void nextTick(resize);
}
function pickProject(id: string) {
  project.value = id;
  projectOpen.value = false;
}
const makePreview = (f: File) =>
  typeof URL.createObjectURL === "function"
    ? URL.createObjectURL(f)
    : undefined;
const revoke = (u: ChatUpload) => {
  if (u.preview && typeof URL.revokeObjectURL === "function")
    URL.revokeObjectURL(u.preview);
};
function resize() {
  const el = ta.value;
  if (!el) return;
  el.style.height = "auto";
  el.style.height = Math.min(el.scrollHeight, 240) + "px";
}
function submit() {
  if (!canSend.value) return;
  emit("send", {
    content: draft.value.trim(),
    files: files.value.map((f) => ({ ...f, preview: undefined })),
    ...(workspace.value ? { persona_id: persona.value } : {}),
  });
  files.value.forEach(revoke);
  ctrls.clear();
  draft.value = "";
  files.value = [];
  void nextTick(resize);
}
function keydown(e: KeyboardEvent) {
  if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
    e.preventDefault();
    submit();
  }
}
const slot = (key: string) => files.value.find((f) => f.key === key);
function discard(u: ChatUpload) {
  ctrls.get(u.key)?.abort();
  ctrls.delete(u.key);
  if (u.id && u.status === "done")
    void deleteChatFile(uploadChat, u.id).catch(() => undefined);
  revoke(u);
}
function remove(key: string) {
  const u = slot(key);
  if (!u) return;
  discard(u);
  files.value = files.value.filter((f) => f.key !== key);
}
function discardAll() {
  files.value.forEach(discard);
  files.value = [];
}
function start(key: string, chat: string) {
  const u = slot(key);
  if (!u) return;
  const ac = new AbortController();
  ctrls.set(key, ac);
  uploadChatFile(
    chat,
    u.file,
    (p) => {
      const cur = slot(key);
      if (cur) cur.progress = p;
    },
    ac.signal,
  ).then(
    (info) => {
      const cur = slot(key);
      if (!cur || ctrls.get(key) !== ac) {
        void deleteChatFile(chat, info.id).catch(() => undefined);
        return;
      }
      ctrls.delete(key);
      Object.assign(cur, {
        id: info.id,
        name: info.name,
        size: info.size,
        kind: info.kind,
        status: "done",
        progress: 1,
      });
    },
    (e: unknown) => {
      const cur = slot(key);
      if (!cur || ctrls.get(key) !== ac) return;
      ctrls.delete(key);
      Object.assign(cur, {
        status: "error",
        error: e instanceof Error ? e.message : "Upload failed.",
      });
    },
  );
}
async function attach(list: FileList | File[] | null) {
  if (!list?.length || locked.value) return;
  const errors: string[] = [];
  const accepted: ChatUpload[] = [];
  const counted = () => [
    ...files.value.filter((f) => f.status !== "error"),
    ...accepted,
  ];
  for (const file of list) {
    const sig = fileSig(file);
    if ([...files.value, ...accepted].some((f) => fileSig(f.file) === sig)) {
      errors.push(`${file.name} is already attached.`);
      continue;
    }
    const r = precheckFile(file, counted());
    if ("error" in r) {
      errors.push(r.error);
      continue;
    }
    accepted.push({
      key: `u${++seq}`,
      name: file.name,
      size: file.size,
      kind: r.kind,
      status: "uploading",
      progress: 0,
      preview: r.kind === "image" ? makePreview(file) : undefined,
      file,
    });
  }
  if (errors.length) emit("error", [...new Set(errors)].join(" "));
  if (!accepted.length) return;
  let chat = props.chatId || "";
  if (!chat) {
    try {
      chat = (await props.ensureChat?.()) ?? "";
    } catch (e) {
      accepted.forEach(revoke);
      emit("error", e instanceof Error ? e.message : String(e));
      return;
    }
  }
  if (!chat || (props.chatId && props.chatId !== chat)) {
    accepted.forEach(revoke);
    return;
  }
  uploadChat = chat;
  files.value = [...files.value, ...accepted];
  for (const u of accepted) start(u.key, chat);
}
function onPaste(e: ClipboardEvent) {
  const data = e.clipboardData;
  if (!data || data.getData("text/plain")) return;
  const images = [...data.files].filter((f) => f.type.startsWith("image/"));
  if (!images.length) return;
  e.preventDefault();
  const stamp = Date.now();
  void attach(
    images.map(
      (f, i) =>
        new File(
          [f],
          `pasted-${stamp}-${i + 1}.${f.type.split("/")[1]?.replace("jpeg", "jpg") || "png"}`,
          { type: f.type, lastModified: stamp },
        ),
    ),
  );
}
function onPick(e: Event) {
  const input = e.target as HTMLInputElement;
  void attach(input.files ? [...input.files] : null);
  input.value = "";
}
function restore(owner: string, content: string, restored: ChatUpload[]) {
  if (owner !== (props.chatId || "")) return;
  if (!draft.value.trim()) draft.value = content;
  if (restored.length && !files.value.length) {
    uploadChat = owner;
    files.value = restored.map((f) => ({
      ...f,
      preview: f.kind === "image" ? makePreview(f.file) : undefined,
    }));
  }
  void nextTick(resize);
}
watch(
  () => props.chatId,
  (id) => {
    if (files.value.length && id !== uploadChat) discardAll();
  },
);
onBeforeUnmount(discardAll);
defineExpose({
  restore,
  attach,
  focus: () => ta.value?.focus(),
  fill: (text: string) => {
    draft.value = text;
    void nextTick(resize);
  },
});
</script>
<template>
  <div class="composer" :class="{ drop: dragging }">
    <div v-if="files.length" class="ch-chips">
      <span
        v-for="f in files"
        :key="f.key"
        class="ch-chip"
        :class="{ up: f.status === 'uploading', err: f.status === 'error' }"
        :data-status="f.status"
      >
        <img v-if="f.preview" :src="f.preview" alt="" class="ch-thumb" />
        <AlertCircle v-else-if="f.status === 'error'" class="icon" />
        <FileText v-else class="icon" />
        <span class="ch-fn">{{ f.name }}</span>
        <span v-if="f.status === 'uploading'" class="ch-fs"
          >{{ Math.round(f.progress * 100) }}%</span
        >
        <span v-else-if="f.status === 'error'" class="ch-fs" role="alert">{{
          f.error
        }}</span>
        <span v-else class="ch-fs">{{ formatSize(f.size) }}</span>
        <span
          v-if="f.status === 'uploading'"
          class="ch-bar-fill"
          role="progressbar"
          :aria-label="`Uploading ${f.name}`"
          :aria-valuenow="Math.round(f.progress * 100)"
          aria-valuemin="0"
          aria-valuemax="100"
          :style="{ width: `${f.progress * 100}%` }"
        ></span>
        <button
          type="button"
          :aria-label="`Remove ${f.name}`"
          @click="remove(f.key)"
        >
          <X class="icon" />
        </button>
      </span>
    </div>
    <form v-if="linkOpen" class="ch-chips" @submit.prevent="addLink">
      <input
        v-model="linkText"
        class="lg-field"
        type="url"
        aria-label="Link"
        placeholder="https://…"
        style="max-width: 320px; min-height: 32px"
      />
      <Button small variant="primary" type="submit">Add link</Button>
    </form>
    <textarea
      ref="ta"
      v-model="draft"
      rows="1"
      aria-label="Message"
      :placeholder="
        readonly
          ? 'Viewers can read chats only.'
          : placeholder ||
            (workspace ? 'Describe a task or ask a question' : 'Ask anything…')
      "
      :disabled="locked"
      @input="resize"
      @keydown="keydown"
      @paste="onPaste"
    ></textarea>
    <div class="ch-bar">
      <Popover v-if="workspace" v-model:open="plusOpen" up>
        <template #trigger="{ toggle }">
          <button
            type="button"
            class="lg-icon-btn ch-tool"
            aria-label="Add to message"
            :aria-expanded="plusOpen"
            :disabled="locked"
            @click="toggle"
          >
            <Plus class="icon" />
          </button>
        </template>
        <button
          type="button"
          @click="
            picker?.click();
            plusOpen = false;
          "
        >
          <Paperclip class="icon" />Add files or photos
        </button>
        <button type="button" disabled title="Desktop app">
          <Camera class="icon" />Take a screenshot · Desktop app
        </button>
        <button type="button" disabled title="Desktop app">
          <Mic class="icon" />Dictation · Desktop app
        </button>
        <button type="button" @click="linkOpen = true">
          <Link2 class="icon" />Add a link
        </button>
      </Popover>
      <button
        v-else
        type="button"
        class="lg-icon-btn ch-tool"
        aria-label="Attach files"
        title="Attach images, PDFs or text files (or drop them here)"
        :disabled="locked"
        @click="picker?.click()"
      >
        <Paperclip class="icon" />
      </button>
      <input ref="picker" type="file" multiple hidden @change="onPick" />
      <Popover v-if="workspace" v-model:open="agentOpen" up>
        <template #trigger="{ toggle }">
          <Button
            variant="ghost"
            small
            class="ch-agent-btn"
            data-test="agent-picker"
            aria-label="Agent"
            :aria-expanded="agentOpen"
            :disabled="locked || personas!.length < 2"
            @click="toggle"
            ><span
              v-if="picked"
              class="ch-agent-av"
              :data-initial="initial(picked.name)"
              :style="{ background: personaColor(picked.color) }"
              aria-hidden="true"
            ></span
            >{{ agentName
            }}<ChevronDown v-if="personas!.length > 1" class="icon"
          /></Button>
        </template>
        <button
          v-for="p in [{ id: '', name: 'Auto' }, ...personas!]"
          :key="p.id"
          type="button"
          :aria-pressed="p.id === persona"
          @click="
            persona = p.id;
            agentOpen = false;
          "
        >
          <Check
            class="icon"
            :style="{ opacity: p.id === persona ? 1 : 0 }"
          />{{ p.name }}
        </button>
      </Popover>
      <span
        v-if="!workspace || tooLong || fileBlock"
        class="ch-hint"
        :class="{ over: tooLong || !!failed }"
        >{{
          tooLong
            ? `Message too long (${formatSize(bytes)} of 32 KB)`
            : fileBlock || "Enter to send · Shift+Enter for a new line"
        }}</span
      >
      <div class="ch-end">
        <template v-if="workspace">
          <Popover v-if="picked" v-model:open="agentModelOpen" up>
            <template #trigger="{ toggle }">
              <Button
                variant="ghost"
                small
                class="ch-agent-meta"
                data-test="agent-model"
                aria-label="Model"
                :aria-expanded="agentModelOpen"
                :disabled="locked"
                :title="picked.model || 'Default model'"
                @click="toggle"
                ><span class="ch-meta-txt">{{ agentModelName }}</span
                ><ChevronDown class="icon" aria-hidden="true"
              /></Button>
            </template>
            <button
              v-for="m in agentModels"
              :key="m.id"
              type="button"
              :aria-pressed="m.id === picked.model"
              @click="
                emit('updatePersona', { id: picked.id, model: m.id });
                agentModelOpen = false;
              "
            >
              <Check
                class="icon"
                :style="{ opacity: m.id === picked.model ? 1 : 0 }"
              />{{ m.name }}
            </button>
          </Popover>
          <Popover v-if="picked" v-model:open="agentPermOpen" up>
            <template #trigger="{ toggle }">
              <Button
                variant="ghost"
                small
                class="ch-agent-meta ch-agent-perm"
                data-test="agent-permission"
                aria-label="Access level"
                :aria-expanded="agentPermOpen"
                :disabled="locked"
                :title="permissionLabel[picked.permission]"
                @click="toggle"
                ><Shield class="icon" aria-hidden="true" /><span
                  class="ch-meta-txt"
                  >{{ permissionLabel[picked.permission] }}</span
                ><ChevronDown class="icon" aria-hidden="true"
              /></Button>
            </template>
            <button
              v-for="lvl in permLevels"
              :key="lvl"
              type="button"
              :aria-pressed="lvl === picked.permission"
              @click="
                emit('updatePersona', { id: picked.id, permission: lvl });
                agentPermOpen = false;
              "
            >
              <Check
                class="icon"
                :style="{ opacity: lvl === picked.permission ? 1 : 0 }"
              />{{ permissionLabel[lvl] }}
            </button>
          </Popover>
          <button
            type="button"
            class="lg-icon-btn ch-tool ch-mic"
            aria-label="Dictation"
            title="Dictation · coming soon"
            disabled
          >
            <Mic class="icon" />
          </button>
        </template>
        <Popover v-if="projects && !workspace" v-model:open="projectOpen" up>
          <template #trigger="{ toggle }">
            <Button
              variant="ghost"
              small
              data-test="project-chip"
              :aria-expanded="projectOpen"
              :disabled="locked"
              @click="toggle"
              ><FolderGit2 class="icon" />{{ projectName
              }}<ChevronDown class="icon"
            /></Button>
          </template>
          <button
            v-for="p in [{ id: '', name: 'No project' }, ...projects]"
            :key="p.id"
            type="button"
            :aria-pressed="p.id === project"
            @click="pickProject(p.id)"
          >
            <Check
              class="icon"
              :style="{ opacity: p.id === project ? 1 : 0 }"
            />{{ p.name }}
          </button>
        </Popover>
        <Popover v-if="!workspace" v-model:open="menuOpen" up>
          <template #trigger="{ toggle }">
            <Button
              variant="ghost"
              small
              :aria-expanded="menuOpen"
              :disabled="locked"
              @click="toggle"
              ><Sparkles class="icon" />{{ modelName
              }}<ChevronDown class="icon"
            /></Button>
          </template>
          <button
            v-for="m in models"
            :key="m.id"
            type="button"
            :aria-pressed="m.id === model"
            @click="model = m.id"
          >
            <Check
              class="icon"
              :style="{ opacity: m.id === model ? 1 : 0 }"
            />{{ m.name }}
          </button>
        </Popover>
        <button
          v-if="busy && canStop"
          type="button"
          class="ch-send ch-stop"
          aria-label="Stop"
          :disabled="stopping"
          @click="emit('stop')"
        >
          <Square class="icon" />
        </button>
        <button
          v-else
          type="button"
          class="ch-send"
          aria-label="Send"
          :disabled="!canSend"
          @click="submit"
        >
          <ArrowUp class="icon" />
        </button>
      </div>
    </div>
  </div>
</template>
