# Frontend REST Integration Guide

The current `index.html` was not modified. It must replace the Apps Script action client with HTTP requests to `/api/v1`.

## Shared client

```js
const API_BASE = "http://localhost:8080/api/v1";
let accessToken = null;

async function api(path, options = {}) {
  const headers = new Headers(options.headers || {});
  if (accessToken) headers.set("Authorization", `Bearer ${accessToken}`);
  if (options.body && !(options.body instanceof FormData)) {
    headers.set("Content-Type", "application/json");
    options.body = JSON.stringify(options.body);
  }

  const response = await fetch(`${API_BASE}${path}`, {
    ...options,
    headers,
    credentials: "include"
  });
  const payload = await response.json().catch(() => null);
  if (!response.ok) {
    const error = new Error(payload?.message || `HTTP ${response.status}`);
    error.code = payload?.error?.code;
    error.details = payload?.error?.details || [];
    throw error;
  }
  return payload.data;
}
```

Prefer keeping the access token in memory. The OAuth callback also sets an HTTP-only JWT cookie for browser navigation and return redirects; do not copy roles or tokens into local storage.

## Discord login

Redirect through the backend so it can generate and validate OAuth state:

```js
const returnTo = `${location.origin}${location.pathname}`;
location.assign(`${API_BASE}/auth/discord/login?return_to=${encodeURIComponent(returnTo)}`);
```

After redirect, call:

```js
const currentUser = await api("/auth/me");
```

For an unregistered Discord account, an OAuth flow started with an allowed `return_to` redirects back with `discord_login_error=account_not_registered`. Display the sign-in error and remove the parameter from the URL. An API callback without `return_to` still responds with HTTP `403`.

Other browser logins that cannot finish also redirect back instead of showing JSON, using the same parameter: `session_expired` (the state cookie is missing or does not match: the callback page was reloaded or reopened, the person stayed at Discord for more than five minutes, or cookies are blocked) `discord_cancelled` (the person pressed Cancel at Discord) and `discord_failed` (Discord refused the authorization code or identity request, for example after a client secret change; the reason is written to the request log). Without a `return_to` cookie the redirect goes to the configured frontend origin when there is exactly one. A request to the callback with neither `code` nor `state` still responds with HTTP `401`.

The user must already exist in MongoDB with a Discord ID and one of `Owner`, `Screener`, `Admin`, or `Guest`. Guest can authenticate with Discord but cannot use operational APIs or enroll a Passkey.

Logout must call the server before clearing frontend state:

```js
await api("/auth/logout", { method: "POST" });
accessToken = null;
```

## Police ID and password

An Owner can provide `name` and `policeId` as optional strings when creating a user with `POST /users`, alongside `discordId` and `role`. A supplied Police ID is stored as the login identifier in the same operation. Duplicate Discord IDs or Police IDs return `409`. An Admin can still create users under the role policy and receives `403` if the request includes a Police ID.

While signed in with a linked Police ID, send the new password to `PATCH /auth/password` as `{"password":"…"}`. Provide `currentPassword` when changing it. The response refreshes the current session cookie. `GET /auth/me` reports `hasPassword` and `passwordMinLength` for the current environment. Send `{"policeId":"0012","password":"…"}` to `POST /auth/password/login` to sign in. Both requests require an allowed HTTPS origin or loopback HTTP origin and cookies. Invalid credentials return `401` and excess attempts return `429`.

An Owner can issue a temporary password with `POST /users/:id/temporary-password` (same allowed-origin rule). The response `{"password","expiresAt"}` is the only time the password is visible; show it once and do not store it. It works for 7 days, replaces the user's password and ends their sessions. While it is active, `GET /auth/me` returns `passwordExpiresAt` (prompt the user to change it) and `GET /users` returns `temporaryPasswordExpiresAt` to Owners. A user who cannot use their Passkey can delete it with `POST /auth/passkey/remove` (`{"currentPassword":"…"}` when they have a password) and register a new one. An Owner can delete another user's Passkey with `DELETE /users/:id/passkey`; `GET /users` returns `hasPasskey` to Owners. Both end the account's other sessions.

Choosing a new password with `PATCH /auth/password` (the temporary one is the `currentPassword`) clears the expiry.

## Police ID and Passkey

Passkey endpoints accept requests from the configured frontend origin. Include cookies on both calls of each ceremony. An Owner links a Police ID with `PATCH /users/:id/police-id` using `{"policeId":"0012"}`. An empty string removes the link. Changing or removing an existing link clears the password and Passkey and revokes its sessions. `GET /auth/me` returns `policeId` when linked and `hasPasskey` for the current session.

