# Local accounts and application roles

Apsis supports local username/password accounts. Public catalog browsing and analysis remain available without signing in. Self-registration and recovery through SMTP2GO are optional. Administrators create accounts and reset passwords in the dedicated Administration workspace. Each signed-in user has a Profile page for their personal details and password. Usernames are case-insensitive, 3–64 ASCII letters/digits/dots/underscores/hyphens, starting with a letter or digit. Passwords require 15 characters and allow up to 1024 UTF-8 bytes; spaces are preserved.

## Create the first administrator

After starting Compose, run this in Bash. Input is hidden, and the password is sent over stdin, never a process argument. Use a password manager to generate and retain your password.

```bash
read -r -s -p 'New administrator password: ' apsis_password
printf '\n'
printf '%s\n' "$apsis_password" | docker compose exec -T app apsis account-bootstrap --username YOUR_USERNAME
unset apsis_password
```

Bootstrap only works when there are no accounts, including disabled accounts. It cannot be used to add another administrator later. Sign in using the header button. The administrator can create users, change roles, disable accounts, and issue temporary passwords through **Administration → User management**. New accounts and reset passwords require a change at the next login. Distribute temporary passwords privately. Administrator-created accounts do not receive email.

If the administrator forgets their password, an operator with container/database access can use the same stdin procedure with `account-reset-password --username YOUR_USERNAME`. Recovery revokes sessions and requires another password change at login. It does not enable a disabled account or change its role. Container/database operators remain trusted infrastructure administrators.

## Optional email signup and password reset

