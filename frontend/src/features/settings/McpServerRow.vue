<script setup lang="ts">
import { toneOf } from "./tone";
import { computed, reactive, ref } from "vue";
import { MoreHorizontal } from "lucide-vue-next";
import Popover from "../../components/ui/Popover.vue";
import { usePersonas } from "../../stores/personas";
import { api, MCP_ROLES, type McpServer } from "../../types/api";
import type { Persona } from "../../types/workspace";

const props = defineProps<{
  server: McpServer;
  canManage: boolean;
  serverNames?: string[];
}>();
const emit = defineEmits<{ changed: [] }>();
const personas = usePersonas();

const open = ref(false),
  editing = ref(false),
  busy = ref(false),
  error = ref("");
const edit = reactive({
  name: "",
  secrets: [] as { key: string; value: string }[],
});
const base = computed(() => `/api/v1/mcp-servers/${props.server.id}`);
const unattendedRole = computed(() =>
  props.server.roles.some((r) => r !== "chat"),
);
const menu = ref(false);
const discovered = computed(() => !!props.server.discovered_at);
const enabledCount = computed(
  () => props.server.tools.filter((t) => t.enabled).length,
);
const target = computed(() =>
  props.server.transport === "http"
    ? props.server.url
    : [props.server.command, ...(props.server.args ?? [])].join(" "),
);

async function run(action: () => Promise<unknown>, notify = true) {
  busy.value = true;
  error.value = "";
  try {
    await action();
    if (notify) emit("changed");
    return true;
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
    return false;
  } finally {
    busy.value = false;
  }
}
async function signIn() {
  const win = window.open("", "_blank");
  if (win) win.opener = null;
  const ok = await run(async () => {
    const res = await api.post<{ authorize_url: string }>(
      `${base.value}/oauth/start`,
    );
    if (win) win.location.href = res.authorize_url;
    else window.location.assign(res.authorize_url);
  });
  if (!ok) win?.close();
}
const isOAuth = computed(() => props.server.auth === "oauth");
const expiry = computed(() =>
  props.server.expires_at
    ? new Date(props.server.expires_at).toLocaleString()
    : "",
);
const expiringSoon = computed(
  () =>
    !!props.server.expires_at &&
    new Date(props.server.expires_at).getTime() < Date.now() + 48 * 3600e3,
);
const needsSignIn = computed(
  () =>
    props.server.auth === "oauth" &&
    (props.server.status === "needs_sign_in" ||
      !props.server.signed_in ||
      expiringSoon.value),
);
const attention = computed(
  () => needsSignIn.value || !!props.server.last_error,
);
const statusText = computed(() => {
  const sv = props.server;
  if (sv.status === "disabled") return "Disabled";
  if (sv.status === "needs_sign_in") return "Sign-in needed";
  if (needsSignIn.value && sv.signed_in) return "Sign-in expiring";
  if (!discovered.value) return "Not discovered";
  return `${enabledCount.value} of ${sv.tools.length} tools on`;
});
const discover = () => run(() => api.post(`${base.value}/discover`));
const toggleStatus = () =>
  run(() =>
    api.patch(base.value, {
      status: props.server.status === "disabled" ? "active" : "disabled",
    }),
  );
async function toggleRole(role: string, el: HTMLInputElement) {
  const ok = await run(() =>
    api.put(`${base.value}/roles`, {
      roles: MCP_ROLES.filter((r) =>
        r === role ? el.checked : props.server.roles.includes(r),
      ),
    }),
  );
  if (!ok) el.checked = !el.checked;
}
async function toggleTool(name: string, el: HTMLInputElement) {
  const ok = await run(() =>
    api.put(`${base.value}/tools`, [{ name, enabled: el.checked }]),
  );
  if (!ok) el.checked = !el.checked;
}
function remove() {
  if (
    !window.confirm(`Remove "${props.server.name}"? Its secrets are deleted.`)
  )
    return;
  void run(() => api.del(base.value));
}
function startEdit() {
  edit.name = props.server.name;
  edit.secrets = [];
  editing.value = true;
}
async function saveEdit() {
  const patch: Record<string, unknown> = {};
  if (edit.name.trim() !== props.server.name) patch.name = edit.name.trim();
  const filled = edit.secrets.filter((s) => s.key.trim() || s.value);
  if (filled.length)
    patch.secret = Object.fromEntries(
      filled.map((s) => [s.key.trim(), s.value]),
    );
  if (!Object.keys(patch).length) {
    editing.value = false;
    return;
  }
  await run(() => api.patch(base.value, patch));
  if (!error.value) editing.value = false;
}
type Access = "all" | "on" | "partial" | "off";
const toolPrefix = computed(() => `mcp__${props.server.name}__`);
const accessOf = (p: Persona): Access =>
  !p.mcp_allow.length
    ? "all"
    : p.mcp_allow.includes(props.server.name)
      ? "on"
      : p.mcp_allow.some((n) => n.startsWith(toolPrefix.value))
        ? "partial"
        : "off";
