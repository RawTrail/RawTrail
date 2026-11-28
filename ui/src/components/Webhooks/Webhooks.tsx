import { useCallback, useEffect, useRef, useState } from "react";
import {
  ReauthRequiredError,
  listWebhooks,
  createWebhook,
  updateWebhook,
  deleteWebhook,
  listWebhookDeliveries,
  testWebhook,
  type WebhookDestination,
  type WebhookDestinationInput,
  type WebhookDelivery,
} from "../../api";
import { PageHeader } from "../ui/PageHeader";
import { Card } from "../ui/Card";
import { Button } from "../ui/Button";
import { Input, Select } from "../ui/Input";
import { Badge } from "../ui/Badge";
import { useReauthDraft } from "../../hooks/useReauthDraft";
import { useReauthRetry } from "../../hooks/useReauthRetry";
import { ReauthModal } from "../ReauthModal";
import { ReauthDraftNotice } from "../ReauthDraftNotice";
import "./Webhooks.scss";

const EVENT_CREATED = "alert.created";
const EVENT_STATUS_CHANGED = "alert.status_changed";
// A host health episode opening: this product's own sensor has a fault that needs a person, such as a capture provider its automatic
// repair could not restore. Not an alert, so it has its own subscription rather than riding "Alert created" (issue #778).
const EVENT_HEALTH_EPISODE_OPENED = "host.health_episode_opened";
const SEVERITIES = ["low", "medium", "high", "critical"];

// FormState mirrors the operator-editable fields. The signing secret is write-only: empty unless the operator is setting or rotating
// it. editingId is null for the add form and the destination id when editing an existing one.
interface FormState {
  editingId: number | null;
  name: string;
  url: string;
  onCreated: boolean;
  onStatusChanged: boolean;
  onHealthEpisodeOpened: boolean;
  minSeverity: string;
  enabled: boolean;
  secret: string;
}

function emptyForm(): FormState {
  return {
    editingId: null,
    name: "",
    url: "",
    onCreated: true,
    onStatusChanged: false,
    onHealthEpisodeOpened: false,
    minSeverity: "low",
    enabled: true,
    secret: "",
  };
}

function toForm(d: WebhookDestination): FormState {
  return {
    editingId: d.id,
    name: d.name,
    url: d.url,
    onCreated: d.event_types.includes(EVENT_CREATED),
    onStatusChanged: d.event_types.includes(EVENT_STATUS_CHANGED),
    onHealthEpisodeOpened: d.event_types.includes(EVENT_HEALTH_EPISODE_OPENED),
    minSeverity: d.min_severity,
    enabled: d.enabled,
    secret: "",
  };
}

// WebhookUnsaved is the form's unsaved work, kept across an identity provider sign-in (issue #1575): every field but the signing
// secret, which never goes into browser storage, and whether one was being entered.
interface WebhookUnsaved {
  readonly form: Omit<FormState, "secret">;
  readonly secretEntered: boolean;
}

// withoutSecret is a form as it may be stored, and compared: the secret is write-only and never kept.
function withoutSecret(f: FormState): Omit<FormState, "secret"> {
  return {
    editingId: f.editingId, name: f.name, url: f.url, onCreated: f.onCreated, onStatusChanged: f.onStatusChanged,
    onHealthEpisodeOpened: f.onHealthEpisodeOpened, minSeverity: f.minSeverity, enabled: f.enabled,
  };
}

// parseWebhookUnsaved takes back saved work only when it is this form's shape.
function parseWebhookUnsaved(raw: unknown): WebhookUnsaved | undefined {
  if (typeof raw !== "object" || raw === null) return undefined;
  const { form, secretEntered } = raw as Record<string, unknown>;
  if (typeof secretEntered !== "boolean" || typeof form !== "object" || form === null) return undefined;
  const f = form as Record<string, unknown>;
  const ok = (f.editingId === null || typeof f.editingId === "number") && typeof f.name === "string" && typeof f.url === "string" &&
    typeof f.onCreated === "boolean" && typeof f.onStatusChanged === "boolean" && typeof f.onHealthEpisodeOpened === "boolean" &&
    typeof f.minSeverity === "string" && SEVERITIES.includes(f.minSeverity) && typeof f.enabled === "boolean";
  return ok ? { form: form as Omit<FormState, "secret">, secretEntered } : undefined;
}

