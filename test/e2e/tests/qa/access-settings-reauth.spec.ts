import { test, expect } from "../../fixtures/test";
import { openDB, resetDB, promote } from "../../fixtures/db";
import { dexPassword, signInViaDex } from "./_setup";

// Inviting a user on a stale session asks for a fresh sign-in (issue #1575), and the Add user form keeps what was typed across the
// identity provider round trip: nothing is created until the operator saves again on the fresh session.
//
// Runs against the qa-oidc dev server the Playwright config starts (local dex), aging the session with SQL as the other reauth
// specs do.

const ADMIN_EMAIL = "admin@qa.local";
const INVITED = "qa-1575-invited@qa.local";

async function invitedRows(): Promise<number> {
  const db = await openDB();
  try {
    const [rows] = (await db.query("SELECT COUNT(*) AS n FROM users WHERE email = ?", [INVITED])) as [Array<{ n: number }>, unknown];
    return Number(rows[0].n);
  } finally {
    await db.end();
  }
}

test.describe.serial("access settings ask for a fresh sign-in", () => {
  test.beforeAll(async ({ browser }) => {
    const ctx = await browser.newContext();
    try {
      const page = await ctx.newPage();
      const db = await openDB();
      try {
        await resetDB(db);
      } finally {
        await db.end();
      }
      // JIT-provision the dex admin, then grant it admin, which holds user.invite.
      await signInViaDex(page, ADMIN_EMAIL);
      await page.request.delete("/api/session");
      const promoteDB = await openDB();
      try {
        await promote(promoteDB, ADMIN_EMAIL, "admin");
      } finally {
        await promoteDB.end();
      }
    } finally {
      await ctx.close();
    }
  });

  // spec:server-identity-authentication/reauthentication-is-required-for-destructive-actions/access-settings-changes-need-a-fresh-session
  test("a stale session's invite is kept through dex and created only on the second save", async ({ browser }) => {
    const ctx = await browser.newContext();
    try {
      const page = await ctx.newPage();
      await signInViaDex(page, ADMIN_EMAIL);
      const ageDB = await openDB();
      try {
        await ageDB.query(
          `UPDATE sessions SET last_auth_at = NOW(6) - INTERVAL 1 HOUR
            WHERE user_id = (SELECT id FROM users WHERE email = ?)`,
          [ADMIN_EMAIL],
        );
      } finally {
        await ageDB.end();
      }

      // Reading the page needs no fresh sign-in.
      await page.goto("/ui/admin/settings/users");
      await expect(page.getByRole("heading", { name: "Users" })).toBeVisible({ timeout: 15_000 });
      await page.getByRole("button", { name: "Add user" }).click();
      await page.getByLabel("Email", { exact: true }).fill(INVITED);
      await page.getByLabel("Role", { exact: true }).selectOption("senior_analyst");

      const [refused] = await Promise.all([
        page.waitForResponse((r) => r.url().endsWith("/api/settings/users") && r.request().method() === "POST"),
        page.getByRole("button", { name: "Add user" }).last().click(),
      ]);
      expect(refused.status()).toBe(403);
      expect(((await refused.json()) as { error: string }).error).toBe("reauth_required");
      const dialog = page.locator("dialog.reauth-dialog");
      await expect(dialog).toBeVisible({ timeout: 10_000 });
      expect(await invitedRows()).toBe(0);

      await Promise.all([
        page.waitForURL(/localhost:5556\/dex/, { timeout: 30_000 }),
        dialog.getByRole("button", { name: /continue with single sign-on/i }).click(),
      ]);
      await page.locator('input[name="login"]').fill(ADMIN_EMAIL);
      await page.locator('input[name="password"]').fill(dexPassword);
      await page.getByRole("button", { name: /login/i }).click();
      await page.waitForURL("**/ui/admin/settings/users", { timeout: 30_000 });

      await expect(page.getByText(/your unsaved changes were kept while you signed in again/i)).toBeVisible({ timeout: 15_000 });
      await expect(page.getByLabel("Email", { exact: true })).toHaveValue(INVITED);
      await expect(page.getByLabel("Role", { exact: true })).toHaveValue("senior_analyst");
      expect(await invitedRows()).toBe(0);

      const [created] = await Promise.all([
        page.waitForResponse((r) => r.url().endsWith("/api/settings/users") && r.request().method() === "POST"),
        page.getByRole("button", { name: "Add user" }).last().click(),
      ]);
      expect(created.ok()).toBe(true);
      expect(await invitedRows()).toBe(1);
    } finally {
      await ctx.close();
    }
  });
});
