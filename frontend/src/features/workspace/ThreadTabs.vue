<script setup lang="ts">
import { computed } from "vue";
import { X } from "lucide-vue-next";
import { useRoute, useRouter } from "vue-router";
import { useWorkspaceUi } from "../../composables/workspaceUi";
import { useChats } from "../../stores/chats";
import { chatTitle } from "../chats/chatUtils";
import { threadPath } from "./workspace";

const store = useChats(),
  ui = useWorkspaceUi(),
  route = useRoute(),
  router = useRouter();
const current = computed(() => String(route.params.chatId ?? ""));
const open = computed(() =>
  ui.tabs.value.flatMap((id) => store.chats.find((c) => c.id === id) ?? []),
);
function close(id: string) {
  const at = open.value.findIndex((c) => c.id === id);
  const list = open.value;
  ui.tabs.value = ui.tabs.value.filter((t) => t !== id);
  if (id !== current.value) return;
  const next = list[at + 1] ?? list[at - 1];
  void router.push(next ? threadPath(next) : "/start");
}
</script>
<template>
  <nav class="lg-tabs" aria-label="Open threads">
    <div
      v-for="c in open"
      :key="c.id"
      class="lg-tab"
      :class="{ on: c.id === current }"
    >
      <RouterLink
        :to="threadPath(c)"
        :title="chatTitle(c)"
        :aria-current="c.id === current ? 'page' : undefined"
        ><i v-if="store.busy[c.id]" class="live" aria-hidden="true"></i
        ><span>{{ chatTitle(c) }}</span></RouterLink
      >
      <button
        type="button"
        :aria-label="`Close ${chatTitle(c)}`"
        @click="close(c.id)"
      >
        <X class="icon" aria-hidden="true" />
      </button>
    </div>
  </nav>
</template>
