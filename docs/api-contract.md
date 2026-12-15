# REST API Contract

These routes are implemented. Business endpoints require a JWT Bearer token or the HTTP-only JWT cookie issued by Discord, password, or Passkey login. Authorization is enforced by route middleware and service policy.

## Response envelope

Success:

```json
{"status":200,"message":"get members successfully","data":{"items":[],"pagination":{"page":1,"limit":20,"total":0}}}
```

Error:

```json
{"status":400,"message":"invalid request","error":{"code":"VALIDATION_ERROR","details":[]}}
```

Use 400 for malformed/invalid input, 401 for missing or invalid authentication, 403 for denied actions, 404 for absent resources, 409 for unique/state conflicts, 422 only when syntactically valid content cannot be processed, 429 for throttling, and 500/503 for internal/dependency failures. Database errors and secrets are never exposed.

## Routes

| Module | Method | Path | Phase |
| --- | --- | --- | --- |
| System | GET | `/health` | Implemented |
| System | GET | `/ready` | Implemented |
| Auth | GET | `/api/v1/auth/discord/login` | Implemented |
| Auth | GET | `/api/v1/auth/discord/callback` | Implemented |
| Auth | GET | `/api/v1/auth/me` | Implemented |
| Auth | POST | `/api/v1/auth/logout` | Implemented |
| Auth | POST | `/api/v1/auth/password/login` | Implemented |
| Auth | PATCH | `/api/v1/auth/password` | Implemented (authenticated account with a linked ID) |
| Auth | POST | `/api/v1/auth/passkey/register/begin` and `/finish` | Implemented (authenticated account with a linked ID) |
| Auth | POST | `/api/v1/auth/passkey/login/begin` and `/finish` | Implemented |
| Members | GET | `/api/v1/members` | Implemented |
| Members | GET | `/api/v1/members/:id` | Implemented |
| Members | GET | `/api/v1/members/by-police-id/:policeId/summary` | Implemented |
| Members | POST | `/api/v1/members` | Implemented |
| Members | POST | `/api/v1/members/bulk` | Implemented |
| Members | PATCH | `/api/v1/members/:id` | Implemented |
| Members | PATCH | `/api/v1/members/:id/status` | Implemented |
| Members | DELETE | `/api/v1/members/:id` | Implemented |
| Penalties | POST | `/api/v1/penalties` | Implemented |
| Penalties | GET | `/api/v1/penalties/:id` | Implemented |
| Penalties | GET | `/api/v1/members/:id/penalties` | Implemented |
| Penalties | POST | `/api/v1/penalties/:id/pardon` | Implemented |
| Evidence | GET | `/api/v1/evidence/:id` | Implemented |
| Penalty types | GET | `/api/v1/penalty-types` | Implemented |
| Penalty types | POST | `/api/v1/penalty-types` | Implemented |
| Penalty types | PATCH | `/api/v1/penalty-types/:id` | Implemented (requires `penalty_types:write`) |
| Penalty types | DELETE | `/api/v1/penalty-types/:id` | Implemented |
| Catalog | GET | `/api/v1/penalty-rules` | Implemented |
| Catalog | POST | `/api/v1/penalty-rules` | Implemented |
| Catalog | PATCH | `/api/v1/penalty-rules/:id` | Implemented |
| Catalog | DELETE | `/api/v1/penalty-rules/:id` | Implemented |
| Users | GET | `/api/v1/users` | Implemented |
| Users | POST | `/api/v1/users` | Create an account (Owner/Admin). Only Owner can include `policeId`. |
| Users | PATCH | `/api/v1/users/:id/role` | Implemented |
| Users | PATCH | `/api/v1/users/:id/name` | Change an account's display name (Owner) |
| Users | PATCH | `/api/v1/users/:id/police-id` | Implemented (Owner) |
| Auth | POST | `/api/v1/auth/passkey/remove` | Delete the signed-in user's own Passkey so a new one can be registered. Needs an allowed `Origin`. Body `{"currentPassword":"…"}` is required when the account has a password (`400` with field `currentPassword` otherwise, `429` after too many attempts). Other sessions end and the response refreshes the session cookie (`AuthUser`, `hasPasskey:false`). `404` when there is no Passkey, `403` for Guest or an account without a Police ID. Audit `auth.passkey_removed` |
| Users | DELETE | `/api/v1/users/:id/passkey` | Delete another user's Passkey (Owner). Police ID and password stay; the account's sessions end. `404` when it has none or the account is closed, `403` for Owner accounts and the caller's own. `GET /users` returns `hasPasskey` to Owners. Audit `user.passkey_reset` |
| Users | POST | `/api/v1/users/:id/temporary-password` | Issue a temporary password (Owner). Needs an allowed `Origin` header, like the password endpoints. Returns `{"password","expiresAt"}` once (`Cache-Control: no-store`); only a hash is stored. The password is random, 12 characters, and works for 7 days; it replaces any earlier password and ends the account's open sessions. The user signs in with `POST /auth/password/login`, and `PATCH /auth/password` (with the temporary one as `currentPassword`) makes a permanent password. `GET /auth/me` returns `passwordExpiresAt` while the password is temporary; `GET /users` returns `temporaryPasswordExpiresAt` to Owners. Not for Guest, Owner or closed accounts, accounts without a Police ID (`400`), or the caller's own account (`403`). Audit `user.temporary_password_issued` |
| Users | POST | `/api/v1/users/:id/deactivate` | Close an account (Owner). Sign-in and live sessions end at once; Police ID, password and Passkey are cleared. The record, Discord ID and name stay. Owner accounts and the caller's own account cannot be closed. Returns `200` with an empty `data` |
| Users | POST | `/api/v1/users/:id/reactivate` | Reopen a closed account (Owner), optional body `{"role":"Screener\|Admin\|Guest"}`, default `Guest`. Returns the user. `409` if it is not closed |
| Form options | GET | `/api/v1/options` | Rank, name prefix, department, unit, generation-range, extra employment-status, and discipline-level-name lists (anyone with `metadata:read`) |
| Form options | PATCH | `/api/v1/options/:kind` | Replace one list: `rank`, `medicalPrefix`, `department`, `unit`, `generationRange`, `employmentStatus`, or `disciplineLevel` (Owner) |
| Role permissions | GET | `/api/v1/role-permissions` | List current grants for Admin, Screener, and Guest (Owner/Admin) |
| Role permissions | PATCH | `/api/v1/role-permissions/:role` | Update editable grants for Admin or Screener (Owner) |
| Audit | GET | `/api/v1/audit-logs` | Implemented |
| Announcements | GET | `/api/v1/announcements` | Implemented |
| Announcements | POST | `/api/v1/announcements` | Implemented (requires `announcements:write`). JSON with `imageUrls`, or `multipart/form-data` with `title`, `content`, `imageUrls` and uploaded `images` |
| Announcements | GET | `/api/v1/announcement-images/:id` | Open an uploaded announcement image (requires `announcements:read`) |
| Announcements | DELETE | `/api/v1/announcements/:id` | Implemented (requires `announcements:write`) |
| Metadata | GET | `/api/v1/metadata/departments` | Implemented |

