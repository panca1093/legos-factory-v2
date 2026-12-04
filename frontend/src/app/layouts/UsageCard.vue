<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  useId,
} from "vue";
import { RouterLink } from "vue-router";
import {
  Asterisk,
  ArrowLeft,
  ChevronRight,
  CircleGauge,
  Hexagon,
  Orbit,
  RefreshCw,
  Terminal,
  UserCog,
} from "lucide-vue-next";
import {
  api,
  type AgentAccount,
  type AgentInfo,
  type AgentsResponse,
  type UsageSummary,
  type UsageWindow,
} from "../../types/api";
import { resetsIn } from "../../composables/presentation";

const agents = ref<AgentInfo[]>([]);
const week = ref<Record<string, { tokens: number; runs: number }> | null>(null);
const loadedAt = ref(0);
const now = ref(Date.now());
const refreshing = ref(false);
const unavailable = ref(false);
const open = ref(false);
const mode = ref<"compact" | "detailed">("compact");
const selected = ref("");
const trigger = ref<HTMLButtonElement>();
const card = ref<HTMLElement>();
const panel = ref<HTMLElement>();
const detail = ref<HTMLElement>();
const pos = ref<Record<string, string>>({});
const detailLeft = ref<number | null>(null);
const panelId = useId();
let timer: ReturnType<typeof setInterval> | undefined;

const icons: Partial<Record<string, typeof CircleGauge>> = {
  claude: Asterisk,
  codex: Hexagon,
  opencode: Terminal,
  antigravity: Orbit,
};
const windows = (acc: AgentAccount) =>
  (acc.usage?.groups ?? [{ name: "", ...acc.usage }]).flatMap((group) =>
    [
      { short: "5h", period: "Session", w: group.session },
      { short: "wk", period: "Weekly", w: group.week },
    ].flatMap(({ short, period, w }) =>
      w
        ? [
            {
              key: `${group.name}:${short}`,
              short,
              period,
              group: group.name,
              name: [group.name, period].filter(Boolean).join(" "),
              w,
            },
          ]
        : [],
    ),
  );
const pct = (w: UsageWindow) =>
  Math.min(100, Math.max(0, Math.round(w.used_pct)));
const tone = (w: UsageWindow) =>
  pct(w) >= 90 ? "high" : pct(w) >= 70 ? "warn" : "";
const width = (w: UsageWindow) => `${Math.min(100, Math.max(0, w.used_pct))}%`;
const enabled = computed(() =>
  agents.value.filter((a) => a.installed && a.enabled),
);
const rows = computed(() =>
  enabled.value.flatMap((agent) => {
    const subscribed = agent.accounts.filter(
      (a) => a.status === "signed_in" && windows(a).length,
    );
    const accounts =
      subscribed.length || agent.id !== "antigravity"
        ? subscribed
        : agent.accounts.filter((a) => !a.api);
    const account = accounts.find((a) => a.active) ?? accounts[0];
    if (!account) return [];
    const limits = windows(account);
    const highest = limits.reduce<(typeof limits)[number] | undefined>(
      (max, m) => (!max || pct(m.w) > pct(max.w) ? m : max),
      undefined,
    );
    return [{ agent, account, accounts, limits, highest }];
  }),
);
const openedProvider = computed(() =>
  rows.value.find((r) => r.agent.id === selected.value),
);
const limitStatus = (a: AgentAccount) =>
  a.status === "signed_out" ? "Sign in" : "Quota unavailable";
const apiRows = computed(() =>
  enabled.value.flatMap((agent) =>
    agent.accounts.flatMap((account) => {
      if (!account.api || account.status !== "signed_in") return [];
      const key = `${agent.id}/${account.id}`;
      const stats = week.value && (week.value[key] ?? { tokens: 0, runs: 0 });
      return [{ key, account, host: account.api.host, stats }];
    }),
  ),
);
const numbers = new Intl.NumberFormat("en-US", { notation: "compact" });
const summaryLabel = computed(() =>
  [
    "Show usage",
    ...rows.value.map(({ agent, account, highest }) =>
      highest
        ? `${agent.name} ${highest.name} ${pct(highest.w)}% used`
        : `${agent.name} ${limitStatus(account)}`,
    ),
  ].join(", "),
);
const updated = computed(() => {
  if (!loadedAt.value) return "";
  const min = Math.max(0, Math.floor((now.value - loadedAt.value) / 60000));
  return min < 1 ? "Updated just now" : `Updated ${min} min ago`;
});

