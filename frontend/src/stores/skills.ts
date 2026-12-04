import { defineStore } from "pinia";
import { ApiError, api } from "../types/api";
import type {
  Skill,
  SkillPlugin,
  SkillSource,
  SkillSourceKind,
} from "../types/workspace";
import { unwrap } from "./personas";

const enc = encodeURIComponent;
const missing = (r: PromiseSettledResult<unknown>) =>
  r.status === "rejected" &&
  r.reason instanceof ApiError &&
  r.reason.status === 404;

export const useSkills = defineStore("skills", {
  state: () => ({
    skills: [] as Skill[],
    sources: [] as SkillSource[],
    loaded: false,
    unavailable: false,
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
      if (sk.status === "fulfilled")
        this.skills = unwrap<Skill>(sk.value, "skills").map((k) => ({
          ...k,
          used_by: k.used_by ?? [],
        }));
      if (so.status === "fulfilled")
        this.sources = unwrap<SkillSource>(so.value, "sources");
      this.loaded = true;
      if (sk.status === "rejected" && !this.unavailable) throw sk.reason;
    },
    async addSource(kind: SkillSourceKind, ref: string) {
      const res = await api.post<{
        source: SkillSource;
        plugins?: SkillPlugin[];
      }>("/api/v1/skill-sources", { kind, ref });
      await this.load();
      const src = this.sources.find((x) => x.id === res.source.id);
      if (src && res.plugins) src.plugins = res.plugins;
      return {
        source: res.source,
        skills: this.skills.filter((k) => k.source_id === res.source.id),
      };
    },
    async install(ids: string[]) {
      for (const id of ids) await api.post(`/api/v1/skills/${enc(id)}/install`);
      await this.load();
    },
    async uninstall(id: string) {
      await api.post(`/api/v1/skills/${enc(id)}/uninstall`);
      await this.load();
    },
    async installPlugin(sourceId: string, plugin: string) {
      await api.post(
        `/api/v1/skill-sources/${enc(sourceId)}/plugins/${enc(plugin)}/install`,
      );
      await this.load();
    },
    async sync(id: string) {
      await api.post(`/api/v1/skill-sources/${enc(id)}/sync`);
      await this.load();
    },
    async removeSource(id: string) {
      await api.del(`/api/v1/skill-sources/${enc(id)}`);
      await this.load();
    },
  },
});