function isHTTPSURL(raw: string): boolean {
  try {
    const u = new URL(raw.trim());
    return u.protocol === "https:" && u.host !== "";
  } catch {
    return false;
  }
}

export function Webhooks() {
  const [destinations, setDestinations] = useState<WebhookDestination[] | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [form, setForm] = useState<FormState>(emptyForm());
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  const [deliveries, setDeliveries] = useState<{ id: number; rows: WebhookDelivery[] } | null>(null);
  const [testResult, setTestResult] = useState<{ id: number; ok: boolean; message: string } | null>(null);

  // Adding, editing and deleting a destination need a fresh sign-in (issue #1575): a webhook decides where alerts go. Each goes
  // through the reauth prompt and is run again once the operator confirms their identity in place; an identity provider sign-in
  // leaves the page, so the form is kept across it, all but the signing secret.
  const { call: runWithReauth, modal: reauthModal } = useReauthRetry(useCallback((change: () => Promise<unknown>) => change(), []));
  const unsaved: WebhookUnsaved | null =
    JSON.stringify(withoutSecret(form)) !== JSON.stringify(withoutSecret(emptyForm())) || form.secret.trim() !== ""
      ? { form: withoutSecret(form), secretEntered: form.secret.trim() !== "" }
      : null;
  const { restored, consume } = useReauthDraft<WebhookUnsaved>("webhook-form", unsaved, parseWebhookUnsaved);
  const restoredOnMount = useRef(restored);
  const [draftRestored, setDraftRestored] = useState<{ secretEntered: boolean } | null>(null);
  useEffect(() => {
    const kept = restoredOnMount.current;
    if (kept === undefined) return;
    // Applied once, after mount, so a render React replays does not fill the form twice.
    restoredOnMount.current = undefined;
    setForm({ ...kept.form, secret: "" });
    setDraftRestored({ secretEntered: kept.secretEntered });
    consume();
  }, [consume]);

  // refresh reloads the list and handles its own error, so a reload failure after a successful create/update/delete surfaces as a
  // load error rather than being caught by the caller's try/catch and misreported as a save/delete failure (Copilot, Qodo).
  async function refresh() {
    try {
      setDestinations(await listWebhooks());
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to reload webhooks");
    }
  }

  useEffect(() => {
    let cancelled = false;
    listWebhooks()
      .then((d) => {
        if (!cancelled) setDestinations(d);
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(err instanceof Error ? err.message : "Failed to load webhooks");
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  function update<K extends keyof FormState>(key: K, value: FormState[K]) {
    setForm((prev) => ({ ...prev, [key]: value }));
    setSaved(false);
  }

  function validate(f: FormState): string | null {
    if (f.name.trim() === "") return "Name is required.";
    if (!isHTTPSURL(f.url)) return "URL must be a valid https URL.";
    // Every subscribable event counts. Listing them one by one here is how a health-only destination came to be unsaveable: the
    // checkbox reached the payload but not this check, so the form refused a subscription the API accepts.
    if (!f.onCreated && !f.onStatusChanged && !f.onHealthEpisodeOpened) return "Select at least one event type.";
    if (f.editingId === null && f.secret.trim() === "") return "A signing secret is required.";
    return null;
  }

  async function handleSave() {
    // A secret rotation kept from before a sign-in is not dropped silently: saving waits for the secret, or for keeping the current one.
    const invalid = draftRestored?.secretEntered && form.secret.trim() === ""
      ? "Enter the signing secret again, or choose to keep the current secret."
      : validate(form);
    if (invalid !== null) {
      setSaveError(invalid);
      return;
    }
    setSaving(true);
    setSaveError(null);
    setSaved(false);
    const eventTypes: string[] = [];
    if (form.onCreated) eventTypes.push(EVENT_CREATED);
    if (form.onStatusChanged) eventTypes.push(EVENT_STATUS_CHANGED);
    if (form.onHealthEpisodeOpened) eventTypes.push(EVENT_HEALTH_EPISODE_OPENED);
    const secret = form.secret.trim();
    const body: WebhookDestinationInput = {
      name: form.name.trim(),
      url: form.url.trim(),
      event_types: eventTypes,
      min_severity: form.minSeverity,
      enabled: form.enabled,
      ...(secret === "" ? {} : { secret }),
    };
    const editingId = form.editingId;
    try {
      await runWithReauth(() => (editingId === null ? createWebhook(body) : updateWebhook(editingId, body)));
      setForm(emptyForm());
      setDraftRestored(null);
      setSaved(true);
      await refresh();
    } catch (err: unknown) {
      if (err instanceof ReauthRequiredError) setSaveError("Not saved: confirm your identity to save this webhook.");
      else setSaveError(err instanceof Error ? err.message : "Failed to save webhook.");
    } finally {
      setSaving(false);
    }
  }

  async function handleDelete(id: number) {
    if (!globalThis.confirm("Delete this webhook destination? Queued deliveries to it are discarded.")) return;
    try {
      await runWithReauth(() => deleteWebhook(id));
      if (deliveries?.id === id) setDeliveries(null);
      if (form.editingId === id) setForm(emptyForm());
      await refresh();
    } catch (err: unknown) {
      if (err instanceof ReauthRequiredError) setSaveError("Not deleted: confirm your identity to delete this webhook.");
      else setError(err instanceof Error ? err.message : "Failed to delete webhook.");
    }
  }

  async function sendTest(id: number) {
    setTestResult(null);
    try {
      const r = await testWebhook(id);
      const failMessage = r.error ?? (r.status_code ? `Failed (${String(r.status_code)})` : "Test delivery failed");
      setTestResult({ id, ok: r.ok, message: r.ok ? `Delivered (${String(r.status_code ?? "")})` : failMessage });
    } catch (err: unknown) {
      setTestResult({ id, ok: false, message: err instanceof Error ? err.message : "Test delivery failed" });
    }
  }

  async function viewDeliveries(id: number) {
    try {
      setDeliveries({ id, rows: await listWebhookDeliveries(id) });
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to load deliveries.");
    }
  }

  if (loading) return <div className="webhooks">Loading</div>;

  return (
    <div className="webhooks">
      <PageHeader title="Webhooks" subtitle="Deliver alerts and sensor health faults to an external endpoint over a signed HTTPS POST." />
      {error !== null && (
        <div className="webhooks__error" role="alert">
          {error}
        </div>
      )}

      <ReauthModal {...reauthModal} />
      <Card padding="large">
        <h3>{form.editingId === null ? "Add destination" : "Edit destination"}</h3>
        {draftRestored !== null && <ReauthDraftNotice />}
        {draftRestored?.secretEntered && (
          <p className="webhooks__save-error" role="status">
            The signing secret was not kept, since it is never stored in the browser: enter it again before saving.{" "}
            {form.editingId !== null && (
              <Button type="button" variant="text-link" onClick={() => { setDraftRestored({ secretEntered: false }); }}>
                Keep the current secret
              </Button>
            )}
          </p>
        )}
        <Input id="wh-name" label="Name" value={form.name} onChange={(e) => { update("name", e.target.value); }} />
        <Input
          id="wh-url"
          label="URL"
          type="text"
          placeholder="https://hooks.example.com/edr"
          value={form.url}
          onChange={(e) => { update("url", e.target.value); }}
        />
        <fieldset className="webhooks__events">
          <legend>Events</legend>
          <label>
            <input type="checkbox" checked={form.onCreated} onChange={(e) => { update("onCreated", e.target.checked); }} /> Alert created
          </label>
          <label>
            <input type="checkbox" checked={form.onStatusChanged} onChange={(e) => { update("onStatusChanged", e.target.checked); }} /> Status changed
          </label>
          <label>
            <input
              type="checkbox"
              checked={form.onHealthEpisodeOpened}
              onChange={(e) => { update("onHealthEpisodeOpened", e.target.checked); }}
            /> Sensor health fault
          </label>
        </fieldset>
        <Select id="wh-severity" label="Minimum severity" value={form.minSeverity} onChange={(e) => { update("minSeverity", e.target.value); }} inline>
          {SEVERITIES.map((s) => (
            <option key={s} value={s}>
              {s}
            </option>
          ))}
        </Select>
        <label className="webhooks__enabled">
          <input type="checkbox" checked={form.enabled} onChange={(e) => { update("enabled", e.target.checked); }} /> Enabled
        </label>
        <Input
          id="wh-secret"
          label="Signing secret"
          type="password"
          autoComplete="off"
          data-1p-ignore=""
          data-lpignore="true"
          data-form-type="other"
          placeholder={form.editingId === null ? "enter the signing secret" : "•••••• enter a new value to rotate"}
          value={form.secret}
          onChange={(e) => { update("secret", e.target.value); }}
        />
        <div className="webhooks__actions">
          <Button type="button" variant="primary" isLoading={saving} onClick={() => void handleSave()}>
            {form.editingId === null ? "Add destination" : "Save changes"}
          </Button>
          {form.editingId !== null && (
            <Button
              type="button"
              variant="inverse"
              onClick={() => {
                setForm(emptyForm());
                setDraftRestored(null);
                setSaved(false);
              }}
            >
              Cancel
            </Button>
          )}
        </div>
        {saveError !== null && (
          <div className="webhooks__save-error" role="alert">
            {saveError}
          </div>
        )}
        {saved && (
          <output className="webhooks__saved" aria-live="polite">
            Saved.
          </output>
        )}
      </Card>

      <Card padding="large">
        <h3>Destinations</h3>
        {destinations !== null && destinations.length === 0 && <p>No destinations configured.</p>}
        {destinations !== null && destinations.length > 0 && (
          <table className="webhooks__table">
            <thead>
              <tr>
                <th>Name</th>
                <th>URL</th>
                <th>Events</th>
                <th>Min severity</th>
                <th>Status</th>
                <th aria-label="Actions" />
              </tr>
            </thead>
            <tbody>
              {destinations.map((d) => (
                <tr key={d.id}>
                  <td>{d.name}</td>
                  <td>{d.url}</td>
                  <td>{d.event_types.join(", ")}</td>
                  <td>{d.min_severity}</td>
                  <td>{d.enabled ? <Badge variant="success">Enabled</Badge> : <Badge variant="neutral">Disabled</Badge>}</td>
                  <td>
                    <Button type="button" variant="text-link" size="small" onClick={() => { setForm(toForm(d)); }}>
                      Edit
                    </Button>
                    <Button type="button" variant="text-link" size="small" onClick={() => void sendTest(d.id)}>
                      Send test
                    </Button>
                    <Button type="button" variant="text-link" size="small" onClick={() => void viewDeliveries(d.id)}>
                      Deliveries
                    </Button>
                    <Button type="button" variant="text-link" size="small" onClick={() => void handleDelete(d.id)}>
                      Delete
                    </Button>
                    {testResult !== null && testResult.id === d.id && (
                      <output className={testResult.ok ? "webhooks__test-ok" : "webhooks__test-err"}>
                        {testResult.message}
                      </output>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </Card>

      {deliveries !== null && (
        <Card padding="large">
          <h3>Recent deliveries</h3>
          {deliveries.rows.length === 0 && <p>No deliveries yet.</p>}
          {deliveries.rows.length > 0 && (
            <table className="webhooks__table">
              <thead>
                <tr>
                  <th>Event</th>
                  <th>Status</th>
                  <th>Attempt</th>
                  <th>HTTP</th>
                  <th>Last error</th>
                </tr>
              </thead>
              <tbody>
                {deliveries.rows.map((r) => (
                  <tr key={r.id}>
                    <td>{r.event_type}</td>
                    <td>{r.status}</td>
                    <td>{r.attempt}</td>
                    <td>{r.last_status_code ?? "-"}</td>
                    <td>{r.last_error ?? ""}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </Card>
      )}
    </div>
  );
}