## Announcement images

An announcement carries up to 10 images in total, uploaded files and linked URLs together. `POST /api/v1/announcements` accepts either the original JSON body (`imageUrls`: absolute http(s) links) or `multipart/form-data` with `title`, `content`, repeated `imageUrls` and repeated `images` files (JPEG, PNG or WebP, each up to `EVIDENCE_MAX_BYTES`); if any file is refused nothing is published and the files already stored for the request are removed. The response and the list return one ordered `imageUrls` array: uploaded images first, as `/api/v1/announcement-images/:id` paths that need the same authentication as the rest of the API, then the linked URLs unchanged. Anyone who may read announcements may open an uploaded image (it is not tied to `evidence:read`). Deleting an announcement removes its uploaded files. Files go to the same storage as evidence (the local disk, or the Google Drive folder when configured).

## Role permissions

`GET /api/v1/auth/me` returns the signed-in user's effective `permissions` as objects with `id` and `label`. `GET /api/v1/role-permissions` returns an array of roles with a `revision` and a permission list. Each entry adds `enabled` and `editable` to its ID and label. Revision zero represents the original defaults. `PATCH /api/v1/role-permissions/:role` takes the current `revision` plus either the full enabled set (`permissions`) or only the changes (`grant` and `revoke`, lists of permission IDs); the two forms cannot be mixed and the frontend always sends the partial form. A stale revision returns `409`.

