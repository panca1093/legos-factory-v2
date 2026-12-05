<script setup lang="ts">
import { computed, ref, watch } from "vue";
import {
  Check,
  ChevronRight,
  GitPullRequest,
  Lightbulb,
  RotateCw,
  X,
} from "lucide-vue-next";
import type { ChatMessage } from "../../stores/chats";
import type { ChatPermissionDecision } from "../../types/api";
import type { Persona } from "../../types/workspace";
import { renderMarkdownCached } from "../chats/chatUtils";
import { enhance } from "../chats/richBlocks";
import HeldApproval from "./HeldApproval.vue";
import { usePersonas } from "../../stores/personas";
import {
  initial,
  personaColor,
  modelLabel,
  pullRequestLink,
  runsOn,
  stepLabel,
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

const personas = usePersonas();
const md = ref<HTMLElement>();
// Diagrams and column grips are added once the reply stops streaming, so a half-written block never flickers.
watch(
  () => [props.message.pending, props.message.content, md.value] as const,
  ([pending]) => {
    if (!pending) enhance(md.value);
  },
  { flush: "post", immediate: true },
);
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
      <div v-if="persona" class="lg-turn-who">
        <b>{{ persona.name }}</b>
        <span class="lg-hint"
          >· {{ runsOn(persona, personas.harnesses)
          }}<template v-if="message.usage?.model || persona.model">
            · {{ modelLabel(message.usage?.model || persona.model) }}</template
          ></span
        >
      </div>
      <details v-if="message.thinking" class="lg-think" data-test="thinking">
        <summary>
          <Lightbulb class="icon lg-think-ico" aria-hidden="true" />{{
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
          <span data-test="worklog-summary">{{
            summary || `Used ${steps.length} tools`
          }}</span><ChevronRight class="icon lg-chev" aria-hidden="true" />
        </summary>
        <div class="steps">
          <div
            v-for="(s, i) in steps"
            :key="i"
            class="lg-step"
            :class="{
              failed: s.failed,
              done: !s.failed && !(message.pending && i === steps.length - 1),
              running: !s.failed && message.pending && i === steps.length - 1,
            }"
          >
            <span class="lg-step-dot" aria-hidden="true">
              <X v-if="s.failed" class="icon" />
              <Check
                v-else-if="!(message.pending && i === steps.length - 1)"
                class="icon"
              />
            </span>
            <b
              class="lg-step-name"
              :data-verb="stepLabel(s).verb"
              :title="s.name"
              >{{ stepLabel(s).verb }}</b
            >
            <span
              v-if="stepLabel(s).arg"
              class="lg-step-arg"
              :title="stepLabel(s).arg"
              >{{ stepLabel(s).arg }}</span
            >
          </div>
        </div>
      </details>
      <div v-if="message.content" class="lg-reply">
        <div
          ref="md"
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