async function load() {
  const tz = encodeURIComponent(
    Intl.DateTimeFormat().resolvedOptions().timeZone,
  );
  const [providers, summary] = await Promise.allSettled([
    api.get<AgentsResponse>("/api/v1/agents"),
    api.get<UsageSummary>(`/api/v1/usage/summary?days=7&tz=${tz}`),
  ]);
  unavailable.value = providers.status === "rejected";
  if (providers.status === "fulfilled") {
    agents.value = providers.value.agents ?? [];
    loadedAt.value = Date.now();
    now.value = loadedAt.value;
  }
  if (summary.status === "fulfilled") {
    week.value = Object.fromEntries(
      (summary.value.accounts ?? []).map((a) => [
        `${a.agent}/${a.account_id}`,
        { tokens: a.tokens_in + a.tokens_out, runs: a.runs },
      ]),
    );
  }
}

async function refresh() {
  if (refreshing.value) return;
  refreshing.value = true;
  try {
    await Promise.allSettled(
      rows.value.flatMap(({ agent, accounts }) =>
        accounts.map((a) =>
          api.post(`/api/v1/agents/${agent.id}/accounts/${a.id}/refresh`),
        ),
      ),
    );
    await load();
  } finally {
    refreshing.value = false;
  }
}

function place() {
  const r = card.value?.getBoundingClientRect();
  if (!r) return;
  const gutter = 12;
  const w = Math.min(368, window.innerWidth - gutter * 2);
  const above = r.top - gutter;
  const below = window.innerHeight - r.bottom - gutter;
  const up = above >= 260 || above > below;
  const left = Math.max(
    gutter,
    Math.min(r.left, window.innerWidth - w - gutter),
  );
  const next = left + w + 8;
  const prev = left - w - 8;
  detailLeft.value =
    next + w <= window.innerWidth - gutter
      ? next
      : prev >= gutter
        ? prev
        : null;
  pos.value = {
    width: `${w}px`,
    left: `${left}px`,
    maxHeight: `${Math.max(0, (up ? above : below) - 6)}px`,
    ...(up
      ? { bottom: `${window.innerHeight - r.top + 6}px` }
      : { top: `${r.bottom + 6}px` }),
  };
}

function scrolled(e: Event) {
  const target = e.target as Node;
  if (
    open.value &&
    !panel.value?.contains(target) &&
    !detail.value?.contains(target)
  )
    place();
}

function close(returnFocus = false) {
  open.value = false;
  selected.value = "";
  if (returnFocus) trigger.value?.focus();
}

async function toggle() {
  if (open.value) {
    close(true);
    return;
  }
  now.value = Date.now();
  place();
  open.value = true;
  await nextTick();
  panel.value?.focus();
}

async function showProvider(id: string) {
  selected.value = selected.value === id ? "" : id;
  if (!selected.value) return;
  await nextTick();
  detail.value?.focus();
}

async function backToProviders() {
  const id = selected.value;
  selected.value = "";
  await nextTick();
  panel.value
    ?.querySelector<HTMLButtonElement>(`[data-agent="${CSS.escape(id)}"]`)
    ?.focus();
}

function outside(e: PointerEvent) {
  const target = e.target as Node;
  if (
    open.value &&
    !panel.value?.contains(target) &&
    !detail.value?.contains(target) &&
    !card.value?.contains(target)
  )
    close();
}

function escape(e: KeyboardEvent) {
  if (open.value && e.key === "Escape") close(true);
}

onMounted(() => {
  void load();
  timer = setInterval(() => void load(), 5 * 60_000);
  document.addEventListener("pointerdown", outside);
  document.addEventListener("keydown", escape);
  window.addEventListener("resize", place);
  window.addEventListener("scroll", scrolled, true);
});

onBeforeUnmount(() => {
  clearInterval(timer);
  document.removeEventListener("pointerdown", outside);
  document.removeEventListener("keydown", escape);
  window.removeEventListener("resize", place);
  window.removeEventListener("scroll", scrolled, true);
});
</script>

