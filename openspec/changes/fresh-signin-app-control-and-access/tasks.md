## 1. Application control

- [x] 1.1 Add the seven application control write actions to `requires_fresh_auth`.
- [x] 1.2 Policy tests: each write is refused on a stale session and allowed on a fresh one, and reading is not gated (Rego suite, the engine's per-action table, and the property test's mirror of the set).
- [x] 1.3 A Playwright journey against the local dex: a stale session's new rule prompts for identity, comes back after the round trip with the notice, and is stored only on the second save.
- [x] 1.4 Update the operator docs that list the gated actions.

## 2. Access settings

- [x] 2.1 Gate `user.manage`, `user.invite` and the `service_account.*` writes, and `sso.manage` and `webhook.manage` when the resource is marked written; mark a save of the sign-in settings and a webhook create, update or delete.
- [x] 2.2 Policy tests: each write refused stale and allowed fresh, and the pages' reads not gated (Rego, the engine's per-action table, the property test's mirror); handler tests that only a save is marked written.
- [x] 2.3 Route the Users, Service accounts, Single sign-on and Webhooks pages' changes through the reauth prompt, and keep their forms' unsaved work across an identity provider sign-in, with no secret stored.
- [x] 2.4 vitest per page: the prompt and the not-saved message on cancel; the form put back with the notice and nothing sent; no secret in storage, and the note to enter it again.
- [x] 2.5 Update the operator docs that list the gated actions.
- [x] 2.6 A Playwright journey against the local dex: a stale session's invite prompts for identity, comes back after the round trip with the notice, and is created only on the second save.

