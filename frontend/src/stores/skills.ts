import { defineStore } from "pinia";
import { ApiError, api } from "../types/api";
import type {
  Skill,
  SkillPlugin,
  SkillSource,
  SkillSourceKind,
  SkillSourceResult,
} from "../types/workspace";
import { unwrap } from "./personas";

const enc = encodeURIComponent;
type SkillRevision = Pick<Skill, "id" | "revision">;
const missing = (r: PromiseSettledResult<unknown>) =>
  r.status === "rejected" &&
  r.reason instanceof ApiError &&
  (r.reason.status === 404 || r.reason.status === 503);
const reason = (r: PromiseSettledResult<unknown>) =>
  r.status === "rejected" && !missing(r)
    ? r.reason instanceof Error
      ? r.reason.message
      : String(r.reason)
    : "";

export const useSkills = defineStore("skills", {
  state: () => ({
    skills: [] as Skill[],
    sources: [] as SkillSource[],
    pluginsBySource: {} as Record<string, SkillPlugin[]>,
    skipped: [] as string[],
    loaded: false,
    unavailable: false,
    loadError: "",
  }),
  getters: {
    installed: (s) => s.skills.filter((k) => k.installed),
    available: (s) => s.skills.filter((k) => !k.installed),
  },
  actions: {
    async load() {
      const [sk, so] = await Promise.allSettled([
        api.get<unknown>("/api/v1/skills"),
        api.get<unknown>("/api/v1/skill-sources"),
      ]);
      this.unavailable = missing(sk) || missing(so);
      this.loadError = reason(sk) || reason(so);
      if (sk.status === "fulfilled")
        this.skills = unwrap<Skill>(sk.value, "skills").map((k) => ({
          ...k,
          used_by: k.used_by ?? [],
        }));
      if (so.status === "fulfilled")
        this.sources = unwrap<SkillSource>(so.value, "sources");
      this.loaded = true;
    },
    absorb(res: SkillSourceResult) {
      if (res.plugins) this.pluginsBySource[res.source.id] = res.plugins;
      this.skipped = [
        ...(res.skipped ?? []),
        ...(res.plugins ?? []).flatMap((p) =>
          (p.skipped ?? []).map((x) => `${p.name}: ${x}`),
        ),
      ];
      return res;
    },
    async addSource(kind: SkillSourceKind, ref: string) {
      try {
        return this.absorb(
          await api.post<SkillSourceResult>("/api/v1/skill-sources", {
            kind,
            ref,
          }),
        );
      } finally {
        await this.load();
      }
    },
    async install(skills: SkillRevision[]) {
      try {
        for (const { id, revision } of skills)
          await api.post(`/api/v1/skills/${enc(id)}/install`, { revision });
      } finally {
        await this.load();
      }
    },
    async uninstall(id: string) {
      try {
        await api.post(`/api/v1/skills/${enc(id)}/uninstall`);
      } finally {
        await this.load();
      }
    },
    async installPlugin(sourceId: string, plugin: string, skills: SkillRevision[]) {
      try {
        const revisions = skills.every((skill) => skill.revision)
          ? Object.fromEntries(skills.map(({ id, revision }) => [id, revision]))
          : undefined;
        return this.absorb(
          await api.post<SkillSourceResult>(
            `/api/v1/skill-sources/${enc(sourceId)}/plugins/${enc(plugin)}/install`,
            { revisions },
          ),
        );
      } finally {
        await this.load();
      }
    },
    async sync(id: string) {
      try {
        return this.absorb(
          await api.post<SkillSourceResult>(
            `/api/v1/skill-sources/${enc(id)}/sync`,
          ),
        );
      } finally {
        await this.load();
      }
    },
    async removeSource(id: string) {
      try {
        await api.del(`/api/v1/skill-sources/${enc(id)}`);
        delete this.pluginsBySource[id];
      } finally {
        await this.load();
      }
    },
  },
});
