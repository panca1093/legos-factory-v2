<script setup lang="ts">
import { computed } from "vue";
import { ChevronRight, GitPullRequest, RotateCw } from "lucide-vue-next";
import type { ChatMessage } from "../../stores/chats";
import type { ChatPermissionDecision } from "../../types/api";
import type { Persona } from "../../types/workspace";
import { renderMarkdownCached, stepLine } from "../chats/chatUtils";
import HeldApproval from "./HeldApproval.vue";
import {
  initial,
  personaColor,
  pullRequestLink,
  workSummary,
} from "./workspace";

const props = defineProps<{
  message: ChatMessage;
  chatId: string;
  persona?: Persona;
  canRetry?: boolean;
}>();
defineEmits<{
  answer: [reqId: string, decision: ChatPermissionDecision];
  retry: [];
}>();

const steps = computed(() => props.message.steps ?? []);
const summary = computed(() => workSummary(steps.value));
const pr = computed(() => pullRequestLink(props.message.content));
const waiting = computed(
  () =>
    !!props.message.pending && !props.message.content && !steps.value.length,
);
</script>
<template>
  <article
    class="lg-turnrow"
    :aria-label="`${persona?.name ?? 'Agent'} replied`"
  >
    <span
      class="lg-avatar sm"
      :style="{ background: personaColor(persona?.color ?? 'brand') }"
      aria-hidden="true"
      >{{ initial(persona?.name ?? "A") }}</span
    >
    <div class="lg-turn">
      <details v-if="message.thinking" class="lg-think" data-test="thinking">
        <summary>
          <ChevronRight class="icon" aria-hidden="true" />{{
            message.pending ? "Thinking" : "Thought"
          }}
        </summary>
        <div class="body">{{ message.thinking }}</div>
      </details>
      <details
        v-if="steps.length"
        class="lg-worklog"
        :open="!!message.pending"
        data-test="worklog"
      >
        <summary>
          <ChevronRight class="icon" aria-hidden="true" /><span
            data-test="worklog-summary"
            >{{ summary || `Used ${steps.length} tools` }}</span
          >
        </summary>
        <div class="steps">
          <div
            v-for="(s, i) in steps"
            :key="i"
            class="lg-step"
            :class="{ failed: s.failed }"
          >
            <span v-if="s.class" class="cls">{{
              s.class.replace("_", " ")
            }}</span>
            <span>{{ stepLine(s) }}</span>
          </div>
        </div>
      </details>
      <div v-if="message.content" class="lg-reply">
        <div
          class="md"
          v-html="
            renderMarkdownCached(chatId + ':' + message.id, message.content)
          "
        ></div>
        <i v-if="message.pending" class="lg-caret" aria-hidden="true"></i>
      </div>
      <span v-if="waiting" class="typing" role="status" aria-label="Thinking"
        ><i></i><i></i><i></i
      ></span>
      <HeldApproval
        v-for="p in message.permissions ?? []"
        :key="p.id"
        :permission="p"
        :persona="persona"
        @answer="(d) => $emit('answer', p.id, d)"
      />
      <div v-if="pr" class="lg-outputs" data-test="outputs">
        <a
          class="lg-output"
          :href="pr"
          target="_blank"
          rel="noopener noreferrer"
        >
          <GitPullRequest class="icon" aria-hidden="true" />
          <span
            ><b>Pull request</b><br /><span class="k">{{
              pr.replace("https://github.com/", "")
            }}</span></span
          >
        </a>
      </div>
      <div v-if="message.error" class="ch-err" role="alert">
        {{ message.error }}
        <button
          v-if="canRetry"
          type="button"
          class="retry"
          @click="$emit('retry')"
        >
          <RotateCw class="icon" />Retry
        </button>
      </div>
    </div>
  </article>
</template>