To update a role, send its current `revision` and the complete list of enabled **editable** permission IDs, for example `{"revision":0,"permissions":["members:read","penalties:read"]}`. An empty array disables all editable grants. A stale revision returns `409`. Actual changes are recorded in the audit log and apply to the role on the next API request, including existing sessions.

Owner has fixed grants. Every grant of Admin, Screener, and Guest is editable; Guest starts with none. Granting `users:roles:write` never bypasses the fixed role hierarchy (Owner assigns Admin/Screener/Guest; Admin assigns only Admin/Guest to non-Screener accounts; Screener assigns nobody). Only Owner can modify permission settings, rename an account or link its Police ID.

## Member registration rules

`POST /api/v1/members` and `POST /api/v1/members/bulk` (at most 10 members per request) require `generation` to be 1-999 (at most three digits) and `policeId` to be exactly six digits. Members imported earlier keep their shorter Police IDs and generations: `PATCH /api/v1/members/:id` accepts a generation up to 9999 and a Police ID of up to six characters, and the frontend only sends the fields that changed.

## Form option lists

`GET /api/v1/options` returns seven lists, each with `kind`, `label`, `revision`, `items` (ordered objects `{"name": "...", "image": "data:image/webp;base64,..."}`; `image` is optional), and the built-in `defaults` (plain names). A list that was never saved is at revision zero and returns the defaults. `PATCH /api/v1/options/:kind` is Owner-only and takes the current `revision` plus either the complete list (`"items": [{"name": "..."}, ...]`) or only what changed: `remove` (names), `update` (`{"name", "newName"?, "image"?, "ends"?}`; omitted fields are kept and an empty `image` removes it), `add` (appended) and `order` (the complete final order, only when it moved). The two forms cannot be mixed; the frontend always sends the partial form. Names are trimmed, must be unique ignoring case, and may not be `-`, `ไม่ระบุ` or `ไม่มี` (the forms add those themselves). A stale revision returns `409`. An image must be a PNG, JPEG or WebP data URL of at most 32 KB (SVG is refused); the frontend resizes uploads to 96 px automatically and shows the image next to the option in selects and roster rows. The `generationRange` list holds the roster filter's ranges as plain names in canonical form (`12`, `1-50`, `201+`; numbers at least 1, max not below min; no images used) and is validated server-side so every saved range is accepted by `genRangeFilter`. The `employmentStatus` list holds only the statuses the Owner adds beyond the three built-ins (`รับราชการ`, `พักราชการ`, `ปลดราชการ`, which cannot be added, renamed or removed; `รับราชการอยู่` is refused as a name); it may be empty, accepts names of at most 50 characters and uses no images. Each item has `ends` (boolean, only meaningful for this list and ignored elsewhere): `true` means the status ends service (for example `ลาออก`, `เกษียณ`) and is shown like `ปลดราชการ` with a restore button, `false` means the member still works (for example `ฝึกงาน`). A status that members still carry cannot be removed or renamed (`400`, move the members first); changing its `ends` type is allowed. The `disciplineLevel` list holds the display names of the four discipline levels, by position: 0, 1, 2 and 3-or-more active yellow cards (defaults `ปกติ`, `ใบเหลือง`, `ใบส้ม`, `ใบแดง`; at most 20 characters, unique). It always has exactly four entries, so a change that removes or adds a level is refused with `400`; only renames are meaningful, and images are ignored. The levels, their thresholds and the three-card serious-warning rule stay derived from the card count (`discFilter` is still `0`-`3`); only the labels the roster filter and badges show follow this list. Each change writes an `options.changed` audit entry. The department list also feeds `GET /api/v1/metadata/departments`, which appends any other department members already carry.

