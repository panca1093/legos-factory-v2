export type PermissionLevel = "full" | "edits" | "ask";
export type PersonaStatus = "working" | "waiting" | "ready";
export type HarnessId = "claude" | "codex" | "opencode" | "antigravity";

export interface Persona {
  id: string;
  name: string;
  color: string;
  soul: string;
  template: string;
  harness: HarnessId;
  model: string;
  account?: string;
  permission: PermissionLevel;
  mcp_allow: string[];
  skills: string[];
  greeting_rank: number;
  status: PersonaStatus;
  created_at?: string;
  updated_at?: string;
}

export type PersonaDraft = Pick<
  Persona,
  "name" | "color" | "soul" | "model" | "permission"
> & { harness: HarnessId | "" } & Partial<
    Pick<Persona, "template" | "mcp_allow" | "skills" | "account">
  >;

export type SkillSourceKind =
  "builtin" | "folder" | "git" | "marketplace" | "claude_code";

export interface Skill {
  id: string;
  revision?: string;
  name: string;
  description: string;
  source_id: string;
  source_kind: SkillSourceKind;
  plugin: string;
  installed: boolean;
  orphaned: boolean;
  used_by: string[];
}

export interface SkillPlugin {
  name: string;
  description: string;
  skills: string[];
  skipped?: string[];
}

export interface SkillSource {
  id: string;
  kind: SkillSourceKind;
  ref: string;
  name: string;
  last_synced_at: string | null;
  last_error: string;
  skill_count: number;
  installed_count: number;
}

export interface SkillSourceResult {
  source: SkillSource;
  skills: Skill[];
  plugins?: SkillPlugin[];
  skipped?: string[];
}

export interface Template {
  id: string;
  name: string;
  color: string;
  blurb: string;
  soul: string;
  permission: PermissionLevel;
}

export interface Harness {
  id: HarnessId;
  name: string;
  cli: string;
  login_cmd?: string;
  installed: boolean;
  signed_in: boolean;
  state: "signed_in" | "signed_out" | "missing";
  models_known: boolean;
  used_by: string[];
  accounts?: { id: string; label: string; host: string }[];
}

export type DeliveryState =
  | "queued"
  | "running"
  | "held"
  | "done"
  | "failed"
  | "interrupted"
  | "cancelled";

export interface Delivery {
  id: string;
  message_id: string;
  thread_id: string;
  kind?: string;
  lane: string;
  to_id: string;
  origin: string;
  trust: "trusted" | "untrusted";
  hop: number;
  parent_id: string;
  state: DeliveryState;
  acted: boolean;
  tainted: boolean;
  taint_sources: string[];
  attempt: number;
  error: string;
  created_at: string;
  updated_at: string;
}

export interface Approval {
  id: string;
  delivery_id: string;
  thread_id: string;
  persona_id: string;
  action: string;
  server: string;
  tool: string;
  input?: string;
  class: string;
  reason: string;
  taint_sources: string[];
  state: "pending" | "approved" | "denied" | "expired";
  decided_at?: string;
  created_at?: string;
}

export type RouteReason = "picked" | "thread" | "greeting order" | "only agent";
export interface ChatRoute {
  persona_id: string;
  reason: RouteReason;
}
