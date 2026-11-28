import { useCallback, useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { listAlerts, ReauthRequiredError, updateAlertStatus } from "../api";
import type { Alert } from "../types";
import { useReauthRetry } from "../hooks/useReauthRetry";
import { ReauthModal } from "./ReauthModal";
import { Table, EmptyState } from "./ui/Table";
import { Badge } from "./ui/Badge";
import { severityBadgeVariant } from "./ui/severity";
import { Button } from "./ui/Button";
import { Select } from "./ui/Input";
import { PageHeader } from "./ui/PageHeader";
import { Can } from "../permissions";
import { PermissionAction } from "../permissions-core";
import { useHostNames } from "./useHostNames";
import { shortSessionId } from "./Sessions/sessionPath";
import "./AlertList.scss";

const STATUS_OPTIONS = ["", "open", "acknowledged", "resolved"];
const SEVERITY_OPTIONS = ["", "low", "medium", "high", "critical"];
// SOURCE_OPTIONS pairs the wire value with the operator-facing label.
// "" is the All bucket. The wire values mirror api.AlertSource* constants on
// the server (server/detection/api/types.go); adding a new source means
// adding both ends and a SOURCE_LABELS entry below.
const SOURCE_OPTIONS: ReadonlyArray<{ value: string; label: string }> = [
  { value: "", label: "All" },
  { value: "detection", label: "Detection" },
  { value: "application_control", label: "App control" },
];
// SOURCE_LABELS is a Map (not Record<string,string>) so eslint-plugin-
// security's detect-object-injection rule doesn't fire on the dynamic
// key lookup inside formatSource. The other components in this tree
// (BreakGlassLogin, Login, etc.) follow the same convention.
const SOURCE_LABELS: Map<string, string> = new Map(
  SOURCE_OPTIONS.filter((o) => o.value !== "").map((o) => [o.value, o.label]),
);

function formatSource(source: string): string {
  return SOURCE_LABELS.get(source) ?? source;
}

// SCOPED_LIMIT is how many alerts a list scoped by a link reads, newest first: enough to reach past a busy session's commonest rule
// to its rare ones, and the list says when it stops there.
const SCOPED_LIMIT = 1000;

// scopeText says what a scoped list holds: the alerts of one rule, of one session, on one host, as far as the link narrowed it.
function scopeText(host: string, session: string, rule: string): string {
  const parts = [rule && `raised by ${rule}`, session && `in session ${shortSessionId(session)}`, host && `on ${host}`].filter(Boolean);
  return `Showing alerts ${parts.join(" ")}.`;
}

export function AlertList() {
  // A link may scope the list to one host, one AI agent session on it, and one rule, as a session's alerts by rule do (issue #1572).
  // The scope comes from the URL alone, so the link is the filter; Show every alert drops it.
  const [searchParams] = useSearchParams();
  const hostScope = searchParams.get("host_id") ?? "";
  const sessionScope = searchParams.get("agent_session") ?? "";
  const ruleScope = searchParams.get("rule_id") ?? "";
  const [alerts, setAlerts] = useState<Alert[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  // Default to showing only open alerts, matching the landing-page default on every
  // mature EDR (Defender, CrowdStrike, Elastic, etc). Resolved/acknowledged alerts are
  // one click away via the Status dropdown but don't clutter the default view.
  // A link that names a status (empty for every status) opens on it, and the operator's pick from the dropdown holds until the link's
  // status changes, so following another link while the page is open applies its status.
  const linkedStatus = searchParams.get("status") ?? "open";
  const [statusChoice, setStatusChoice] = useState<{ linked: string; value: string } | null>(null);
  const statusFilter = statusChoice?.linked === linkedStatus ? statusChoice.value : linkedStatus;
  const setStatusFilter = (value: string) => { setStatusChoice({ linked: linkedStatus, value }); };
  const scoped = hostScope !== "" || sessionScope !== "" || ruleScope !== "";
  // A scoped list reads up to SCOPED_LIMIT alerts, the newest first; the page says so when that many came back.
  const [severityFilter, setSeverityFilter] = useState("");
  const [sourceFilter, setSourceFilter] = useState("");
  // Resolve host_id -> enrollment hostname so the Host column reads like the host list and search: analysts recognize a hostname, not a
  // hardware UUID. Best-effort (issue #582 pattern); a host with no known hostname falls back to the raw id.
  const hostNames = useHostNames();

  useEffect(() => {
    let cancelled = false;
    setLoading(true); // eslint-disable-line react-hooks/set-state-in-effect -- data fetch pattern
    setError(null);
    listAlerts({
      status: statusFilter || undefined,
      severity: severityFilter || undefined,
      source: sourceFilter || undefined,
      host_id: hostScope || undefined,
      agent_session: sessionScope || undefined,
      rule_id: ruleScope || undefined,
      limit: scoped ? SCOPED_LIMIT : undefined,
    })
      .then((result) => {
        if (!cancelled) setAlerts(result);
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(err instanceof Error ? err.message : "Unknown error");
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => { cancelled = true; };
  }, [statusFilter, severityFilter, sourceFilter, hostScope, sessionScope, ruleScope, scoped]);

  const applyStatus = (prev: Alert[], alertId: number, newStatus: string): Alert[] => {
    // If the current filter no longer matches, remove the row instead of just patching it.
    if (statusFilter && newStatus !== statusFilter) {
      return prev.filter((a) => a.id !== alertId);
    }
    return prev.map((a) => (a.id === alertId ? { ...a, status: newStatus } : a));
  };

  // alert.resolve on a critical-severity alert is reauth-gated;
  // the chokepoint denies stale sessions with 403 +
  // reauth_required. Wrap the mutation through useReauthRetry so the
  // operator gets an inline reauth prompt (modal) and the original
  // call retries on success. Other status transitions (acknowledge,
  // reopen, resolve on lower severities) pass through the same
  // wrapper unchanged: useReauthRetry is a no-op until the chokepoint
  // throws ReauthRequiredError.
  const updateStatus = useCallback(
    async (alertId: number, newStatus: string) => updateAlertStatus(alertId, newStatus),
    [],
  );
  const { call: callUpdateStatus, modal: reauthModal } = useReauthRetry(updateStatus);

  const handleStatusChange = (alertId: number, newStatus: string) => {
    callUpdateStatus(alertId, newStatus)
      .then(() => { setAlerts((prev) => applyStatus(prev, alertId, newStatus)); })
      .catch((err: unknown) => {
        // Operator cancelled reauth, so there is no real failure to report. The
        // hook rethrows the original gate-deny so onError fires; we
        // silence it because the action genuinely never ran and the
        // UI's pre-click state is the right resting place.
        if (err instanceof ReauthRequiredError) return;
        setError(err instanceof Error ? err.message : "Failed to update status");
      });
  };

  const filters = (
    <div className="alert-filters">
      <Select
        id="status-filter"
        label="Status:"
        value={statusFilter}
        onChange={(e) => { setStatusFilter(e.target.value); }}
      >
        {STATUS_OPTIONS.map((s) => (
          <option key={s} value={s}>{s || "All"}</option>
        ))}
      </Select>
      <Select
        id="severity-filter"
        label="Severity:"
        value={severityFilter}
        onChange={(e) => { setSeverityFilter(e.target.value); }}
      >
        {SEVERITY_OPTIONS.map((s) => (
          <option key={s} value={s}>{s || "All"}</option>
        ))}
      </Select>
      <Select
        id="source-filter"
        label="Source:"
        value={sourceFilter}
        onChange={(e) => { setSourceFilter(e.target.value); }}
      >
        {SOURCE_OPTIONS.map((o) => (
          <option key={o.value} value={o.value}>{o.label}</option>
        ))}
      </Select>
    </div>
  );

  return (
    <>
      <PageHeader actions={filters} />
      {(hostScope || sessionScope || ruleScope) && (
        <p className="alert-list__scope">
          {scopeText(hostNames.get(hostScope) ?? hostScope, sessionScope, ruleScope)}
          {" "}
          <Link to="/alerts">Show every alert</Link>
        </p>
      )}
      {scoped && !loading && alerts.length >= SCOPED_LIMIT && (
        <p className="alert-list__scope">{`The latest ${SCOPED_LIMIT.toLocaleString()} are listed; older ones are not.`}</p>
      )}
      {loading && <EmptyState>Loading alerts...</EmptyState>}
      {error && !loading && <EmptyState>Error: {error}</EmptyState>}
      {!loading && !error && alerts.length === 0 && (
        <EmptyState>No alerts found.</EmptyState>
      )}
      {!loading && !error && alerts.length > 0 && (
        <Table>
          <thead>
            <tr>
              <th>Severity</th>
              <th>Source</th>
              <th>Title</th>
              <th>Host</th>
              <th>Time</th>
              <th>Status</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            {alerts.map((a) => (
              <tr key={a.id}>
                <td>
                  <Badge variant={severityBadgeVariant(a.severity)}>
                    {a.severity}
                  </Badge>
                </td>
                <td className="alert-source">{formatSource(a.source)}</td>
                <td>
                  {/* Title is the primary alert pivot: it opens the host's
                      process tree pinned to the moment the alert fired, with
                      the alert breadcrumb visible. The "what does this rule
                      do" link to /ui/rules/<id> lives inside that breadcrumb,
                      not here, so an analyst clicks the title once to land
                      on the alert's investigation surface and gets the doc
                      jump as a sibling control. */}
                  <Link
                    className="link-button"
                    to={`/alerts/${encodeURIComponent(String(a.id))}`}
                    title="Open this alert's process tree at the alert time"
                  >
                    {a.title}
                  </Link>
                  {/* Rule attribution sits under the title rather than in a column of its own: the table already has a
                      "Source" column meaning the SUBSYSTEM that raised the alert, and a second column of that name meaning
                      the rule's author would be unreadable. Rendered as plain visible text, not a tooltip, because the
                      imported corpus's licence requires the credit be shown wherever a match is displayed and a credit that
                      appears only on hover is not shown.

                      Guarded because an alert raised before the column existed carries no origin (migration 00012); those
                      are all rules this project wrote. Showing nothing is right for them, and inventing "RawTrail" would
                      assert something this row does not actually record. */}
                  {a.origin && <div className="alert-list__origin">{a.origin}</div>}
                </td>
                <td>
                  {/* Host links to the host's full process tree without
                      pinning to any particular alert. Distinct destination
                      from the title above: title = "this alert", host =
                      "the whole host". The cell shows the enrollment hostname
                      (resolved via useHostNames), matching the host list and
                      search; the raw hardware id stays in the tooltip so it is
                      still discoverable. Unknown hostname falls back to the id. */}
                  <Link
                    className="link-button"
                    to={`/hosts/${encodeURIComponent(a.host_id)}`}
                    title={`Open the full process tree for this host (${a.host_id})`}
                  >
                    {hostNames.get(a.host_id) ?? a.host_id}
                  </Link>
                </td>
                <td>{formatTime(a.created_at)}</td>
                <td>
                  <span className={`status-text status-text--${a.status}`}>
                    {a.status}
                  </span>
                </td>
                <td>
                  <div className="alert-actions">
                    {a.status === "open" && (
                      <Can action={PermissionAction.AlertAcknowledge}>
                        <Button
                          size="small"
                          variant="inverse"
                          onClick={() => { handleStatusChange(a.id, "acknowledged"); }}
                        >
                          Acknowledge
                        </Button>
                      </Can>
                    )}
                    {a.status !== "resolved" && (
                      <Can action={PermissionAction.AlertResolve}>
                        <Button
                          size="small"
                          variant="inverse"
                          onClick={() => { handleStatusChange(a.id, "resolved"); }}
                        >
                          Resolve
                        </Button>
                      </Can>
                    )}
                    {a.status === "resolved" && (
                      <Can action={PermissionAction.AlertReopen}>
                        <Button
                          size="small"
                          variant="inverse"
                          onClick={() => { handleStatusChange(a.id, "open"); }}
                        >
                          Reopen
                        </Button>
                      </Can>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}
      <ReauthModal {...reauthModal} />
    </>
  );
}

function formatTime(iso: string): string {
  return new Date(iso).toLocaleString();
}
