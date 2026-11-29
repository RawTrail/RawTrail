## Why

The server asked for a fresh sign-in before host commands, enrollment revocation, dismissing a critical alert, and the deployment-wide writes to reachable addresses, rule content and detection tuning (#1575). Application control writes were not gated.

An allow rule, or a deleted block rule, lifts a block on every host its policy covers. That is the same class of change as detection tuning. The #1113 QA on v0.9.0-rc.8 found Add rule saving on a stale session with no prompt. The application control dialogs already keep unsaved work across an identity provider round trip (#1419), but with no server gate that code never ran.

## What changes

- Every application control write requires a session that signed in within the reauth window:
  - `application_control.rule_create`, `rule_update`, `rule_delete` and `rule_bulk_upsert`;
  - `application_control.policy_create`, `policy_update` and `policy_delete`.
- A stale session gets `403 reauth_required`. The console's existing reauth dialog and the dialogs' drafts take it from there.
- Reading application control is unchanged.
- Service accounts stay exempt, as for every other gated action.
- The access settings need a fresh sign-in too: changing a user's role or status, inviting a user, creating, rotating or revoking a service account, saving the sign-in settings, and creating, editing or deleting a webhook. Each decides who can act or where alerts go, and saving the sign-in settings can make any SSO user an admin on their next sign-in.
  - `sso.manage` and `webhook.manage` also gate reading their pages, so the handlers mark a save with `Resource.Write`, and the policy gates them only then. Opening those pages, testing the sign-in connection and sending a test webhook are unchanged.
  - The Users, Service accounts, Single sign-on and Webhooks pages now go through the reauth prompt and retry in place after a break-glass reauthentication.
  - Their forms keep their unsaved work across an identity provider sign-in: the Add user form, the new service account form, the sign-in settings and the webhook form.
  - Neither the client secret nor a webhook's signing secret is ever stored in the browser. After the round trip the page says to enter it again.

## Impact

- **Policy and authz:** `server/identity/internal/authz/policy/edr.rego`, and `server/identity/api/authz.go` (`Resource.Write`).
- **Handlers:** `server/identity/internal/ssoadmin/handler.go` and `server/detection/internal/operator/webhook_handlers.go` set `Write` on a save.
- **Console:** `ui/src/components/Users/`, `ServiceAccounts/`, `SSOSettings/` and `Webhooks/`.
- Operator docs that list the gated actions: `docs/install-server.md`, `docs/okta-setup.md`, `docs/threat-model.md`.