- **Enrollment** calls `POST /auth/passkey/register/begin` while signed in, passes the response's `data.publicKey` to WebAuthn creation, and posts the credential JSON to `POST /auth/passkey/register/finish`.
- **Login** calls `POST /auth/passkey/login/begin` with `{"policeId":"0012"}`, passes `data.publicKey` to WebAuthn authentication, and posts the assertion JSON to `POST /auth/passkey/login/finish`. Success sets the OIG cookie and returns the current user. A missing, expired, invalid, or reused proof returns `401`. The begin response uses discoverable options for every well-formed Police ID.

## Roster and profile

```js
const roster = await api(
  `/members?query=${encodeURIComponent(query)}` +
  `&empFilter=${encodeURIComponent(empFilter)}` +
  `&discFilter=${encodeURIComponent(discFilter)}` +
  `&deptFilter=${encodeURIComponent(deptFilter)}` +
  `&genRangeFilter=${encodeURIComponent(genRangeFilter)}` +
  `&page=1&limit=500`
);

renderRoster(roster.groupedByGeneration);
```

Profile/disciplinary summary:

```js
const summary = await api(`/members/by-police-id/${encodeURIComponent(policeId)}/summary`);
// summary.info, summary.penalties, summary.seriousWarning
```

Create members:

```js
await api("/members/bulk", {
  method: "POST",
  body: { members: membersData.map(m => ({
    policeId: m.policeId,
    generation: Number(m.gen),
    fullName: m.fullName,
    rank: m.rank || "",
    medicalPrefix: m.medicalPrefix || "",
    department: m.department || "",
    unit: m.unit || ""
  })) }
});
```

Profile edits use stable `summary.info.id`; never send `rowIndex`, `oldName`, or updater identity:

```js
await api(`/members/${summary.info.id}`, {
  method: "PATCH",
  body: { generation: Number(generation), fullName }
});

await api(`/members/${summary.info.id}/status`, {
  method: "PATCH",
  body: { employmentStatus: "ปลดราชการ" }
});
```

## Penalty creation

Populate type controls from `GET /penalty-types` and retain each item’s `id`. Use a multiple-select control if multiple actions are required.

```js
const form = new FormData();
form.set("policeId", policeId);
for (const id of selectedPenaltyTypeIds) form.append("actionTypeIds", id);
form.set("reason", reason);
form.set("durationType", durationType); // permanent | months | date_range
if (months) form.set("months", String(months));
if (startDate) form.set("startDate", startDate); // YYYY-MM-DD
if (endDate) form.set("endDate", endDate);
if (fineAmount !== "") form.set("fineAmount", String(fineAmount));
form.set("evidence", file);

const result = await api("/penalties", { method: "POST", body: form });
if (result.penaltyCount >= 3 || result.isPermanent) {
  // Show the serious disciplinary warning. Do not auto-retire the member.
}
```

Between one and ten images are accepted (repeat the `evidence` field), each JPEG, PNG, or WebP up to `EVIDENCE_MAX_BYTES`. Penalty responses list them in `evidence` (`[{id, url}]`). The server derives the actor and MIME type. Evidence is retrieved through the returned `/api/v1/evidence/:id` URL while authenticated.

Pardon:

```js
const result = await api(`/penalties/${penaltyId}/pardon`, {
  method: "POST",
  body: { reason: pardonReason }
});
```

## Catalog, users, audit, and metadata

```js
const rules = await api("/penalty-rules");
await api("/penalty-rules", { method: "POST", body: rule });
await api(`/penalty-rules/${rule.id}`, { method: "PATCH", body: rule });
await api(`/penalty-rules/${rule.id}`, { method: "DELETE" });

const users = await api("/users?page=1&limit=100");
await api(`/users/${user.id}/role`, { method: "PATCH", body: { role: "Admin" } });

const audit = await api("/audit-logs?page=1&limit=50");
const departments = await api("/metadata/departments");
```

Catalog writes and penalty-type writes are restricted to Owner/Admin. Role changes follow a stricter Owner/Admin hierarchy. The frontend should use 403 responses as the authority rather than locally cached roles.

## Error handling

Validation responses contain field details:

```json
{
  "status": 400,
  "message": "invalid request",
  "error": {
    "code": "VALIDATION_ERROR",
    "details": [{"field":"policeId","message":"is required"}]
  }
}
```

Handle at least `UNAUTHORIZED`, `FORBIDDEN`, `NOT_FOUND`, `CONFLICT`, `VALIDATION_ERROR`, `PAYLOAD_TOO_LARGE`, and `INTERNAL_ERROR`. Never display raw strings using `innerHTML`; assign user-controlled text through `textContent` or an escaping template layer.
