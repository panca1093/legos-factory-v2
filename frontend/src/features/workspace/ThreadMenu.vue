<script setup lang="ts">
import { ref } from "vue";
import { Check, Settings } from "lucide-vue-next";
import Popover from "../../components/ui/Popover.vue";
import {
  THREAD_WIDTHS,
  useWorkspaceUi,
  type ThreadWidth,
} from "../../composables/workspaceUi";

const ui = useWorkspaceUi();
const open = ref(false);
const widths = Object.keys(THREAD_WIDTHS) as ThreadWidth[];
</script>
<template>
  <div class="lg-thread-menu">
    <Popover v-model:open="open">
      <template #trigger="{ toggle }">
        <button
          type="button"
          class="lg-tb-btn"
          aria-label="Thread width"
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
    </Popover>
  </div>
</template>