<template>
  <div ref="card" class="usage-card">
    <button
      ref="trigger"
      type="button"
      class="uc-trigger"
      :aria-label="summaryLabel"
      :aria-expanded="open"
      :aria-controls="open ? panelId : undefined"
      @click="toggle"
    >
      <span class="uc-label">Used</span>
      <span v-if="rows.length" class="uc-chips">
        <span
          v-for="{ agent, account, highest } in rows"
          :key="agent.id"
          class="uc-chip"
          :class="highest ? tone(highest.w) : ''"
          :data-agent="agent.id"
          :title="
            highest
              ? `${agent.name} ${highest.name} · ${pct(highest.w)}% used`
              : `${agent.name} · ${limitStatus(account)}`
          "
        >
          <component :is="icons[agent.id] ?? CircleGauge" aria-hidden="true" />
          <b v-if="highest">{{ pct(highest.w) }}%</b>
          <b v-else>—</b>
        </span>
      </span>
      <span v-else class="uc-idle">{{
        apiRows.length ? "API usage" : "Usage details"
      }}</span>
    </button>
    <button
      type="button"
      class="uc-icon"
      aria-label="Refresh usage"
      title="Refresh usage"
      :disabled="refreshing"
      @click="refresh"
    >
      <RefreshCw :class="{ spin: refreshing }" aria-hidden="true" />
    </button>
  </div>

  <Teleport to="body">
    <section
      v-if="open"
      v-show="!openedProvider || detailLeft !== null"
      :id="panelId"
      ref="panel"
      class="uc-panel"
      :style="pos"
      tabindex="-1"
      aria-label="Usage"
    >
      <header class="uc-heading">
        <h2>Usage</h2>
        <small v-if="updated">{{ updated }}</small>
        <button
          type="button"
          class="uc-icon"
          aria-label="Refresh usage details"
          title="Refresh usage"
          :disabled="refreshing"
          @click="refresh"
        >
          <RefreshCw :class="{ spin: refreshing }" aria-hidden="true" />
        </button>
      </header>
      <div
        v-if="rows.length"
        class="uc-switch"
        role="group"
        aria-label="Usage density"
      >
        <button
          type="button"
          :aria-pressed="mode === 'compact'"
          @click="mode = 'compact'"
        >
          Compact
        </button>
        <button
          type="button"
          :aria-pressed="mode === 'detailed'"
          @click="mode = 'detailed'"
        >
          Detailed
        </button>
      </div>
      <p v-if="unavailable" class="uc-note" role="status">
        Couldn’t refresh provider limits.
      </p>
      <p v-else-if="!rows.length && !apiRows.length" class="uc-note">
        Connect an account to see its usage.
      </p>

      <div v-for="r in rows" :key="r.agent.id" class="uc-provider">
        <button
          type="button"
          class="uc-row"
          :data-agent="r.agent.id"
          :aria-expanded="selected === r.agent.id"
          @click="showProvider(r.agent.id)"
        >
          <span class="uc-provider-icon"
            ><component
              :is="icons[r.agent.id] ?? CircleGauge"
              aria-hidden="true"
          /></span>
          <span class="uc-provider-name"
            ><strong>{{ r.agent.name }}</strong
            ><small v-if="r.account.plan">{{ r.account.plan }}</small></span
          >
          <span
            v-if="r.highest && mode === 'compact'"
            class="uc-reading"
            :title="r.highest.name"
          >
            <span class="bar"
              ><i
                :class="tone(r.highest.w)"
                :style="{ width: width(r.highest.w) }"
              ></i
            ></span>
            <b>{{ pct(r.highest.w) }}%</b>
          </span>
          <span v-else-if="!r.highest" class="uc-note">{{
            limitStatus(r.account)
          }}</span>
          <ChevronRight class="uc-chevron" aria-hidden="true" />
          <span
            v-if="mode === 'detailed' && r.limits.length"
            class="uc-inline-limits"
          >
            <span v-for="m in r.limits" :key="m.key" class="uc-mini">
              {{ m.group }} {{ m.short }}
              <span class="bar"
                ><i :class="tone(m.w)" :style="{ width: width(m.w) }"></i
              ></span>
              <b>{{ pct(m.w) }}%</b>
            </span>
          </span>
        </button>
      </div>
      <div v-if="apiRows.length" class="uc-api">
        <h3>API usage <small>Last 7 days</small></h3>
        <div
          v-for="r in apiRows"
          :key="r.key"
          class="uc-api-row"
          :data-api-account="r.key"
          :title="r.host"
        >
          <strong>{{ r.account.label }}</strong>
          <span v-if="r.stats"
            >{{ numbers.format(r.stats.tokens) }} tokens ·
            {{ r.stats.runs }} runs</span
          >
          <span v-else>Unavailable</span>
        </div>
      </div>

      <footer class="uc-links">
        <RouterLink to="/overview" @click="close()"
          ><CircleGauge aria-hidden="true" />Usage history</RouterLink
        >
        <RouterLink to="/settings/harnesses" @click="close()"
          ><UserCog aria-hidden="true" />Manage accounts</RouterLink
        >
      </footer>
    </section>
    <section
      v-if="open && openedProvider"
      ref="detail"
      class="uc-panel uc-detail"
      :style="{
        ...pos,
        left: detailLeft === null ? pos.left : `${detailLeft}px`,
      }"
      tabindex="-1"
      :aria-label="`${openedProvider.agent.name} usage details`"
    >
      <header class="uc-heading">
        <button
          type="button"
          class="uc-icon"
          aria-label="Back to providers"
          @click="backToProviders"
        >
          <ArrowLeft aria-hidden="true" />
        </button>
        <h2>{{ openedProvider.agent.name }}</h2>
        <small v-if="updated">{{ updated }}</small>
      </header>
      <div v-for="a in openedProvider.accounts" :key="a.id" class="uc-acc">
        <strong>{{ a.label }}</strong>
        <p v-if="!windows(a).length || a.usage_error" class="uc-note">
          {{ limitStatus(a) }}
        </p>
        <div v-for="m in windows(a)" :key="m.key" class="uc-win">
          <div class="uc-win-label">
            <span>{{ m.name }}</span>
            <small v-if="m.w.resets_at">{{ resetsIn(m.w.resets_at) }}</small>
            <b>{{ pct(m.w) }}%</b>
          </div>
          <div
            class="bar"
            role="progressbar"
            :aria-label="`${openedProvider.agent.name} ${m.name} limit used`"
            aria-valuemin="0"
            aria-valuemax="100"
            :aria-valuenow="pct(m.w)"
          >
            <i :class="tone(m.w)" :style="{ width: width(m.w) }"></i>
          </div>
        </div>
      </div>
      <footer class="uc-links">
        <RouterLink to="/settings/harnesses" @click="close()"
          ><UserCog aria-hidden="true" />Manage accounts</RouterLink
        >
      </footer>
    </section>
  </Teleport>
