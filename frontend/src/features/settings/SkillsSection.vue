<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import AppDialog from "../../components/ui/AppDialog.vue";
import Button from "../../components/ui/Button.vue";
import { useSession } from "../../stores/session";
import { useSkills } from "../../stores/skills";
import { ApiError, api } from "../../types/api";
import type { Skill, SkillSource } from "../../types/workspace";

const skills = useSkills(),
  session = useSession(),
  route = useRoute(),
  router = useRouter();
const error = ref(""),
  addError = ref(""),
  busy = ref(false);
const market = ref(""),
  git = ref(""),
  folder = ref("");
const marketInput = ref<HTMLInputElement>();
const pending = ref<{
  title: string;
  skills: Pick<Skill, "name" | "description">[];
  run: () => Promise<unknown>;
} | null>(null);
const canWrite = computed(() => session.canWrite);
const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

async function act(fn: () => Promise<unknown>, field = error) {
  busy.value = true;
  error.value = "";
  addError.value = "";
  try {
    await fn();
  } catch (e) {
    field.value = message(e);
  } finally {
    busy.value = false;
  }
}
const trusted = (kind: string) => kind === "folder" || kind === "builtin";
function askInstall(title: string, list: Skill[], run: () => Promise<unknown>) {
  pending.value = { title, skills: list, run };
}
async function confirm() {
  const p = pending.value;
  pending.value = null;
  if (p) await act(p.run);
}
const lastSync = (s: SkillSource) =>
  s.last_synced_at ? new Date(s.last_synced_at).toLocaleString() : "never";
const sourceOf = (k: Skill) =>
  skills.sources.find((s) => s.id === k.source_id)?.name ?? k.source_kind;

function installSkill(k: Skill) {
  if (trusted(k.source_kind)) return act(() => skills.install([k.id]));
  askInstall(k.name, [k], () => skills.install([k.id]));
}
function uninstall(k: Skill) {
  if (
    k.used_by.length &&
    !window.confirm(`Used by ${k.used_by.join(", ")}. They lose this skill.`)
  )
    return;
  void act(() => skills.uninstall(k.id));
}
const pluginsOf = (s: SkillSource) => {
  const meta = skills.pluginsBySource[s.id] ?? [];
  const names = [
    ...new Set([
      ...meta.map((p) => p.name),
      ...skills.skills
        .filter((k) => k.source_id === s.id && k.plugin)
        .map((k) => k.plugin),
    ]),
  ];
  return names.map((name) => {
    const own = skills.skills.filter(
      (k) => k.source_id === s.id && k.plugin === name,
    );
    return {
      name,
      description: meta.find((p) => p.name === name)?.description ?? "",
      skills: own,
      installed: own.length > 0 && own.every((k) => k.installed),
    };
  });
};
function installPlugin(
  s: SkillSource,
  plugin: ReturnType<typeof pluginsOf>[number],
) {
  askInstall(plugin.name, plugin.skills, () =>
    skills.installPlugin(s.id, plugin.name),
  );
}

async function addSource(
  kind: "marketplace" | "git" | "folder" | "claude_code",
  ref: string,
) {
  await act(async () => {
    const dup = skills.sources.find(
      (s) => s.kind === kind && (kind === "claude_code" || s.ref === ref),
    );
    const res = dup
      ? await skills.sync(dup.id)
      : await skills.addSource(kind, ref);
    const fresh = res.skills.filter((k) => !k.installed);
    if (kind === "marketplace" || !fresh.length) return;
    const run = () => skills.install(fresh.map((k) => k.id));
    if (kind === "folder") await run();
    else askInstall(res.source.name || kind, fresh, run);
  }, addError);
}
async function addMarketplace() {
  const ref = market.value.trim();
  if (!ref) return;
  await addSource("marketplace", ref);
  if (!addError.value) market.value = "";
}
async function addGit() {
  const ref = git.value.trim();
  if (!ref) return;
  await addSource("git", ref);
  if (!addError.value) git.value = "";
}
async function importFolder() {
  const ref = folder.value.trim();
  if (!ref) return;
  await addSource("folder", ref);
  if (!addError.value) folder.value = "";
}
async function browse() {
  addError.value = "";
  try {
    const res = await api.post<{ path?: string; cancelled?: boolean }>(
      "/api/v1/local/pick-folder",
    );
    if (!res.cancelled && res.path) folder.value = res.path;
  } catch (e) {
    addError.value =
      e instanceof ApiError && e.status === 501
        ? "This install cannot open a folder picker. Paste the path instead."
        : message(e);
  }
}
function removeSource(s: SkillSource) {
  if (window.confirm(`Remove "${s.name}" and its skills?`))
    void act(() => skills.removeSource(s.id));
}

