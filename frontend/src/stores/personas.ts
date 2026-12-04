import { defineStore } from "pinia";
import { api } from "../types/api";
import type {
  Harness,
  Persona,
  PersonaDraft,
  Template,
} from "../types/workspace";

export const unwrap = <T>(res: unknown, key: string): T[] =>
  Array.isArray(res)
    ? (res as T[])
    : (((res as Record<string, T[] | null> | null)?.[key] ?? []) as T[]);

const norm = (p: Persona): Persona => ({
  ...p,
  mcp_allow: p.mcp_allow ?? [],
  skills: p.skills ?? [],
  status: p.status ?? "ready",
});
const byRank = (a: Persona, b: Persona) => a.greeting_rank - b.greeting_rank;

export const usePersonas = defineStore("personas", {
  state: () => ({
    personas: [] as Persona[],
    templates: [] as Template[],
    harnesses: [] as Harness[],
    pending: {} as Record<string, boolean>,
    loaded: false,
    failed: false,
    harnessError: "",
  }),
  getters: {
    byId: (s) => (id?: string) => s.personas.find((p) => p.id === id),
    needsOnboarding: (s) => s.loaded && !s.failed && s.personas.length === 0,
  },
  actions: {
    async load() {
      try {
        const res = await api.get<unknown>("/api/v1/personas");
        this.personas = unwrap<Persona>(res, "personas").map(norm).sort(byRank);
        this.failed = false;
      } catch {
        this.failed = true;
      } finally {
        this.loaded = true;
      }
    },
    async loadTemplates() {
      if (this.templates.length) return;
      try {
        this.templates = unwrap<Template>(
          await api.get<unknown>("/api/v1/personas/templates"),
          "templates",
        );
      } catch {
        this.templates = [];
      }
    },
    async loadHarnesses() {
      try {
        this.harnesses = unwrap<Harness>(
          await api.get<unknown>("/api/v1/harnesses"),
          "harnesses",
        ).map((h) => ({ ...h, used_by: h.used_by ?? [] }));
        this.harnessError = "";
      } catch (e) {
        this.harnesses = [];
        this.harnessError = e instanceof Error ? e.message : String(e);
      }
    },
    async create(draft: PersonaDraft) {
      const res = await api.post<{ persona: Persona } | Persona>(
        "/api/v1/personas",
        draft,
      );
      const p = norm("persona" in res ? res.persona : res);
      this.personas = [...this.personas, p].sort(byRank);
      return p;
    },
    async update(
      id: string,
      patch: Partial<PersonaDraft> & { greeting_rank?: number },
    ) {
      this.pending[id] = true;
      try {
        const res = await api.patch<{ persona: Persona } | Persona>(
          `/api/v1/personas/${encodeURIComponent(id)}`,
          patch,
        );
        const p = norm("persona" in res ? res.persona : res);
        this.personas = this.personas.map((x) => (x.id === id ? p : x));
        return p;
      } finally {
        this.pending[id] = false;
      }
    },
    async remove(id: string) {
      await api.del(`/api/v1/personas/${encodeURIComponent(id)}`);
      this.personas = this.personas.filter((p) => p.id !== id);
    },
  },
});