</template>

<style scoped>
.usage-card {
  display: flex;
  align-items: center;
  gap: 2px;
  min-width: 0;
  padding: 3px 2px 0;
  border-top: 1px solid var(--line);
  color: var(--ink);
}
.uc-trigger,
.uc-icon,
.uc-row,
.uc-switch button {
  border: 0;
  border-radius: var(--radius-md);
  background: none;
  color: inherit;
  cursor: pointer;
}
.uc-trigger {
  display: flex;
  flex: 1;
  min-width: 0;
  align-items: center;
  gap: 4px;
  padding: 4px 3px;
  text-align: left;
  font-size: 11px;
  line-height: 16px;
}
.uc-trigger:hover,
.uc-trigger[aria-expanded="true"],
.uc-icon:hover:not(:disabled),
.uc-row:hover,
.uc-row[aria-expanded="true"] {
  background: var(--surface-2);
}
.uc-label,
.uc-idle,
.uc-heading small,
.uc-provider-name small,
.uc-note,
.uc-win-label small,
.uc-api small,
.uc-api-row span {
  color: var(--muted);
}
.uc-label {
  flex: none;
  padding-right: 6px;
  border-right: 1px solid var(--line);
}
.uc-idle {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.uc-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 3px;
  min-width: 0;
}
.uc-chip {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  color: var(--accent);
  white-space: nowrap;
}
.uc-chip.warn {
  color: var(--warning);
}
.uc-chip.high {
  color: var(--danger);
}
.uc-chip b {
  font-variant-numeric: tabular-nums;
  font-weight: 650;
}
.uc-chip svg {
  width: 12px;
  height: 12px;
}
.uc-icon {
  flex: none;
  width: 26px;
  height: 26px;
  display: grid;
  place-items: center;
  padding: 0;
  color: var(--muted);
}
.uc-icon svg,
.uc-links svg {
  width: 14px;
  height: 14px;
}
.uc-icon .spin {
  animation: usage-spin 0.9s linear infinite;
}
@keyframes usage-spin {
  to {
    transform: rotate(360deg);
  }
}

