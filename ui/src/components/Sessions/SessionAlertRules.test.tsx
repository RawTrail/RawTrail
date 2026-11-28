import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, fireEvent, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";

import { SessionAlertRules } from "./SessionAlertRules";
import * as api from "../../api";
import type { Alert, AlertRuleCount } from "../../types";

const SESSION = "c1e9bc85-6b63-4a1b-bdca-972149fd9e24";

function rule(over: Partial<AlertRuleCount>): AlertRuleCount {
  return {
    rule_id: "suspicious_exec", title: "Suspicious exec", count: 1772, severity: "high",
    first_at: "2026-11-16T10:00:00Z", last_at: "2026-11-20T14:00:00Z", ...over,
  };
}

function alert(id: number, processId: number): Alert {
  return {
    id, host_id: "H1", rule_id: "agent_credential_read", source: "detection", severity: "critical",
    title: "AI agent read a credential file", description: "d", process_id: processId, status: "open",
    created_at: "2026-11-16T10:00:00Z", updated_at: "2026-11-16T10:00:00Z",
  };
}

function renderRules(rules: AlertRuleCount[]) {
  return render(<MemoryRouter><SessionAlertRules hostId="H1" sessionId={SESSION} rules={rules} /></MemoryRouter>);
}

afterEach(() => { vi.restoreAllMocks(); });

describe("SessionAlertRules", () => {
  // spec:web-ui/the-summary-lists-a-session-s-alerts-by-rule/a-session-s-alerts-are-listed-by-rule
  it("lists each rule with its count and highest severity in the order the server gave, the rare one first", () => {
    renderRules([
      rule({ rule_id: "agent_credential_read", title: "AI agent read a credential file", count: 2, severity: "critical" }),
      rule({}),
    ]);
    const rows = screen.getAllByRole("listitem");
    expect(rows).toHaveLength(2);
    expect(within(rows[0]).getByText("AI agent read a credential file")).toBeVisible();
    expect(within(rows[0]).getByText("2 alerts")).toBeVisible();
    expect(within(rows[0]).getByText("critical")).toHaveClass("badge--critical");
    expect(within(rows[1]).getByText("Suspicious exec")).toBeVisible();
    expect(within(rows[1]).getByText(`${(1772).toLocaleString()} alerts`)).toBeVisible();
  });

  // spec:web-ui/the-summary-lists-a-session-s-alerts-by-rule/an-alert-opens-the-command-that-raised-it
  it("opens a rule to its latest alerts, each linking to the alert and to the command that raised it", async () => {
    const spy = vi.spyOn(api, "listAlerts").mockResolvedValue([{ ...alert(901, 77), origin: "SigmaHQ, by remotephone" }, alert(902, 78)]);
    renderRules([rule({ rule_id: "agent_credential_read", title: "AI agent read a credential file", count: 2 })]);
    fireEvent.click(screen.getByRole("button", { name: "Show them" }));
    expect(spy).toHaveBeenCalledWith({ host_id: "H1", agent_session: SESSION, rule_id: "agent_credential_read", limit: 50 });
    const first = await screen.findByRole("link", { name: /^Alert 901/ });
    expect(first).toBeVisible();
    expect(first).toHaveAttribute("href", "/alerts/901");
    const commands = screen.getAllByRole("link", { name: "Command in the Timeline" });
    expect(commands[0]).toHaveAttribute("href", `/agent-sessions/H1/${SESSION}?view=commands&process=77`);
    expect(commands[1]).toHaveAttribute("href", `/agent-sessions/H1/${SESSION}?view=commands&process=78`);
    // The imported corpus's licence requires the rule's credit wherever a match is shown.
    expect(screen.getByText("SigmaHQ, by remotephone")).toBeVisible();
    expect(screen.queryByText(/^The latest/)).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Hide" }));
    expect(screen.queryByRole("link", { name: /^Alert 901/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show them" }));
    expect(await screen.findByRole("link", { name: /^Alert 901/ })).toBeVisible();
    expect(spy).toHaveBeenCalledTimes(1);
  });

  it("links a rule with more alerts than it reads to more of them in the Alerts page, and says when they cannot be read", async () => {
    vi.spyOn(api, "listAlerts").mockResolvedValueOnce([alert(1, 1)]).mockRejectedValueOnce(new Error("boom"));
    renderRules([rule({}), rule({ rule_id: "other", title: "Other", count: 3 })]);
    const [busy, other] = screen.getAllByRole("button", { name: "Show them" });
    fireEvent.click(busy);
    expect(await screen.findByText(`The latest 1 of ${(1772).toLocaleString()}.`, { exact: false })).toBeVisible();
    expect(screen.getByRole("link", { name: "See more in Alerts" })).toHaveAttribute(
      "href", `/alerts?host_id=H1&agent_session=${SESSION}&status=&rule_id=suspicious_exec`);
    fireEvent.click(other);
    expect(await screen.findByRole("alert")).toHaveTextContent("These alerts could not be read.");
  });
});
