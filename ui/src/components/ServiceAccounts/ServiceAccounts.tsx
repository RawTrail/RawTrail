import { useCallback, useEffect, useRef, useState } from "react";
import {
  listServiceAccounts, createServiceAccount, ReauthRequiredError, rotateServiceAccount, revokeServiceAccount, type ServiceAccount,
} from "../../api";
import { useReauthDraft } from "../../hooks/useReauthDraft";
import { useReauthRetry } from "../../hooks/useReauthRetry";
import { ReauthModal } from "../ReauthModal";
import { ReauthDraftNotice } from "../ReauthDraftNotice";
import { PageHeader } from "../ui/PageHeader";
import { Card } from "../ui/Card";
import { Button } from "../ui/Button";
import { Input, Select } from "../ui/Input";
import { Badge, type BadgeVariant } from "../ui/Badge";
import { CopyButton } from "../ui/CopyButton";
import "./ServiceAccounts.scss";
import { BINDABLE_ROLES, roleLabel } from "../../roles";

// Bindable roles match the server allowlist. admin is permitted (full control, including managing other service accounts); super_admin
// is never bindable to a non-human credential.
const ROLES = BINDABLE_ROLES;

// MAX_EXPIRY_DAYS mirrors the server cap; the form validates against it before submitting.
const MAX_EXPIRY_DAYS = 365;

function statusVariant(status: string): BadgeVariant {
  switch (status) {
    case "active":
      return "success";
    case "revoked":
      return "critical";
    default:
      return "neutral"; // expired
  }
}

function roleVariant(role: string): BadgeVariant {
  switch (role) {
    case "senior_analyst":
      return "info";
    case "auditor":
      return "success";
    default:
      return "neutral";
  }
}


function formatDate(s?: string): string {
  if (!s) return "Never";
  const d = new Date(s);
  return Number.isNaN(d.getTime()) ? s : d.toLocaleDateString();
}

// EXPIRING_SOON_DAYS is how far ahead an active account is flagged, matching the lead time GitHub and GitLab give for a token.
const EXPIRING_SOON_DAYS = 14;
const MS_PER_HOUR = 3_600_000;
const HOURS_PER_DAY = 24;
const MS_PER_DAY = HOURS_PER_DAY * MS_PER_HOUR;

function plural(n: number, unit: string): string {
  return `${String(n)} ${unit}${n === 1 ? "" : "s"}`;
}

// describeExpiry is the time left until an expiry, in the largest whole unit: "in 12 days", "in 5 hours", or "expired".
function describeExpiry(expiresAt: string): string {
  const ms = new Date(expiresAt).getTime() - Date.now();
  if (Number.isNaN(ms)) return "";
  if (ms <= 0) return "expired";
  if (ms >= MS_PER_DAY) return `in ${plural(Math.floor(ms / MS_PER_DAY), "day")}`;
  if (ms >= MS_PER_HOUR) return `in ${plural(Math.floor(ms / MS_PER_HOUR), "hour")}`;
  return "in under an hour";
}

// expiresSoon flags an account that still works but will stop within EXPIRING_SOON_DAYS. A revoked or expired one is not "soon": it
// has already stopped, and its status badge says so.
function expiresSoon(sa: ServiceAccount): boolean {
  const ms = new Date(sa.expires_at).getTime() - Date.now();
  return sa.status === "active" && ms > 0 && ms <= EXPIRING_SOON_DAYS * MS_PER_DAY;
}

// CreateUnsaved is the new service account form's unsaved work, kept across an identity provider sign-in (issue #1575). It holds
// no secret: the secret is issued only once the account is created.
interface CreateUnsaved {
  readonly name: string;
  readonly role: string;
  readonly expiresInDays: string;
}

// parseCreateUnsaved takes back saved form work only when it is this form's shape and names a role the form offers.
function parseCreateUnsaved(raw: unknown): CreateUnsaved | undefined {
  if (typeof raw !== "object" || raw === null) return undefined;
  const { name, role, expiresInDays } = raw as Record<string, unknown>;
  if (typeof name !== "string" || typeof role !== "string" || typeof expiresInDays !== "string") return undefined;
  if (!ROLES.some((r) => r.value === role)) return undefined;
  return { name, role, expiresInDays };
}