const accessLabel: Record<Access, string> = {
  all: "all servers",
  on: "all its tools",
  partial: "some tools",
  off: "off",
};
const withoutServer = (list: string[]) =>
  list.filter(
    (n) => n !== props.server.name && !n.startsWith(toolPrefix.value),
  );
function toggleAgent(p: Persona) {
  const state = accessOf(p);
  const others = (props.serverNames ?? []).filter(
    (n) => n !== props.server.name,
  );
  let next: string[];
  if (state === "off") next = [...p.mcp_allow, props.server.name];
  else if (state === "partial") {
    if (
      !window.confirm(
        `${p.name} can use only some ${props.server.name} tools. Allow the whole server?`,
      )
    )
      return;
    next = [...withoutServer(p.mcp_allow), props.server.name];
  } else if (state === "all") {
    if (
      !window.confirm(
        `${p.name} can use every server now. Allow all except ${props.server.name}?`,
      )
    )
      return;
    next = others;
  } else next = withoutServer(p.mcp_allow);
  if (!next.length) {
    if (!others.length) {
      error.value = `${p.name} would be left with no servers, which means every server.`;
      return;
    }
    next = others;
  }
  void run(() => personas.update(p.id, { mcp_allow: next }), false);
}
const toolKind = (t: McpServer["tools"][number]) =>
  t.unusable ? "Unusable" : t.read_only ? "Read-only" : "Writing";