.uc-panel {
  position: fixed;
  z-index: 60;
  display: grid;
  gap: 6px;
  overflow: auto;
  overscroll-behavior: contain;
  padding: 10px;
  border: 1px solid var(--line);
  border-radius: var(--radius-lg);
  background: var(--surface);
  box-shadow: var(--shadow-pop);
  color: var(--ink);
  font-size: 12px;
}
.uc-panel:focus {
  outline: none;
}
.uc-detail {
  z-index: 61;
}
.uc-heading {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-left: 4px;
}
.uc-heading h2 {
  margin: 0 auto 0 0;
  font: 600 15px/1.4 var(--font-display);
}
.uc-heading small,
.uc-note,
.uc-win-label small {
  font-size: 11px;
}
.uc-note {
  margin: 3px 4px 6px;
}
.uc-switch {
  display: flex;
  gap: 2px;
  justify-self: start;
  padding: 2px;
  background: var(--surface-2);
  border-radius: var(--radius-md);
}
.uc-switch button {
  padding: 4px 9px;
  color: var(--muted);
  font-size: 11px;
}
.uc-switch button[aria-pressed="true"] {
  background: var(--surface);
  color: var(--ink);
  box-shadow: var(--shadow-card);
}
.uc-row {
  display: grid;
  grid-template-columns: 24px minmax(0, 1fr) auto 12px;
  align-items: center;
  gap: 6px 8px;
  width: 100%;
  padding: 6px;
  text-align: left;
}
.uc-provider-icon {
  display: grid;
  place-items: center;
  width: 24px;
  height: 24px;
  border-radius: var(--radius-sm);
  color: var(--accent);
  background: var(--tint);
}
.uc-provider-icon svg {
  width: 15px;
  height: 15px;
}
.uc-provider-name {
  display: flex;
  align-items: baseline;
  gap: 6px;
  min-width: 0;
}
.uc-provider-name strong,
.uc-provider-name small,
.uc-api-row strong {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.uc-chevron {
  width: 12px;
  height: 12px;
  grid-column: 4;
  color: var(--muted);
}
.uc-reading,
.uc-inline-limits,
.uc-mini {
  display: flex;
  align-items: center;
  gap: 6px;
  font-variant-numeric: tabular-nums;
}
.uc-reading b {
  min-width: 3ch;
  text-align: right;
}
.uc-inline-limits {
  grid-column: 2 / -1;
  flex-wrap: wrap;
  gap: 6px 12px;
}
.uc-mini {
  font-size: 11px;
  color: var(--muted);
}
.uc-mini b {
  color: var(--ink);
}

.bar {
  display: block;
  overflow: hidden;
  height: 5px;
  border-radius: var(--radius-full);
  background: var(--chart-3);
}
.uc-reading .bar {
  width: 44px;
}
.uc-mini .bar {
  width: 25px;
}
.bar i {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--chart-1);
}
.bar i.warn {
  background: var(--warning);
}
.bar i.high {
  background: var(--danger);
}
.uc-acc {
  display: grid;
  gap: 7px;
  padding: 9px;
  border-radius: var(--radius-md);
  background: var(--surface-2);
}
.uc-win {
  display: grid;
  gap: 4px;
}
.uc-win-label {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 2px 6px;
}
.uc-win-label b {
  margin-left: auto;
  font-variant-numeric: tabular-nums;
}
.uc-api {
  display: grid;
  gap: 5px;
  padding: 6px 4px;
  border-top: 1px solid var(--line);
}
.uc-api h3 {
  display: flex;
  align-items: baseline;
  gap: 6px;
  margin: 0;
  font-size: 12px;
}
.uc-api-row {
  display: flex;
  justify-content: space-between;
  align-items: baseline;
  gap: 8px;
}
.uc-api-row span {
  flex: none;
  font-size: 11px;
}
.uc-links {
  display: flex;
  flex-wrap: wrap;
  gap: 2px 8px;
  border-top: 1px solid var(--line);
  padding-top: 4px;
}
.uc-links a {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 4px;
  color: var(--accent);
}
@media (prefers-reduced-motion: reduce) {
  .uc-icon .spin {
    animation: none;
  }
}
</style>