For homelab-k3s, follow the [Kubernetes email rollout](../../deploy/kubernetes/README.md#optional-account-email). Bootstrap the first administrator before enabling signup. Serve Apsis over HTTPS. Verify a sender or domain in SMTP2GO, create a dedicated API key with email sending access, and inject it as `APSIS_SMTP2GO_API_KEY` through your deployment's secret manager. Keep it out of Git, screenshots, tickets and Compose output. Configure the app service and recreate it with the following settings.

```ini
APSIS_AUTH_COOKIE_SECURE=true
APSIS_SELF_REGISTRATION=true
APSIS_EMAIL_FROM=accounts@example.org
```

Replace the example with your verified sender. Missing credentials, invalid sender syntax or insecure cookie settings keep both features off. Test with a controlled mailbox before opening access. Check SMTP2GO activity and sending quotas if mail is missing. Apsis uses the HTTPS send API with a 10-second timeout. Delivery is asynchronous and best effort, without a durable queue. Resending replaces the previous code. Confirmations do not affect a successful transaction.

1. Choose **Sign in → Create account**. Request a code and paste it into the form, then choose a username and password. Only completed signups create accounts. Each case-insensitive recovery address can register one public analyst.
2. Sign in with the username. The verified address stays separate from the editable, unverified profile email. Changing or enrolling a recovery address is outside this feature. Treat continued control of the original mailbox as essential. If access is lost or compromised, ask an administrator to disable the account.
3. Choose **Forgot password?** and enter the signup address. A valid code and new password revoke all sessions. Sign in again. Signup and reset each send a confirmation. Administrators, accounts with temporary passwords and accounts without a verified address use the existing administrator or CLI procedure.
4. Administrative account updates and password changes cancel pending resets. Disabled accounts cannot recover. Deletion clears the recovery address and releases it for a new registration, while the original username stays reserved.

The same-origin JSON endpoint `POST /api/auth/email` accepts `action` (signup or reset) and `email`. Submit again with `code`, `password` and, for signup, `username`. Requests return a generic acknowledgment regardless of eligibility. Codes are random, single-use, stored as digests and expire after 20 minutes. Each 15-minute window allows three sends per address and 30 per direct peer, plus 12 completion attempts per address and 60 per peer. Configure ingress limits and provider quotas for public deployments. Expired signup digests are pruned on subsequent signup requests.

The startup migration adds nullable recovery columns and a signup code table. No existing profile data is copied. To roll back, disable `APSIS_SELF_REGISTRATION` and recreate the app. Existing logins continue working. Keep the additive schema and run the current version for deletion so it clears recovery data.

## Profile and Administration workspaces

Click your username in the header to open **Your profile** (`#profile`). Anonymous visitors see the sign-in form there. Password changes require the current password, revoke every session, and return the user to sign-in. Temporary-password users are directed to Profile and must change their password before editing personal details or using administrative features.

Profiles contain optional display name, first name, last name, contact email, phone, organization, and job title, plus an IANA time zone (default UTC). These details are stored privately for future alerts, notifications, and reports. Email is unverified, does not identify the login account, and does not need to be unique. Saving contact information does not enable notifications. Orbital analysis timestamps remain UTC. Input is length-limited and validated on the server, including email syntax and named time zones. The Go binary embeds the time-zone database, so validation also works in the minimal container.

**Administration** appears opposite Explore/Analysis for administrators. Its searchable user table includes names/contact details, roles, enabled/disabled/deleted state, password-change requirements, and last sign-in. Filter by role/status and page through 20 records at a time. Create or edit a user in a full-width editor below the table. Disabling is reversible. Deletion requires typing the exact username and explicitly explains that personal details and credentials are removed while audit attribution remains. Deleted records are available through the table's status filter but cannot be edited or enabled. Existing orbital review attribution is preserved. Historical backups may still contain older profile information and remain subject to the deployment's backup-retention policy.

These workspaces preserve the existing globe, Explore filters, simulation state, and in-progress analysis. Their page state is kept while switching views. The globe render loop pauses while account workspaces are visible. Private APIs enforce account ownership and administrator permissions independently of visible navigation. Profile data is never included in anonymous catalog or source responses.

Private endpoints:

- `GET /api/profile`, `PATCH /api/profile`: current user's account metadata and editable profile. User IDs and roles cannot be supplied to grant access or edit another account.
- `GET /api/admin/users`, `GET /api/admin/users/{id}`: administrator directory and individual records, including audit tombstones.
- `POST /api/admin/users`, `PATCH /api/admin/users/{id}`: account/access management, optional validated `profile` object, and optional temporary password.
- `DELETE /api/admin/users/{id}`: body `{"confirm_username":"exact-username"}`; requires administrator role, same-origin JSON request, and CSRF token.

## Roles and enforcement

| Role | Permissions |
| --- | --- |
| Anonymous visitor | Read public catalog, source data, enrichment/review history; run browser analyses and portable investigations |
| Public orbital analyst (`public_analyst`) | Public access plus their own profile, private saved investigations and locations, watchlists and alerts, login, logout, and password changes |
| Administrator (`administrator`) | Analyst permissions plus account management and shared enrichment association decisions |

Shared association decisions affect the catalog for everyone, so only administrators can submit them. Attribution is taken from the session username; a submitted reviewer name cannot override it. Existing historical reviewer labels are retained. Account management cannot disable or demote the last active administrator. Disabled accounts can be enabled again. Deleting an account erases its profile, saved investigations, saved locations, watchlists, alerts, and password, revokes every session, and retains a tombstone identity for audit attribution. Deleted accounts cannot be restored. Usernames cannot be renamed or reused, including after deletion. You cannot delete your own signed-in account.

Roles are checked on the server, including direct API calls. Changing a role, changing enabled/disabled status, deleting an account, resetting a password, or changing one's password revokes all that user's sessions. Contact-only profile edits do not revoke sessions. Administrative updates recheck the actor within a serialized transaction. A user must sign in again after changing their password. Signed-in users can save private investigations with owner-scoped access and revision protection; existing file import/export remains available. See [saved investigations](../saved-investigations/README.md).

Administrators are trusted identity operators: they can reset other users' passwords. Isolation from an untrusted administrator would require additional ownership and recovery controls before restricted sources are enabled.

An administrator role does **not** grant Space-Track data access. No Space-Track integration or restricted-source entitlement is added here. Before ingesting restricted sources we must add ownership/access metadata, enforcement through fusion and derived results, and checks for APIs, exports, alerts, and caches. PostgreSQL row-level security is deferred; the current application database connection owns its tables, so merely adding policies would not establish a security boundary. The application identity is available in request context for future authorization.

## Passwords, sessions, and deployment

Passwords use salted Argon2id (`m=19456 KiB, t=2, p=1`), with 16-byte random salts and 32-byte keys. Authentication work is limited to four concurrent operations per application process. Credentials are never returned by APIs or recorded in audit events.

Sessions use 256-bit random opaque cookies; only SHA-256 hashes are stored in PostgreSQL. Cookies are HttpOnly, SameSite=Strict, and host-only. Sessions expire after 12 hours or 30 minutes without API activity, whichever comes first. Logging out deletes the database session. Expired session rows are pruned at successful login. CSRF tokens are derived from the session secret and required in `X-CSRF-Token` for authenticated mutations; origin checks and JSON-only mutations provide additional protection. Tokens are held in browser memory, not localStorage. There is no JWT signing key to distribute or rotate.

The executable defaults to Secure cookies named `__Host-apsis_session`. Compose explicitly sets `APSIS_AUTH_COOKIE_SECURE=false` for its loopback HTTP development endpoint. For a production HTTPS deployment, set:

```bash
APSIS_AUTH_COOKIE_SECURE=true docker compose -f compose.yaml -f compose.scheduled.yaml up -d
```

Terminate TLS at your deployment ingress, keep the application port private, and retain the original Host/Origin relationship. The application does not trust arbitrary forwarded headers. Login budgets use the immediate peer address, so users behind one reverse proxy share its IP budget: 40 attempts per 15 minutes, plus 10 attempts per username per 15 minutes. Both budgets count successful and unsuccessful attempts, persist in PostgreSQL, and are shared across replicas/restarts. Responses do not distinguish unknown, disabled, or incorrect-password accounts. A saturated password worker pool returns 429 with a short retry hint. Deployments with many users behind an ingress may later need explicitly configured trusted-proxy handling; do not enable forwarded-header trust indiscriminately.

`app_auth_events` records successful login, bootstrap, account creation/update/deletion, profile updates, password change, and CLI recovery. Audit events retain identity IDs and action timestamps, not copies of personal details. Account settings and session responses are marked no-store. Restrict database and backup access: password hashes and session state are sensitive. Do not put passwords into repository files, container environment variables, or command arguments.

## Verification

`internal/auth/auth_test.go` verifies hashing, salts, malformed parameters, password bounds, and token properties. `internal/server/auth_test.go` exercises a separate disposable PostgreSQL schema, covering bootstrap, login, CSRF/origin rejection, role enforcement, temporary password changes, revocation, disabled accounts, last-administrator protection, idle/absolute expiry, logout, persisted login throttling, profile privacy and validation, deletion/erasure, reserved identities, and audit records. `web/scripts/accounts-smoke.cjs` exercises the corresponding page-based lifecycle in a disposable instance, including mobile layouts and profile drafts surviving navigation. Set `APSIS_TEST_DATABASE_URL` to a disposable database when running `go test ./...`; existing catalog integration tests also modify that database.

Security references: [OWASP password storage](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html), [OWASP session management](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html).