const canEnable = (t: McpServer["tools"][number]) => !t.unusable;
function whyLocked(t: McpServer["tools"][number]) {
  if (t.unusable)
    return t.unusable_reason || "Claude Code cannot address this tool name";
  return "";
}
</script>
<template>
  <div class="connection" :data-mcp="server.name">
    <span
      class="provider-logo"
      :data-tone="toneOf(server.name)"
      aria-hidden="true"
      >{{ server.name[0]?.toUpperCase() || "M" }}</span
    >
    <div class="grow">
      <h3>{{ server.name }}</h3>
      <p>
        MCP · {{ server.transport }} · {{ target }}
        <template v-if="server.secret_keys?.length">
          · secrets: {{ server.secret_keys.join(", ") }}</template
        >
      </p>
      <p v-if="isOAuth" class="help" data-test="mcp-oauth-state">
        OAuth ·
        <template v-if="server.status === 'needs_sign_in' || !server.signed_in"
          >sign-in needed</template
        ><template v-else
          >signed in<template v-if="expiry">
            · access token until {{ expiry }}</template
          ></template
        >
        <template v-if="server.oauth_client">
          · {{ server.oauth_client }} client</template
        >
      </p>
      <p v-if="server.last_error" class="form-error" data-test="mcp-last-error">
        {{ server.last_error }}
      </p>
    </div>
    <div class="connection-meta">
      <span class="status" :class="{ bad: attention }" data-test="mcp-status">{{
        statusText
      }}</span>
      <span v-if="server.approx_tokens" class="pill" data-test="mcp-tokens"
        >~{{ server.approx_tokens }} tokens</span
      >
      <template v-if="canManage">
        <button
          v-if="needsSignIn"
          class="btn small primary"
          data-test="mcp-sign-in"
          :disabled="busy"
          @click="signIn"
        >
          {{ server.signed_in ? "Sign in again" : "Sign in" }}
        </button>
        <button
          v-else-if="!discovered"
          class="btn small primary"
          :disabled="busy"
          @click="discover"
        >
          Discover
        </button>
        <Popover v-model:open="menu">
          <template #trigger="{ toggle, open: isOpen }">
            <button
              class="btn small icon-only"
              type="button"
              :aria-label="`More for ${server.name}`"
              aria-haspopup="menu"
              :aria-expanded="isOpen"
              @click="toggle"
            >
              <MoreHorizontal class="icon" aria-hidden="true" />
            </button>
          </template>
          <button
            type="button"
            role="menuitem"
            :disabled="busy"
            @click="discover"
          >
            Test and discover again
          </button>
          <button type="button" role="menuitem" @click="open = !open">
            {{ open ? "Hide tools and roles" : "Tools and roles" }}
          </button>
          <button type="button" role="menuitem" @click="startEdit">
            Rename or rotate
          </button>
          <button
            type="button"
            role="menuitem"
            :disabled="busy"
            @click="toggleStatus"
          >
            {{ server.status === "disabled" ? "Turn on" : "Turn off" }}
          </button>
          <button type="button" role="menuitem" class="danger" @click="remove">
            Remove
          </button>
        </Popover>
      </template>
      <button v-else class="btn small" @click="open = !open">
        {{ open ? "Hide tools" : "Tools and roles" }}
      </button>
    </div>

    <div v-if="personas.personas.length" style="flex-basis: 100%">
      <span :id="`mcp-agents-${server.id}`" class="form-label"
        >Agents allowed</span
      >
      <div
        class="lg-chips"
        role="group"
        :aria-labelledby="`mcp-agents-${server.id}`"
        style="justify-content: flex-start; margin-top: 6px"
      >
        <button
          v-for="p in personas.personas"
          :key="p.id"
          type="button"
          class="lg-chipbtn"
          :class="{ on: accessOf(p) === 'on' || accessOf(p) === 'all' }"
          :aria-pressed="
            accessOf(p) === 'partial'
              ? 'mixed'
              : accessOf(p) === 'on' || accessOf(p) === 'all'
          "
          :disabled="!canManage || busy || personas.pending[p.id]"
          :data-test="`mcp-agent-${p.name}`"
          :data-access="accessOf(p)"
          :title="accessLabel[accessOf(p)]"
          @click="toggleAgent(p)"
        >
          {{ p.name
          }}<template v-if="accessOf(p) === 'partial'"> (some tools)</template>
        </button>
      </div>
      <p class="help">Agents with no servers picked can use all of them.</p>
    </div>

    <form
      v-if="editing"
      class="form-grid"
      style="flex-basis: 100%"
      @submit.prevent="saveEdit"
    >
      <div class="form-group">
        <label :for="`mcp-rename-${server.id}`">Name</label>
        <input :id="`mcp-rename-${server.id}`" v-model="edit.name" />
      </div>
      <div v-if="!isOAuth" class="form-group">
        <span class="form-label">Replace secrets</span>
        <p class="help">
          Anything entered here replaces all stored secrets. Leave empty to keep
          them.
        </p>
        <div v-for="(s, i) in edit.secrets" :key="i" class="row">
          <input v-model="s.key" aria-label="Secret name" />
          <input
            v-model="s.value"
            aria-label="Secret value"
            type="password"
            autocomplete="new-password"
          />
        </div>
        <button
          class="btn small"
          type="button"
          @click="edit.secrets.push({ key: '', value: '' })"
        >
          Add secret
        </button>
      </div>
      <div class="row">
        <button class="btn primary small" type="submit" :disabled="busy">
          Save
        </button>
        <button class="btn small" type="button" @click="editing = false">
          Cancel
        </button>
      </div>
    </form>

    <div v-if="open" style="flex-basis: 100%">
      <fieldset :disabled="!canManage || busy">
        <legend class="form-label">Offered to</legend>
        <label v-for="r in MCP_ROLES" :key="r" style="margin-right: 14px">
          <input
            type="checkbox"
            :data-test="`mcp-role-${r}`"
            :checked="server.roles.includes(r)"
            @change="toggleRole(r, $event.target as HTMLInputElement)"
          />
          {{ r }}
        </label>
      </fieldset>
      <p v-if="!discovered" class="help">
        Discover the server's tools to choose which ones agents may use.
      </p>
      <div
        v-for="t in server.tools"
        :key="t.name"
        class="switch-row"
        :data-tool="t.name"
      >
        <div>
          <b>{{ t.name }}</b>
          <span
            class="pill"
            :class="t.unusable ? 'red' : t.read_only ? 'green' : 'orange'"
            style="margin-left: 6px"
            >{{ toolKind(t) }}</span
          >
          <span class="help"> · ~{{ t.size }} tokens</span>
          <p class="help">{{ t.description }}</p>
          <p v-if="whyLocked(t)" class="help">{{ whyLocked(t) }}</p>
          <p
            v-if="t.enabled && !t.read_only && !t.unusable && unattendedRole"
            class="help"
            :data-test="`mcp-warn-${t.name}`"
          >
            Agent bisa menjalankan tool ini tanpa persetujuan
          </p>
        </div>
        <label class="switch"
          ><input
            type="checkbox"
            :aria-label="`Enable ${t.name}`"
            :data-test="`mcp-tool-${t.name}`"
            :checked="t.enabled"
            :disabled="!canManage || busy || (!t.enabled && !canEnable(t))"
            @change="
              toggleTool(t.name, $event.target as HTMLInputElement)
            " /><span></span
        ></label>
      </div>
    </div>
    <p v-if="error" class="form-error" role="alert" style="flex-basis: 100%">
      {{ error }}
    </p>
  </div>
</template>

<style scoped>
.connection {
  flex-wrap: wrap;
}
.grow {
  flex-basis: 220px;
  overflow-wrap: anywhere;
}
.connection-meta {
  max-width: 100%;
}
</style>