// NOT_SAVED is what a change says when the operator cancels the fresh sign-in it needed.
const NOT_SAVED = "Not saved: confirm your identity to make this change.";

// IssuedSecret is the one-time credential shown after a create or rotate; it is never retrievable again. expiresAt is shown with it,
// because storing the secret is when an operator sets the reminder to rotate it.
interface IssuedSecret {
  name: string;
  clientID: string;
  secret: string;
  expiresAt: string;
}

export function ServiceAccounts() {
  const [accounts, setAccounts] = useState<ServiceAccount[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  const [showCreate, setShowCreate] = useState(false);
  const [name, setName] = useState("");
  const [role, setRole] = useState<string>(ROLES[0].value);
  const [expiresInDays, setExpiresInDays] = useState("");
  const [creating, setCreating] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);

  const [issued, setIssued] = useState<IssuedSecret | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [busyID, setBusyID] = useState<number | null>(null);
  const [confirmRevokeID, setConfirmRevokeID] = useState<number | null>(null);

  // Creating, rotating and revoking need a fresh sign-in (issue #1575): each goes through the reauth prompt, and is run again once the
  // operator confirms their identity in place. An identity provider sign-in leaves the page, so the new account form keeps its work.
  const { call: runWithReauth, modal: reauthModal } = useReauthRetry(useCallback((change: () => Promise<unknown>) => change(), []));
  // withReauth runs one change through the prompt and hands back what that change resolves to: the hook runs exactly the change it is
  // given, so its result is the change's.
  const withReauth = useCallback(<T,>(change: () => Promise<T>) => runWithReauth(change) as Promise<T>, [runWithReauth]);
  const createUnsaved: CreateUnsaved | null =
    showCreate && (name !== "" || role !== ROLES[0].value || expiresInDays !== "") ? { name, role, expiresInDays } : null;
  const { restored, consume } = useReauthDraft<CreateUnsaved>("service-account-create", createUnsaved, parseCreateUnsaved);
  const restoredOnMount = useRef(restored);
  const [createRestored, setCreateRestored] = useState(false);
  useEffect(() => {
    const kept = restoredOnMount.current;
    if (kept === undefined) return;
    // Applied once, after mount, so a render React replays does not fill the form twice.
    restoredOnMount.current = undefined;
    setShowCreate(true);
    setName(kept.name);
    setRole(kept.role);
    setExpiresInDays(kept.expiresInDays);
    setCreateRestored(true);
    consume();
  }, [consume]);

  function reload(): void {
    listServiceAccounts()
      // Clear any prior error on success so the page recovers after a transient failure (the render gates on error === null).
      .then((rows) => {
        setAccounts(rows);
        setError(null);
      })
      .catch((err: unknown) => {
        setError(err instanceof Error ? err.message : "Failed to load service accounts");
      });
  }

  useEffect(() => {
    let cancelled = false;
    listServiceAccounts()
      .then((rows) => {
        if (!cancelled) {
          setAccounts(rows);
          setError(null);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(err instanceof Error ? err.message : "Failed to load service accounts");
      });
    return () => {
      cancelled = true;
    };
  }, []);

  async function handleCreate() {
    const trimmed = name.trim();
    if (trimmed === "") {
      setFormError("Name is required.");
      return;
    }
    // Validate the optional expiry up front: a non-integer, out-of-range, or junk value must be a clear error, not silently dropped
    // (which would create an account with the default expiry instead of the operator's intent).
    let days: number | undefined;
    if (expiresInDays.trim() !== "") {
      const n = Number(expiresInDays);
      if (!Number.isInteger(n) || n < 1 || n > MAX_EXPIRY_DAYS) {
        setFormError(`Expires in days must be a whole number from 1 to ${String(MAX_EXPIRY_DAYS)}.`);
        return;
      }
      days = n;
    }
    setCreating(true);
    setFormError(null);
    try {
      const created = await withReauth(() => createServiceAccount({
        name: trimmed,
        role,
        ...(days === undefined ? {} : { expires_in_days: days }),
      }));
      setIssued({ name: created.name, clientID: created.client_id, secret: created.secret, expiresAt: created.expires_at });
      setName("");
      setExpiresInDays("");
      setRole(ROLES[0].value);
      setShowCreate(false);
      setCreateRestored(false);
      reload();
    } catch (err: unknown) {
      if (err instanceof ReauthRequiredError) setFormError(NOT_SAVED);
      else setFormError(err instanceof Error ? err.message : "Failed to create service account.");
    } finally {
      setCreating(false);
    }
  }

  async function handleRotate(sa: ServiceAccount) {
    setBusyID(sa.id);
    setActionError(null);
    try {
      const rotated = await withReauth(() => rotateServiceAccount(sa.id));
      setIssued({ name: sa.name, clientID: sa.client_id, secret: rotated.secret, expiresAt: rotated.expires_at });
      reload();
    } catch (err: unknown) {
      if (err instanceof ReauthRequiredError) setActionError(NOT_SAVED);
      else setActionError(err instanceof Error ? err.message : "Failed to rotate secret.");
    } finally {
      setBusyID(null);
    }
  }

  async function handleRevoke(sa: ServiceAccount) {
    setBusyID(sa.id);
    setActionError(null);
    try {
      await withReauth(() => revokeServiceAccount(sa.id));
      setConfirmRevokeID(null);
      reload();
    } catch (err: unknown) {
      if (err instanceof ReauthRequiredError) setActionError(NOT_SAVED);
      else setActionError(err instanceof Error ? err.message : "Failed to revoke service account.");
    } finally {
      setBusyID(null);
    }
  }

  return (
    <div className="service-accounts">
      <PageHeader
        title="Service accounts"
        subtitle="Non-human identities (CI, integrations, scripts) that authenticate to the API with a client credential and carry a role."
        actions={
          <Button
            type="button"
            variant="primary"
            onClick={() => {
              setShowCreate((v) => !v);
            }}
          >
            Create service account
          </Button>
        }
      />

      {issued !== null && (
        <Card padding="large" className="service-accounts__secret" role="status">
          <h2 className="service-accounts__secret-title">Save this secret now</h2>
          <p className="service-accounts__help">
            This is the only time the secret for <strong>{issued.name}</strong> is shown. Store it in your secret manager; it cannot be
            retrieved again.
          </p>
          <p className="service-accounts__help">
            This credential expires on <strong>{formatDate(issued.expiresAt)}</strong> ({describeExpiry(issued.expiresAt)}). Rotate it
            before then.
          </p>
          <div className="field">
            <span className="field__label">Client ID</span>
            <div className="service-accounts__credential">
              <input className="field__input service-accounts__mono" type="text" readOnly aria-label="Client ID" value={issued.clientID} />
              <CopyButton value={issued.clientID} label="Copy client ID" />
            </div>
          </div>
          <div className="field service-accounts__credential-gap">
            <span className="field__label">Client secret</span>
            <div className="service-accounts__credential">
              <input
                className="field__input service-accounts__mono"
                type="text"
                readOnly
                aria-label="Client secret"
                value={issued.secret}
              />
              <CopyButton value={issued.secret} label="Copy client secret" />
            </div>
          </div>
          <div className="service-accounts__footer">
            <Button
              type="button"
              variant="primary"
              size="small"
              onClick={() => {
                setIssued(null);
              }}
            >
              Done
            </Button>
          </div>
        </Card>
      )}

      {showCreate && (
        <Card padding="large">
          <h2 className="service-accounts__card-title">New service account</h2>
          {createRestored && <ReauthDraftNotice />}
          <div className="service-accounts__form">
            <Input
              id="sa-name"
              label="Name"
              type="text"
              placeholder="ci-pipeline"
              maxLength={255}
              value={name}
              onChange={(e) => {
                setName(e.target.value);
              }}
            />
            <Select
              id="sa-role"
              label="Role"
              value={role}
              onChange={(e) => {
                setRole(e.target.value);
              }}
              inline={false}
            >
              {ROLES.map((r) => (
                <option key={r.value} value={r.value}>
                  {r.label}
                </option>
              ))}
            </Select>
            <Input
              id="sa-expires"
              label="Expires in (days)"
              type="number"
              min={1}
              max={365}
              placeholder="90"
              value={expiresInDays}
              onChange={(e) => {
                setExpiresInDays(e.target.value);
              }}
            />
          </div>
          <p className="service-accounts__help">
            Defaults to 90 days, capped at 365. Admin grants full control (including managing service accounts); super admin is not allowed.
          </p>
          {formError !== null && (
            <div className="service-accounts__error" role="alert">
              {formError}
            </div>
          )}
          <div className="service-accounts__footer">
            <Button
              type="button"
              variant="primary"
              isLoading={creating}
              onClick={() => {
                void handleCreate();
              }}
            >
              Create
            </Button>
            <Button
              type="button"
              variant="inverse"
              disabled={creating}
              onClick={() => {
                setShowCreate(false);
                setCreateRestored(false);
                setFormError(null);
              }}
            >
              Cancel
            </Button>
          </div>
        </Card>
      )}

      <ReauthModal {...reauthModal} />
      {actionError !== null && (
        <div className="service-accounts__error" role="alert">
          {actionError}
        </div>
      )}

      <Card padding="large">
        {error !== null && <div className="service-accounts__status service-accounts__status--error">Error: {error}</div>}
        {error === null && accounts === null && <div className="service-accounts__status">Loading...</div>}
        {error === null && accounts !== null && accounts.length === 0 && (
          <div className="service-accounts__status">No service accounts yet.</div>
        )}
        {error === null && accounts !== null && accounts.length > 0 && (
          <table className="service-accounts__table">
            <thead>
              <tr>
                <th>Name</th>
                <th>Role</th>
                <th>Status</th>
                <th>Created</th>
                <th>Expires</th>
                <th>Last used</th>
                <th aria-label="Actions" />
              </tr>
            </thead>
            <tbody>
              {accounts.map((sa) => (
                <tr key={sa.id}>
                  <td>
                    <div className="service-accounts__name">{sa.name}</div>
                    <div className="service-accounts__mono service-accounts__client-id">{sa.client_id}</div>
                  </td>
                  <td>
                    <Badge variant={roleVariant(sa.role)}>{roleLabel(sa.role)}</Badge>
                  </td>
                  <td>
                    <Badge variant={statusVariant(sa.status)}>{sa.status}</Badge>
                  </td>
                  <td>{formatDate(sa.created_at)}</td>
                  <td>
                    <div>{formatDate(sa.expires_at)}</div>
                    <div className="service-accounts__client-id">{describeExpiry(sa.expires_at)}</div>
                    {expiresSoon(sa) && <Badge variant="medium">expires soon</Badge>}
                  </td>
                  <td>{formatDate(sa.last_used_at)}</td>
                  <td className="service-accounts__row-actions">
                    {sa.status !== "revoked" && confirmRevokeID !== sa.id && (
                      <>
                        {/* Only an active account: the server refuses a revoked or expired one, whose secret could never mint. */}
                        {sa.status === "active" && (
                          <Button
                            type="button"
                            variant="inverse"
                            size="small"
                            isLoading={busyID === sa.id}
                            onClick={() => {
                              void handleRotate(sa);
                            }}
                          >
                            Rotate
                          </Button>
                        )}
                        <Button
                          type="button"
                          variant="alert"
                          size="small"
                          disabled={busyID === sa.id}
                          onClick={() => {
                            setConfirmRevokeID(sa.id);
                            setActionError(null);
                          }}
                        >
                          Revoke
                        </Button>
                      </>
                    )}
                    {confirmRevokeID === sa.id && (
                      <>
                        <span className="service-accounts__confirm">Revoke {sa.name}?</span>
                        <Button
                          type="button"
                          variant="alert"
                          size="small"
                          isLoading={busyID === sa.id}
                          onClick={() => {
                            void handleRevoke(sa);
                          }}
                        >
                          Confirm
                        </Button>
                        <Button
                          type="button"
                          variant="inverse"
                          size="small"
                          onClick={() => {
                            setConfirmRevokeID(null);
                          }}
                        >
                          Cancel
                        </Button>
                      </>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </Card>
    </div>
  );
}
