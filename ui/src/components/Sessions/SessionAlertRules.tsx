import { useState } from "react";
import { Link } from "react-router";
import { listAlerts } from "../../api";
import type { AlertRuleCount, Alert } from "../../types";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { severityBadgeVariant } from "../ui/severity";
import { formatRelativeISO } from "../../time";
import { plural } from "../Search/format";
import { alertsHref, sessionPath } from "./sessionPath";

// RULE_ALERTS_SHOWN is how many of a rule's alerts the list reads when the operator opens it, the most recent first. The rest are one
// link away, in the Alerts page filtered to the session and the rule.
const RULE_ALERTS_SHOWN = 50;

interface SessionAlertRulesProps {
  readonly hostId: string;
  readonly sessionId: string;
  // rules are the session's alerts counted by rule on the server, rarest first, so a rule that fired twice beside thousands of
  // another's is at the top.
  readonly rules: readonly AlertRuleCount[];
}

// commandHref opens the session's Timeline on the command that started an alert's process, wherever in the session it is.
function commandHref(hostId: string, sessionId: string, alert: Alert): string {
  return `${sessionPath(hostId, sessionId)}?view=commands&process=${String(alert.process_id)}`;
}

// SessionAlertRules lists a session's alerts by rule (issue #1572): each rule's count, highest severity and the span its alerts cover,
// opening to its latest alerts, each linking to the alert and to the command that raised it.
export function SessionAlertRules({ hostId, sessionId, rules }: SessionAlertRulesProps) {
  return (
    <ul className="session-alert-rules">
      {rules.map((r) => <RuleRow key={r.rule_id} hostId={hostId} sessionId={sessionId} rule={r} />)}
    </ul>
  );
}

type RuleAlerts = { state: "loading" } | { state: "read"; alerts: Alert[] } | { state: "failed" };

function RuleRow({ hostId, sessionId, rule }: { readonly hostId: string; readonly sessionId: string; readonly rule: AlertRuleCount }) {
  const [open, setOpen] = useState(false);
  const [read, setRead] = useState<RuleAlerts | null>(null);
  const toggle = () => {
    const opening = !open;
    setOpen(opening);
    if (!opening || read?.state === "read" || read?.state === "loading") return;
    setRead({ state: "loading" });
    listAlerts({ host_id: hostId, agent_session: sessionId, rule_id: rule.rule_id, limit: RULE_ALERTS_SHOWN })
      .then((alerts) => { setRead({ state: "read", alerts }); })
      .catch(() => { setRead({ state: "failed" }); });
  };
  const showLabel = rule.count === 1 ? "Show it" : "Show them";
  const span = rule.count === 1
    ? formatRelativeISO(rule.last_at)
    : `${formatRelativeISO(rule.first_at)} to ${formatRelativeISO(rule.last_at)}`;
  return (
    <li className="session-alert-rules__rule">
      <div className="session-alert-rules__head">
        <Badge variant={severityBadgeVariant(rule.severity)}>{rule.severity}</Badge>
        <span className="session-alert-rules__title">{rule.title}</span>
        <span className="session-alert-rules__count">{plural(rule.count, "alert", "alerts")}</span>
        <span className="session-alert-rules__span" title={`${rule.first_at} to ${rule.last_at}`}>{span}</span>
        <Button variant="text-link" onClick={toggle} aria-expanded={open}>
          {open ? "Hide" : showLabel}
        </Button>
      </div>
      {open && <RuleAlertList hostId={hostId} sessionId={sessionId} rule={rule} read={read} />}
    </li>
  );
}

function RuleAlertList({ hostId, sessionId, rule, read }: {
  readonly hostId: string; readonly sessionId: string; readonly rule: AlertRuleCount; readonly read: RuleAlerts | null;
}) {
  if (read === null || read.state === "loading") return <p className="session-alert-rules__note">Loading…</p>;
  if (read.state === "failed") return <p className="session-alert-rules__note" role="alert">These alerts could not be read.</p>;
  return (
    <>
      <ul className="session-alert-rules__alerts">
        {read.alerts.map((a) => (
          <li key={a.id}>
            <Link to={`/alerts/${String(a.id)}`} title={a.created_at}>{`Alert ${String(a.id)}, ${formatRelativeISO(a.created_at)}`}</Link>
            <Link to={commandHref(hostId, sessionId, a)}>Command in the Timeline</Link>
            {/* The imported corpus's licence requires the rule's credit wherever a match is shown, as AlertList shows it. */}
            {a.origin && <span className="session-alert-rules__origin">{a.origin}</span>}
          </li>
        ))}
      </ul>
      {rule.count > read.alerts.length && (
        <p className="session-alert-rules__note">
          {`The latest ${read.alerts.length.toLocaleString()} of ${rule.count.toLocaleString()}. `}
          <Link to={alertsHref(hostId, sessionId, rule.rule_id)}>See more in Alerts</Link>
        </p>
      )}
    </>
  );
}