Members keep the value they were saved with: the lists only drive the choices offered, and the member API does not reject a rank, prefix, department, or unit that is missing from them. Employment status is the exception: it is validated against the built-ins and the added statuses.

## Query conventions

`GET /api/v1/members` accepts the frontend-compatible names `query`, `empFilter`, `discFilter`, `deptFilter`, `unitFilter` (ignores case, dots, and spaces, so `DOA` matches `D.O.A`), `genRangeFilter`, `page`, and `limit`. `discFilter=3` means three or more active penalties. `genRangeFilter` accepts one generation, an inclusive `min-max`, or an open-ended `min+` (for example `101+`). Defaults are page 1 and limit 100; maximum limit is 500. Results sort deterministically by generation, Police ID, and stable member ID.

Collection endpoints return `data.items` and `data.pagination`. IDs in URL paths are stable public resource IDs, never MongoDB ObjectIDs, Police IDs, or sheet row positions unless a route explicitly documents otherwise.

Each penalty type carries a `behavior` (`requiresFine`, `hasDuration`, `countsAsYellowCard`, `seriousWarning`, `suspendsMember`) configured in system settings; it drives the penalty form and the rules below, not the type name. Types created before this existed infer the same behavior from legacy name markers until an administrator saves a configuration. A penalty stores a snapshot of the flags it was created with, so changing a type later never rewrites history. Member `penaltyCount` is the number of active penalties flagged as yellow cards; `totalPenalties` counts every unpardoned penalty including expired ones. Pardoning a penalty requires `penalties:pardon`. Deleting a member requires `members:delete`. Both default to Owner and Admin. `employmentStatus` is one of `รับราชการ`, `พักราชการ`, `ปลดราชการ`, or a status the Owner added to the `employmentStatus` option list; `POST /api/v1/members`, `/bulk` and `PATCH /api/v1/members/:id/status` reject anything else. Automatic suspension by a penalty only applies to members whose status still counts as working (`รับราชการ` or an added status with `ends=false`).

A suspension lasts as long as its penalty is active. `POST /api/v1/penalties` suspends at once only when the penalty is in force (`suspended: true`); a `date_range` starting later is applied on its start date, and one already over changes nothing. When no suspension penalty of the member is active any more (expired or pardoned), the member returns to the status held before; `permanent` ends only by pardon. This is evaluated when member data is read (like the yellow-card count) and on pardon, and each change writes a `member.status_changed` audit entry (`actorId: system` for time-driven ones). A manual `PATCH /members/:id/status` takes over: the system then no longer restores that member.

Audit logs are expired by a MongoDB TTL index on `created_at` (`ttl_audit_logs_created`) once they are older than `AUDIT_RETENTION_DAYS` (default 365; `0` keeps them forever; otherwise 30-3650). The API applies the setting at startup, changing it updates the index in place, and entries are deleted by MongoDB's background task (roughly every minute), not by the application, so the deletion itself is not audited. The original `created_at` is used, so legacy entries imported with old dates are expired on the first run after deployment.

Penalty creation is `multipart/form-data`. Send the `evidence` field once per image: between 1 and 10 images, each JPEG, PNG, or WebP up to `EVIDENCE_MAX_BYTES`; if any image is refused nothing is recorded (`400`). A penalty response carries `evidence`, an ordered list of `{id, url}` (each `url` is an authenticated `/api/v1/evidence/:id` path, or an external https link for evidence imported from the legacy system), and still repeats the first image as `evidenceId` and `evidenceUrl` for older clients. Both are omitted without `evidence:read`. New evidence is stored on the local disk, or in one Google Drive folder when the `GOOGLE_DRIVE_*` settings are present (see `docs/google-drive-evidence.md`). The API serves it only after authorization; in Drive, direct access follows the folder's sharing. Date-range end dates are interpreted as inclusive Bangkok dates and stored as the exclusive next-midnight UTC boundary. This boundary remains an explicit assumption until the missing Apps Script is supplied.