function fromQuery() {
  const add = route.query.add;
  if (add === "marketplace") marketInput.value?.focus();
  else if (add === "claude_code" && canWrite.value)
    void addSource("claude_code", "");
  if (add) void router.replace({ query: {} });
}
watch(() => route.query.add, fromQuery);
onMounted(async () => {
  await act(() => skills.load());
  fromQuery();
});
</script>
<template>
  <p v-if="error || skills.loadError" class="notice" role="alert">
    {{ error || skills.loadError }}
  </p>
  <p v-if="skills.skipped.length" class="lg-hint" data-test="skills-skipped">
    Skipped: {{ skills.skipped.join("; ") }}
  </p>
  <div v-if="skills.unavailable" class="lg-set-group">
    <h2>Skills</h2>
    <p class="lg-hint" data-test="skills-unavailable">
      The skills catalog is not available on this server yet.
    </p>
  </div>
  <template v-else>
    <div class="lg-set-group">
      <h2>Installed skills</h2>
      <p class="lg-hint">
        Skills are instructions an agent reads before it uses them. Pick which
        skills an agent has in its Advanced settings.
      </p>
      <div class="lg-set-list">
        <div v-for="k in skills.installed" :key="k.id" class="lg-set-row">
          <div class="txt">
            <b>{{ k.name }}</b>
            <span>{{ k.description }}</span>
            <span
              >{{ sourceOf(k)
              }}<template v-if="k.orphaned"> · dropped by its source</template>
              · used by {{ k.used_by.join(", ") || "no agent" }}</span
            >
          </div>
          <Button
            v-if="canWrite"
            small
            :disabled="busy"
            :aria-label="`Uninstall ${k.name}`"
            @click="uninstall(k)"
            >Uninstall</Button
          >
        </div>
        <div v-if="!skills.installed.length" class="lg-set-row">
          <div class="txt"><span>No skills installed.</span></div>
        </div>
      </div>
    </div>

    <div v-if="skills.available.length" class="lg-set-group">
      <h2>Available</h2>
      <div class="lg-set-list">
        <div v-for="k in skills.available" :key="k.id" class="lg-set-row">
          <div class="txt">
            <b>{{ k.name }}</b>
            <span>{{ k.description }}</span>
            <span
              >{{ sourceOf(k)
              }}<template v-if="k.plugin"> · {{ k.plugin }}</template></span
            >
          </div>
          <Button
            v-if="canWrite"
            small
            :disabled="busy"
            :aria-label="`Install ${k.name}`"
            @click="installSkill(k)"
            >Install</Button
          >
        </div>
      </div>
    </div>

    <div class="lg-set-group">
      <h2>Sources</h2>
      <div class="lg-set-list">
        <template v-for="s in skills.sources" :key="s.id">
          <div class="lg-set-row" :data-source="s.id">
            <div class="txt">
              <b>{{ s.name }}</b>
              <span
                >{{ s.kind
                }}<template v-if="s.ref"> · {{ s.ref }}</template></span
              >
              <span>Last sync: {{ lastSync(s) }}</span>
              <span v-if="s.last_error" class="form-error">{{
                s.last_error
              }}</span>
            </div>
            <template v-if="canWrite && s.kind !== 'builtin'">
              <Button
                small
                :disabled="busy"
                :aria-label="`Sync ${s.name}`"
                @click="act(() => skills.sync(s.id))"
                >Sync</Button
              >
              <Button
                small
                :disabled="busy"
                :aria-label="`Remove ${s.name}`"
                @click="removeSource(s)"
                >Remove</Button
              >
            </template>
          </div>
          <div
            v-for="p in s.kind === 'marketplace' ? pluginsOf(s) : []"
            :key="p.name"
            class="lg-set-row"
            :data-plugin="p.name"
          >
            <div class="txt">
              <b>{{ p.name }}</b>
              <span v-if="p.description">{{ p.description }}</span>
              <span>Skills: {{ p.skills.map((k) => k.name).join(", ") }}</span>
            </div>
            <span v-if="p.installed" class="lg-hint">Installed</span>
            <Button
              v-else-if="canWrite"
              small
              variant="primary"
              :disabled="busy"
              :aria-label="`Install plugin ${p.name}`"
              @click="installPlugin(s, p)"
              >Install plugin</Button
            >
          </div>
        </template>
        <div v-if="!skills.sources.length" class="lg-set-row">
          <div class="txt"><span>No sources yet.</span></div>
        </div>
      </div>
    </div>

    <div v-if="canWrite" class="lg-set-group">
      <h2>Add skills</h2>
      <p v-if="addError" class="form-error" role="alert" data-test="add-error">
        {{ addError }}
      </p>
      <div class="lg-set-list">
        <form class="lg-set-row" @submit.prevent="addMarketplace">
          <div class="txt">
            <b>Add a marketplace</b>
            <span
              >A repository with a plugin marketplace, as owner/repo or a git
              URL.</span
            >
            <input
              ref="marketInput"
              v-model="market"
              class="lg-field"
              aria-label="Marketplace owner/repo or git URL"
              placeholder="owner/repo"
            />
          </div>
          <Button small type="submit" :disabled="busy || !market.trim()"
            >Add</Button
          >
        </form>
        <form class="lg-set-row" @submit.prevent="importFolder">
          <div class="txt">
            <b>Import from a folder</b>
            <span>A folder with one skill, or a skills folder of skills.</span>
            <input
              v-model="folder"
              class="lg-field"
              aria-label="Folder path"
              placeholder="/path/to/skills"
            />
          </div>
          <Button small type="button" :disabled="busy" @click="browse"
            >Browse</Button
          >
          <Button small type="submit" :disabled="busy || !folder.trim()"
            >Import</Button
          >
        </form>
        <form class="lg-set-row" @submit.prevent="addGit">
          <div class="txt">
            <b>Import from a git repository</b>
            <input
              v-model="git"
              class="lg-field"
              aria-label="Git repository owner/repo or URL"
              placeholder="owner/repo or https://…"
            />
          </div>
          <Button small type="submit" :disabled="busy || !git.trim()"
            >Import</Button
          >
        </form>
        <div class="lg-set-row">
          <div class="txt">
            <b>Import from Claude Code</b>
            <span
              >Skills and plugins already on this machine, in ~/.claude.</span
            >
          </div>
          <Button small :disabled="busy" @click="addSource('claude_code', '')"
            >Import</Button
          >
        </div>
      </div>
    </div>
  </template>

  <AppDialog
    :open="!!pending"
    :title="`Install ${pending?.title ?? ''}`"
    subtitle="Skills are instructions your agents will follow. Install only what you trust."
    @close="pending = null"
  >
    <div class="lg-set-list" data-test="install-skills">
      <div v-for="k in pending?.skills" :key="k.name" class="lg-set-row">
        <div class="txt">
          <b>{{ k.name }}</b><span>{{ k.description }}</span>
        </div>
      </div>
    </div>
    <template #footer>
      <Button small type="button" @click="pending = null">Cancel</Button>
      <Button
        small
        variant="primary"
        type="button"
        data-test="confirm-install"
        @click="confirm"
        >Install</Button
      >
    </template>
  </AppDialog>
</template>
