// What an AI agent session's messages used (issue #1427), as the session header says it: the models, the tokens, and the permission
// modes the agent ran in.

import type { AgentUsageTotals } from "../../types";

// MODE_LABELS names the permission modes Claude Code records. A mode it adds later reads as recorded.
const MODE_LABELS: ReadonlyMap<string, string> = new Map([
  ["acceptEdits", "Accept edits"],
  ["auto", "Auto"],
  ["bypassPermissions", "Bypass permissions"],
  ["default", "Default"],
  ["dontAsk", "Don't ask"],
  ["manual", "Manual"],
  ["plan", "Plan"],
]);

const THOUSAND = 1000;
const MILLION = 1_000_000;
const MINUTE_NS = 60e9;
const SECOND_NS = 1e9;
const MINUTES_PER_HOUR = 60;

// BYPASS_MODE is the mode in which the agent runs tools without asking, the one an operator looks for first.
export const BYPASS_MODE = "bypassPermissions";

export interface ModeLine {
  mode: string;
  label: string;
  messages: number;
  spanNs: number;
}

export interface UsageLine {
  models: string[];
  // total is the session's own work: its input tokens, the tokens it wrote to the prompt cache, and its output tokens, thinking
  // included. cacheRead is apart (issue #1578): each message re-reads the whole cached context so far, so counted in, cache reads were
  // 99% of a long session's total and made it read as wrong.
  total: number;
  input: number;
  cacheWrite: number;
  output: number;
  cacheRead: number;
  // startNs is when the session's transcript records its first message, which can be long before its first process was seen: the
  // agent reads a transcript from its start, while processes are recorded only from the agent's install.
  startNs: number;
  modes: ModeLine[];
}

// usageLine sums a session's usage for its header, or null when the session recorded no message's usage.
export function usageLine(usage: AgentUsageTotals | undefined): UsageLine | null {
  if (!usage || usage.models.length === 0) return null;
  let input = 0;
  let cacheWrite = 0;
  let cacheRead = 0;
  let output = 0;
  for (const m of usage.models) {
    input += m.input_tokens;
    cacheWrite += m.cache_creation_input_tokens;
    cacheRead += m.cache_read_input_tokens;
    output += m.output_tokens;
  }
  return {
    models: usage.models.map((m) => m.model),
    total: input + cacheWrite + output,
    input,
    cacheWrite,
    output,
    cacheRead,
    startNs: Math.min(...usage.modes.map((m) => m.first_ns)),
    modes: usage.modes.map((m) => ({
      mode: m.mode,
      label: m.mode === "" ? "Mode not recorded" : (MODE_LABELS.get(m.mode) ?? m.mode),
      messages: m.messages,
      spanNs: m.last_ns - m.first_ns,
    })),
  };
}

// formatTokens writes a token count the way a person reads one: 950, 12.3k, 4.1M.
export function formatTokens(n: number): string {
  if (n < THOUSAND) return String(n);
  if (n < MILLION) return `${trim(n / THOUSAND)}k`;
  return `${trim(n / MILLION)}M`;
}

function trim(n: number): string {
  return n >= 100 ? String(Math.round(n)) : n.toFixed(1).replace(/\.0$/, "");
}

// formatSpan writes how long a mode was seen for: under a minute, minutes, or hours and minutes.
export function formatSpan(spanNs: number): string {
  const minutes = Math.round(spanNs / MINUTE_NS);
  if (minutes < 1) return "under a minute";
  if (minutes < MINUTES_PER_HOUR) return `${String(minutes)} min`;
  const hours = Math.floor(minutes / MINUTES_PER_HOUR);
  const rest = minutes % MINUTES_PER_HOUR;
  return rest === 0 ? `${String(hours)} h` : `${String(hours)} h ${String(rest)} min`;
}

// shortSpan is a span as the share card says it, where a phrase does not fit: seconds under a minute, at least one, and formatSpan's
// minutes and hours from a minute on.
export function shortSpan(spanNs: number): string {
  if (spanNs >= MINUTE_NS) return formatSpan(spanNs);
  return `${String(Math.max(1, Math.floor(spanNs / SECOND_NS)))}s`;
}
