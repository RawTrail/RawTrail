import { describe, expect, it } from "vitest";

import { alertsHref, sessionPath } from "./sessionPath";

describe("sessionPath", () => {
  it("names the host and the session, each escaped as one path segment", () => {
    expect(sessionPath("H1", "5828cd24-efb7")).toBe("/agent-sessions/H1/5828cd24-efb7");
    expect(sessionPath("h/1", "a b?c")).toBe("/agent-sessions/h%2F1/a%20b%3Fc");
  });
});

describe("alertsHref", () => {
  it("scopes the Alerts page to a session's alerts in every status, and to one rule when given", () => {
    expect(alertsHref("H1", "s 1")).toBe("/alerts?host_id=H1&agent_session=s+1&status=");
    expect(alertsHref("H1", "s1", "suspicious_exec")).toBe("/alerts?host_id=H1&agent_session=s1&status=&rule_id=suspicious_exec");
  });
});
