<script setup lang="ts">
import { computed } from "vue";
import { ShieldAlert } from "lucide-vue-next";
import Button from "../../components/ui/Button.vue";
import type { ChatPermission, ChatPermissionDecision } from "../../types/api";
import type { Persona } from "../../types/workspace";
import { permissionLabel } from "./workspace";

const props = defineProps<{ permission: ChatPermission; persona?: Persona }>();
defineEmits<{ answer: [decision: ChatPermissionDecision] }>();

const action = computed(
  () =>
    props.permission.action ||
    `${props.permission.server} · ${props.permission.tool}`,
);
const verb = computed(() => {
  const w = props.permission.action?.split(/[\s:]/)[0].toLowerCase();
  return w && /^[a-z]+$/.test(w) ? ` and ${w}` : "";
});
const state = computed(() => props.permission.state);
const decided = computed(() =>
  ["allowed", "denied", "expired"].includes(state.value),
);
const outcome = computed(
  () =>
    ({ allowed: "Approved", denied: "Denied", expired: "Expired, refused" })[
      state.value as string
    ],
);
</script>
<template>
  <div
    class="lg-approval"
    :class="{
      ok: state === 'allowed',
      no: state === 'denied' || state === 'expired',
    }"
    role="group"
    :aria-label="`Approval needed: ${action}`"
    data-test="held-approval"
  >
    <div>
      <div class="act" data-test="approval-action">{{ action }}</div>
      <small class="lg-hint"
        >{{
          persona
            ? `${persona.name} · ${permissionLabel[persona.permission]}`
            : "Agent"
        }}
        <template v-if="permission.reason">
          · {{ permission.reason }}</template
        ></small
      >
    </div>
    <div
      v-if="permission.taint_sources?.length"
      class="lg-taint"
      data-test="approval-taint"
    >
      <ShieldAlert class="icon" aria-hidden="true" />
      <span
        >This turn read outside content:
        <b>{{ permission.taint_sources.join("; ") }}</b></span
      >
    </div>
    <details v-if="permission.input">
      <summary>Input</summary>
      <pre
        class="lg-cmd"
        style="white-space: pre-wrap; overflow-wrap: anywhere"
        >{{ permission.input }}</pre>
    </details>
    <div v-if="!decided" style="display: flex; gap: 8px">
      <Button
        variant="primary"
        small
        :disabled="state !== 'pending'"
        data-test="approval-approve"
        @click="$emit('answer', 'allow')"
        >Approve{{ verb }}</Button
      >
      <Button
        small
        :disabled="state !== 'pending'"
        data-test="approval-deny"
        @click="$emit('answer', 'deny')"
        >Deny</Button
      >
    </div>
    <small v-else class="lg-hint" data-test="approval-outcome">{{
      outcome
    }}</small>
  </div>
</template>
