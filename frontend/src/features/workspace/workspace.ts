import type { Chat, ChatStep } from "../../stores/chats";
import type {
  HarnessId,
  Persona,
  PermissionLevel,
  RouteReason,
} from "../../types/workspace";

export const GENERAL_SPACE = "general";

export const threadPath = (c: Pick<Chat, "id" | "project_id">) =>
  `/spaces/${encodeURIComponent(c.project_id || GENERAL_SPACE)}/threads/${encodeURIComponent(c.id)}`;

export const permissionLabel: Record<PermissionLevel, string> = {
  full: "Full access",
  edits: "Accept edits",
  ask: "Ask first",
};

export const toggleName = (list: string[] | undefined, name: string) =>
  (list ?? []).includes(name)
    ? (list ?? []).filter((n) => n !== name)
    : [...(list ?? []), name];

const REASON: Record<RouteReason, string> = {
  picked: "you picked",
  thread: "continuing this thread",
  "greeting order": "first in your greeting order",
  "only agent": "your only agent",
};
export const routeChipText = (name: string, reason?: RouteReason) =>
  reason ? `${name} · ${REASON[reason] ?? reason}` : name;

export function pickerLabel(personas: Persona[], pickedId: string) {
  const picked = personas.find((p) => p.id === pickedId);
  if (picked) return picked.name;
  return personas.length > 1 ? "Auto" : (personas[0]?.name ?? "No agent");
}

export const personaColor = (color: string) =>
  color === "brand" || !color ? "var(--emerald-300)" : `var(--${color})`;

export const initial = (name: string) => name.trim().charAt(0).toUpperCase();

type Kind = "command" | "edit" | "read" | "other";
export function stepKind(s: Pick<ChatStep, "name" | "class">): Kind {
  const c = s.class ?? "";
  if (c === "shell" || c === "shell_readonly") return "command";
  if (c === "write" || c === "outside_write" || c === "memory_write")
    return "edit";
  if (c === "read" || c === "outside_read") return "read";
  const first = s.name.trim().split(/\s+/)[0].toLowerCase();
  if (/^(bash|shell|run|exec|terminal|command)/.test(first)) return "command";
  if (/^(edit|write|multiedit|patch|apply|create|replace|update)/.test(first))
    return "edit";
  if (/^(read|view|grep|glob|search|find|list|fetch)/.test(first))
    return "read";
  return "other";
}

const VERB: Record<Kind, string> = {
  command: "shell",
  edit: "edit",
  read: "read",
  other: "",
};
// Harness titles like "File README.md" repeat the target; show verb + target like the prototype.
export function stepLabel(s: ChatStep) {
  const kind = stepKind(s);
  const first = s.name.trim().split(/\s+/)[0].toLowerCase();
  const verb =
    kind === "read" && /^(grep|glob|search|find)/.test(first)
      ? "search"
      : VERB[kind];
  if (!verb) {
    const arg = s.target && !s.name.includes(s.target) ? s.target : "";
    return { verb: s.name, arg };
  }
  return {
    verb,
    arg:
      s.target ||
      s.name.replace(/^(file|read|view|edit|write|bash|shell|run)\s+/i, ""),
  };
}

export const harnessName: Record<HarnessId, string> = {
  claude: "Claude Code",
  codex: "Codex",
  opencode: "OpenCode",
  antigravity: "Antigravity",
};

// runsOn names the harness, or the pinned API-key account and its harness.
export function runsOn(
  p: Pick<Persona, "harness" | "account">,
  harnesses: { id: string; accounts?: { id: string; label: string }[] }[],
) {
  const name = harnessName[p.harness] ?? p.harness;
  const acct = p.account
    ? harnesses
        .find((h) => h.id === p.harness)
        ?.accounts?.find((a) => a.id === p.account)
    : undefined;
  return acct ? `${acct.label} via ${name}` : name;
}

export const modelLabel = (id: string) => id.split("/").pop() ?? id;

const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"}`;

export function workSummary(steps: ChatStep[]) {
  const count = (kind: Kind) => {
    const hit = steps.filter((s) => stepKind(s) === kind);
    const targets = new Set(hit.map((s) => s.target).filter(Boolean));
    return kind === "command" || !targets.size ? hit.length : targets.size;
  };
  const parts = [
    count("read") && `read ${plural(count("read"), "file")}`,
    count("command") && `ran ${plural(count("command"), "command")}`,
    count("edit") && `edited ${plural(count("edit"), "file")}`,
    count("other") && `used ${plural(count("other"), "other tool")}`,
  ].filter(Boolean) as string[];
  if (!parts.length) return "";
  const text = parts.join(", ");
  return text[0].toUpperCase() + text.slice(1);
}

export function soulSummary(soul: string) {
  const lines = soul.split("\n").map((l) => l.trim());
  const at = lines.findIndex((l) => /^#*\s*goal/i.test(l));
  const line = lines.slice(at + 1).find((l) => l && !l.startsWith("#"));
  return (line ?? lines.find((l) => l && !l.startsWith("#")) ?? "").slice(
    0,
    140,
  );
}

const PR = /https:\/\/github\.com\/[\w.-]+\/[\w.-]+\/pull\/\d+/;
export const pullRequestLink = (text: string) => PR.exec(text)?.[0] ?? "";
