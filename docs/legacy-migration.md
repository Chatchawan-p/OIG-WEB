# Legacy Feature and Migration Mapping

## Evidence and limitation

The Apps Script (`Code.gs`) and its Apps Script HTML template were reviewed from a copy supplied in conversation on 2026-11-30. **They are not committed**: the script embeds a Discord OAuth client secret, the production spreadsheet/Drive folder IDs, and the deployed web-app URL. Commit a redacted copy as `legacy/google-apps-script.js` only after removing those values, and rotate the Discord client secret because it has been exposed in plain text.

Statements below are labeled:

- **Confirmed**: present in the Apps Script source.
- **Observed**: present only in the frontend.
- **Unknown**: still requires a redacted Sheets export or an owner decision.

No unknown rule should be invented during later phases.

## Confirmed legacy rules and how the API treats them

| Legacy rule (Confirmed) | API behavior |
| --- | --- |
| Login is allowed only for roles Owner, Screener, Admin; `User` and `Guest` exist as non-authorized values | Same: Guest has no permissions. A separate `User` role is not modeled. |
| Employment statuses are `รับราชการ`, `พักราชการ`, `ปลดราชการ` | All three accepted by `PATCH /members/:id/status`. The earlier two-value enum was wrong and rejected statuses the UI sends. |
| A penalty whose action name contains `พักราชการ` sets the member to `พักราชการ` | Implemented in `POST /penalties`. Deliberate refinement: a dismissed (`ปลดราชการ`) member is never moved back. Response carries `suspended`. |
| Yellow-card count = penalties whose action name contains `ใบเหลือง`, not pardoned, permanent or unexpired (**now configurable**: each penalty type has an explicit "counts as yellow card" setting; imported types default to the name-based rule) | `member.penaltyCount` now counts only these. Previously every active penalty counted, so a fine could become a "yellow card". |
| Total = every unpardoned penalty, expired included | New `member.totalPenalties`. |
| Serious warning when yellow cards >= 3 or a permanent `ใบเหลือง`/`ใบแดง` was issued | `seriousWarning` / `isPermanent` use this rule; permanent non-card penalties no longer trigger it. |
| Penalty names containing `เปรียบเทียบปรับ` require a fine amount | Enforced server-side (`fineAmount` > 0). |
| Pardon button and member-delete button shown only to Admin/Owner (server did not check) | Enforced server-side: Owner/Admin only. Screener is denied. |
| Announcements: list for all; create/delete Owner only; title required; images by URL or Drive upload | `GET/POST/DELETE /api/v1/announcements`. Author name/role come from the JWT, not the body. Images are absolute http(s) URLs only; file upload is not implemented. |
| Police ID can be edited and cascades to penalties and name history | `PATCH /members/:id` accepts `policeId`; duplicates return 409; the denormalised copies are updated in the same transaction. Audit action `member.police_id_changed`. |
| Roster keyword search also matched old names from name history, plus department and unit | Name-history match added. Generation-number text matching is not replicated (use `genRangeFilter`). |
| Default departments: F.I.B, Metropolitant, Sheriff, merged with stored values | `GET /metadata/departments` returns the three defaults plus stored departments. |
| Month penalties: expiry = creation instant + N calendar months (JS `setMonth`) | API: start is the Bangkok date of creation; expiry is N calendar months later in Bangkok. Differs by up to a day from legacy. |
| Date-range penalties: `new Date('YYYY-MM-DD')` is UTC midnight and active while `expiry >= now` | **Deliberate deviation**: the end date is inclusive for the whole Bangkok day. Legacy ended at 07:00 Bangkok on the end date. Confirm with the owner. |
| Role update: Admin cannot change Owner/Screener; Screener cannot change Owner/Screener; Owner unrestricted; unknown Discord IDs are appended as new users | **Deliberate deviation** (stricter): Owner is never assignable or changeable through the API, no self changes, only Owner and Admin manage roles (Admin only among Admin/Guest, never a Screener; Screener has no role management per the project owner), unknown Discord IDs are added through `POST /api/v1/users` under the same hierarchy (Owner is never creatable); the placeholder name `User ID: <id>` is replaced with the Discord username at first login. |
| Member delete had two modes: roster row only, or also wipe penalties and name history | **Deliberate deviation**: audited soft delete only; history is retained and the Police ID stays reserved. A hard-wipe mode is not offered. |
| Audit log screen showed the latest 100 rows | Paginated, newest first. |
| Evidence images optional, any number, stored in Drive and shared publicly by link | **Deviation**: 1 to 10 validated images are required per penalty. They are stored on the local disk, or in one Google Drive folder when configured, and the system serves them only to authenticated users with `evidence:read`. The system creates no public link; in Drive, access also follows the folder's sharing. |

## Observed on the live legacy app (read-only walkthrough, 2026-11-30)

A read-only walkthrough of the deployed Apps Script app (home, roster search, member profile, rulebook, penalty form, settings, audit log). Nothing was created, changed, or deleted.

- Login by Police ID alone grants the matching user's role; the Owner account reached every screen. Confirms the "no real authentication" finding.
- Production penalty types: พักราชการ, ใบเหลือง, ใบแดง, รับโทษทางอาญา, เปรียบเทียบปรับ, ตักเตือนจากผู้บังคับบัญชา, ริบทรัพย์ทั้งหมด, อื่นๆ โปรดระบุในรายละเอียด. Four of them carry the markers the rules key on (`พักราชการ`, `ใบเหลือง`, `ใบแดง`, `เปรียบเทียบปรับ`); migration must keep these names verbatim.
- The roster is empty until a keyword or generation range is given (same prompt as the new UI).
- Ranks live inside stored names. The roster showed `Eric Bishop` while the Users sheet and name history held `พ.ต.ต. Eric Bishop` / `us.ตร. Eric Bishop`. Migration should parse a leading rank from each name into `rank` and keep the original in name history.
- Date formats: announcements `29/10/2569 | 09:32` (Buddhist year), name history and penalties `07/10/2026`, audit log `29/10/26 21:53`. The new UI now uses the same formats.
- Audit log descriptions are Thai sentences (for example `ลงดาบ 6701 (ตักเตือนจากผู้บังคับบัญชา) แนบรูป 1 รูป เหตุผล: Test`); the new API now writes Thai descriptions too.
- Settings screen shows the signed-in user's role and a one-line scope of authority; the new UI has the same panel, worded for the new permission policy.

## Feature/action mapping

| Legacy frontend action or behavior | Observed input/output | Proposed REST destination | Migration note |
| --- | --- | --- | --- |
| `verifyDiscord` | Sends OAuth `code` and client-selected `redirectUri`; receives a user object | `GET /api/v1/auth/discord/callback` | Server must validate state and configured redirect URI, exchange code, fetch Discord identity, find internal user, and issue JWT. |
| `verifyPoliceId` | Sends only `pid` and treats a returned user as authenticated | `POST /api/v1/auth/passkey/login/begin`, then `/finish` | Owner links the ID to the existing OIG account. Login requires a registered Passkey and device verification. A roster match does not create an account link. |
| browser `localStorage.oig_user` | Stores user, role, avatar, authorization flag | JWT-backed `/auth/me`; logout revocation | Do not trust persisted client role/identity. Prefer secure cookie for refresh/session material if introduced. |
| `getPoliceRoster` | `query`, `empFilter`, `discFilter`; response grouped by generation | `GET /api/v1/members` | Return paginated flat items; frontend can group. Preserve search/filter semantics only after backend verification. |
| roster display | `gen`, `policeId`, `fullName`, `penaltyCount`, `empStatus` | Member DTO | Map to explicit field names and stable `member_id`. |
| `getMemberProfile` | Police ID; returns `info` plus penalty list | `/members/:id`, `/members/:id/summary`, `/members/:id/penalties` | URL ID is stable member ID, not a sheet row. |
| batch form / `addNewMembers` | `gen`, `policeId`, `fullName` array | `POST /api/v1/members/bulk` | Define all-or-nothing vs partial result before implementation; enforce Police-ID uniqueness. |
| profile edit form | Contains sheet `row`, Police ID, old name, generation, name; referenced JS functions are missing | `PATCH /api/v1/members/:id` | Never trust row or old name. Read current document and create name history server-side in one transaction. |
| employment status display/filter | Thai values `รับราชการ`, `ปลดราชการ` | `PATCH /api/v1/members/:id/status` | Required endpoint exists, but no working frontend mutation was found. Confirm full enum and transition rules. |
| discipline badge | 0 normal, 1 yellow, 2 orange, 3+ red; discharged takes visual precedence | computed member summary/filter | Treat as presentation derived from active penalty count unless legacy backend proves otherwise. |
| `getPenaltyTypes` | `{id,name}` list | `GET /api/v1/penalty-types` | Preserve historical PT identifier in `legacy_id`; generate stable new `type_id`. |
| `savePenaltyType` / `deletePenaltyType` | Name or ID plus client `updaterId` | POST/DELETE penalty types | Actor comes from JWT. Confirm deletion behavior when referenced by penalties. |
| `addPenalty` | Police ID, action name, reason, duration, dates/months, base64 image and client `punisherId` | `POST /api/v1/penalties` | Resolve member/type IDs server-side, validate evidence separately, and derive actor from JWT. |
| duration selector | `ถาวร`, `ระบุเดือน`, `ระบุวัน` | typed `permanent`, `months`, `date_range` | Confirm inclusivity, timezone, start defaults, month arithmetic, and expiry boundary from source/data. |
| profile penalty display | action, start/expiry dates, reason, image URL | penalty response DTO | Active/expired/pardoned filtering is unknown. Evidence should move to controlled object storage or signed URLs. |
| penalty count | shown as “yellow cards”; filter maps `3` to 3+ | stored reconciliation field plus calculated source | Required semantics say active only. Define permanent, expiry, and pardon calculation before migration. |
| pardon | No frontend action found | `POST /api/v1/penalties/:id/pardon` | Required new/legacy capability, but behavior is unconfirmed. Store actor, reason, and timestamp; never delete history. |
| `getPenaltyCatalog` | `{id,category,name,description,fine,jail}` | `GET /api/v1/penalty-rules` | `fine` and `jail` accept numeric or arbitrary text in UI; normalization needs source/data profiling. |
| `savePenaltyRule` / `deletePenaltyRule` | Rule plus client `updaterId` and `updaterRole` | POST/PATCH/DELETE penalty rules | Enforce Admin/Owner on server; discard claimed role and actor. |
| `getUsersList` | Discord/Police ID, name, role | `GET /api/v1/users` | Determine whether old identifier column mixes identity types before migration. |
| `updateUserRole` | Target Discord ID, new role, claimed requester role/ID | `PATCH /api/v1/users/:id/role` | Central policy must prevent privilege escalation, unsafe peer/superior edits, self-promotion, and last-Owner removal. |
| roles in UI | Owner, Screener, Admin, Guest | centralized RBAC policy | Owner alone can select Screener in UI; Admin/Owner can edit catalog. All other permissions are unknown. |
| `getAuditLogs` | date, admin, free-text details | `GET /api/v1/audit-logs` | Generate immutable structured audit records on the server; retain legacy text as migration description/provenance. |
| departments/unit | Not found in current frontend | metadata and member fields | Required by brief but default values/lookup source are unknown. |

## Legacy data to MongoDB mapping

Exact sheet headers are unknown. This is a target mapping, not proof of legacy columns.

| Target collection | Target identity and key fields | Expected legacy source | Transformation/validation |
| --- | --- | --- | --- |
| `users` | `user_id`, unique `discord_id`, display name, role, timestamps | user/role sheet (unknown) | Reject mixed Police-ID/Discord-ID ambiguity; normalize only the four confirmed roles; manually resolve duplicates. |
| `police_members` | `member_id`, unique `police_id`, generation, full name, active penalty count, employment status, department, unit | roster sheet (unknown) | Generate stable IDs; trim but do not silently change Police IDs; validate generation/status; compute count from migrated penalties after load. |
| `name_history` | `history_id`, member/Police IDs, old/new name, generation, actor, time | name-history sheet if present | Link through Police ID, parse Bangkok legacy times explicitly, flag orphan and no-op rows. |
| `penalties` | `penalty_id`, member/type IDs, reason, typed duration, dates, evidence, pardon, actor, time | penalty sheet and possibly Drive links | Preserve original row ID in migration provenance; parse each duration variant; never infer invalid end dates; flag orphan members/types. |
| `penalty_types` | `type_id`, optional `legacy_id`, unique name | type/config sheet | Preserve PT identifiers; normalize whitespace; resolve duplicate names without losing references. |
| `penalty_catalog` | unique `rule_id`, name, category, fine, jail, description | rule/catalog sheet | Preserve confirmed legacy rule IDs; retain raw fine/jail text until normalization policy is approved. |
| `audit_logs` | `audit_id`, actor, action, resource type/ID, description, UTC time | audit sheet | Legacy free text may not be reliably parseable. Import it as immutable historical description with provenance rather than fabricating structured actions. |

## Migration process (Phase 6)

1. Obtain and checksum the Apps Script source and read-only exports for every sheet/config source.
2. Build a header/version inventory; fail closed on unknown schema variants.
3. Dry-run parses every row without writes and emits counts, duplicates, invalid dates/enums, ambiguous identities, and orphan references.
4. Resolve blocking issues with an explicit mapping file; do not mutate the source export.
5. Import reference data, users, members, types/catalog, penalties/history, then audit history using idempotent upserts keyed by migration source IDs.
6. Recalculate every member's active penalty count from normalized penalties and report discrepancies against the legacy value.
7. Validate collection counts, referential links, sampled profiles, role assignments, and date boundaries.
8. Cut over only after signed reconciliation; retain encrypted, access-controlled source snapshots per retention policy.

Migration tooling must support `--dry-run`, an explicit target database, resumable batches, deterministic output, and a machine-readable reconciliation report. It must refuse production writes without a separate explicit confirmation mechanism.

## Legacy data import tool (`cmd/import-legacy`)

The eight Google Sheets exports (Users, PoliceMembers, NameHistory, PenaltyTypes, Penalties, PenaltyCatalog, Announcements, AuditLogs) were loaded into `oig_dev` on 2026-11-30 with:

```bash
go run ./cmd/import-legacy -dir <folder with the CSV exports>            # dry run, writes nothing
go run ./cmd/import-legacy -dir <folder with the CSV exports> -confirm   # import
```

The exports contain real personal data (Discord IDs, game licence identifiers, evidence links) and must stay outside the repository. The tool refuses to run unless `APP_ENV` is `development` or `test`, never overwrites a document that already exists, derives every ID from the row content (so a re-run skips what was imported), and finishes by recalculating the penalty counts and comparing them with the sheet's own `Yellow_Card_Status` and `TotalPenalties`. The 2026-11-30 run matched all 883 members.

Result: 9 users, 883 members, 195 name changes, 11 penalty types, 173 penalties, 48 catalog rules, 2 announcements and 549 legacy audit entries (plus one summary entry written by the import itself).

Assumptions made, each open to correction:

- **Roster names have no rank.** `PoliceMembers` has no rank column and names were stripped of ranks in the legacy system on 28/10/2026, so imported members have an empty rank. Ranks only appear inside `Users.Name`, which is kept as the display name.
- **Times** in the sheets are Bangkok local time and are stored as UTC.
- **Penalty types** keep the legacy name-based behavior (`behavior_set` is false) until an administrator configures them. `ทดสอบ` was created in the legacy app on the day of the export and was imported with the rest.
- **`ทำเอกสาร` is treated as `ทำงานเอกสาร`.** The audit log shows the first was deleted and the second added one minute later; six older penalties still use the first spelling and now reference the second.
- **Fine amounts** are read from `เปรียบเทียบปรับ ($N)` in the action text; the first amount is kept if several appear.
- **Pardons**: the sheet only records `อภัยโทษ (reason)`. The pardon time and actor are taken from the matching `PARDON_PENALTY` audit entry (all 8 matched); the reason `-` is stored as empty.
- **The one `ระบุเดือน` penalty** (a pardoned yellow card) has no month count or end date in the sheet, so none is stored.
- **Penalty and name-history authors** come from `Punisher_Discord_ID` (name changes are matched to the audit log within 5 seconds); where unknown the actor is `legacy_import`. Discord IDs with no user are stored as `legacy:<discord id>`.
- **Evidence** images stay on Google as external https links (`legacy_evidence_url`). They are not downloaded or copied into the evidence store, and they work only while the original sharing stays public.
- **Legacy audit entries** keep their free text and get the action `legacy.<ORIGINAL_ACTION>`; they are not parsed into structured resources.
- **Imported Owners/Admins/Screeners** keep their sheet roles and log in through Discord with their own IDs. Deleted members and soft-deleted history are not in the sheets and were not recreated.

## Security gaps observed in the frontend

1. Police-ID-only login provides no authentication.
2. OAuth has no visible `state` validation and sends a client-controlled redirect URI to the backend; PKCE is also absent.
3. User identity, authorization flag, and role are stored in editable local storage without a signed server session.
4. Role changes and catalog mutations submit `requesterRole`, `requesterId`, `updaterRole`, `updaterId`, or `punisherId` from the browser.
5. The UI hides controls by role, which is not an authorization boundary.
6. The Apps Script endpoint is hard-coded and the error message directs operators to expose it to “everyone.”
7. API values are inserted with `innerHTML`, including names, audit text, rule text, and URLs, creating stored/reflected XSS risk if data is not perfectly sanitized.
8. Evidence images are read fully into base64 with no visible size, content, dimension, or malware controls.
9. OAuth codes and Police IDs enter the browser URL. The code is removed from history after load, but may still reach server/access logs and referrers before replacement.
10. Logout only removes local storage; it does not revoke a server session.
11. The generic RPC transport always uses POST and has no visible CSRF, rate-limit, request-size, or replay defenses.
12. Frontend errors can surface backend-provided messages directly, risking internal-detail disclosure.

Whether the missing Apps Script mitigates any of these problems is unknown. The new backend must not depend on frontend behavior for security.

## Unresolved business questions

1. (Script reviewed; sheet column order is known: Users `[discordId,name,role,policeId,gen]`, PoliceMembers `[gen,policeId,fullName,penaltyCount,empStatus,department,unit,totalPenalties]`, Penalties `[policeId,action,type,reason,imageUrls,start,expiry,punisher]`, NameHistory `[policeId,oldName,newName,gen,date]`.) A redacted export is still needed for data profiling and the Phase 6 dry run.
2. What is the complete RBAC action matrix? Can Admin manage Admin or Guest, can Owner change self, who can manage Screener, and how is the first/last Owner protected?
3. Are Police IDs mutable? Can a Police ID be reused after deletion, and should member deletion be soft delete for audit retention?
4. What are the complete employment status values and allowed transitions? What defaults apply to department and unit?
5. Is bulk member creation atomic, or should valid rows succeed with row-level errors?
6. For month penalties, what is the start instant and calendar-month rule? For date ranges, is the end date inclusive, and which Bangkok boundary makes a penalty expire?
7. Does an expired or pardoned penalty cease contributing immediately? Can a pardon be reversed? Is a reason required?
8. How were penalty counts maintained, and are there known mismatches? Are multiple penalties ever equivalent to more than one “card”?
9. What do free-text/non-numeric fine and jail values mean? What currency and numeric precision are required?
10. What happens when a referenced penalty type or catalog rule is deleted—restrict, archive, or snapshot display values?
11. What retention rules apply to evidence images, and may legacy Drive URLs be migrated? (Storage and access are decided: see "Evidence images on Google Drive (decision)".)
12. What are the required audit retention, visibility, and redaction policies?
13. What frontend origin(s), token transport (Authorization header versus secure cookie), session duration, and logout-all requirements apply in production?

### Configurable system permissions

The Go policy supplies the defaults for Admin and Screener. The requested settings allow Owner to change operational grants by role. Guest remains suspended, Owner retains all grants, and the existing user-role hierarchy still applies. These are rules for the Go application. The legacy Apps Script source is unavailable for confirming any equivalent configuration.

## Organisation badges, departments and units

Added at the project owner's request; the legacy Apps Script source is unavailable, so none of this is confirmed against it.

- The department list now has five defaults, shown in this order: นครบาล - Metropolitant, กองบินตำรวจ, กองบังคับการศึกษา - P.E.D, เชอร์รีฟ - Sheriff, สำนักงานสอบสวนกลาง - F.I.B. Departments already stored on members are appended alphabetically. The `-` placeholder is never listed as a department.
- Units remain free text in storage. The add-member, edit-profile and roster-filter forms offer DOA, Detective, Paramedic, S.W.A.T and จเรตำรวจ. Other stored values, such as the imported `ผู้บัญชาการตำรวจ`, are kept as an extra option so saving never erases them.
- `GET /api/v1/members?unitFilter=` ignores case, dots and spaces and matches each comma- or slash-separated entry, so `DOA` also finds the imported `D.O.A` and `D.O.A.`.
- Emblems are embedded in `index.html` as 96px WebP images, so the frontend still needs no extra files. They are matched by department or unit name with the same dot-insensitive rule.
- Assumption: a member has a single unit when added or edited through the forms. Imported multi-unit text (`A, B`) is still displayed as separate badges.
- The rank, name-prefix, department, and unit lists are now stored in the `option_lists` collection and edited by the Owner in the settings tab (`PATCH /api/v1/options/:kind`). The built-in defaults are the lists the legacy forms offered plus the units and departments above. Each option may carry a small image (PNG/JPEG/WebP data URL, at most 32 KB, resized in the browser); it overrides the built-in emblems in selects and roster rows. The roster's generation-range filter choices (default 1-50, 51-100, 101-200, 201+; not in the legacy script) are a fifth Owner-editable list, `generationRange`, validated as `N`, `min-max` or `min+`. Employment status stays a fixed set of three built-ins, see “Extra employment statuses (decision)” below.
- Member writes do not validate against these lists, so legacy free-text values (for example `ผู้บัญชาการตำรวจ`) remain valid and are kept when a member is edited.
- **Assumption (owner request):** a newly registered member's generation (รุ่น) is at most three digits and the Police ID is exactly six digits. Imported members keep their shorter legacy values and remain editable, so the rule applies to registration only.

## Closing user accounts (decision)

The Owner asked for a way to remove people who should no longer have access. Accounts are **closed, not deleted** (`deactivated_at`): audit records reference users by ID and must keep showing names. Closing is Owner-only, ends sign-in and existing sessions (token version bump), and clears the Police ID, password hash and Passkey so the Police ID can be assigned to someone else. The Discord ID, display name and record stay. Owner accounts and the caller's own account cannot be closed. Re-adding the same Discord ID, or the explicit reactivate action, reopens the same record as Guest by default (credentials are never restored); only an Owner may reopen via the add-user form, other roles get a conflict. Closed accounts are still returned by `GET /users` with `deactivatedAt` so the UI can list them separately. Closing and reopening each write an audit record (`user.deactivated`, `user.reactivated`). Assumption: legacy had no such concept, so this is a new rule rather than a migrated one.

## Audit log retention (decision)

The Owner chose to expire audit logs after 365 days (`AUDIT_RETENTION_DAYS`, MongoDB TTL index on `created_at`) to bound storage, instead of the earlier "retain forever" assumption. This is a deliberate exception to treating audit records as permanent: older who-did-what history, including imported legacy audit entries, cannot be recovered after expiry. Setting `AUDIT_RETENTION_DAYS=0` restores indefinite retention and drops the TTL index on the next start.

## Extra employment statuses (decision)

The Owner asked to manage the employment status choices like the other form lists. The three built-ins (`รับราชการ`, `พักราชการ`, `ปลดราชการ`) stay fixed because penalties (automatic suspension), the retire/restore buttons, roster colours and the filter depend on them. The Owner can add extra statuses in the form-options settings (`employmentStatus` option list, appended after the built-ins), each flagged `ends` (ends service, such as ลาออก/เกษียณ) or not (still working, such as ฝึกงาน). The flag decides the colour, whether the restore button is offered and whether a penalty may auto-suspend the member. A status still held by any member cannot be removed or renamed, so no member is left with a value the system no longer knows; its `ends` type can still be changed. Member writes now validate the status against the built-ins and the added statuses. Legacy values already stored are untouched.

The discipline level (สถานะวินัย) is **not** a list: it is derived from the number of active yellow cards (0, 1, 2, 3 or more) and the three-card serious-warning rule, so adding or deleting levels would break those rules. Only its four display names can be changed by the Owner (`disciplineLevel` option list, always exactly four names by position, no images); the card icons and colours are fixed so a colour always matches its meaning. The names are shown in the roster filter and badges, not in penalty type names, rules or the manual. Assumption: the legacy script had no configurable statuses, so this is a new rule rather than a migrated one.

## Evidence images on Google Drive (decision)

A penalty needs at least one and at most ten evidence images (the legacy form allowed any number). Each is validated by content (JPEG, PNG or WebP, at most `EVIDENCE_MAX_BYTES`) before anything is stored, and if one image of a request is refused or the penalty cannot be saved, the images already stored for that request are removed. New penalties keep their images in a `evidence` list (`id`, `path`, `type`, `name`); penalties recorded earlier keep their single image in the old `evidence_*` fields and are read through the same code path (`Penalty.EvidenceFiles`), so nothing has to be migrated.

The owner asked for new evidence to be kept on Google Drive instead of the server disk. When `GOOGLE_DRIVE_FOLDER_ID`, `GOOGLE_DRIVE_CLIENT_ID`, `GOOGLE_DRIVE_CLIENT_SECRET` and `GOOGLE_DRIVE_REFRESH_TOKEN` are all set, new images are uploaded into that folder and the stored path is `gdrive:<fileId>`; without them the local disk is used as before. Old local files stay readable, so the persistent disk must stay attached on Render. The system shares nothing itself: the API downloads files with its own credentials and serves them through `/api/v1/evidence/:id` after the usual authorization, instead of the public links the legacy app used. Correction (2026-12-04): this does not make the files private. They inherit the folder's sharing, so whoever can open the folder bypasses the role rules; the folder should be dedicated and restricted. The production folder is a shared folder, and its sharing settings have not been confirmed.

Assumptions and limits: (1) credentials are an OAuth refresh token of the Google account that owns the folder, not a service account, because a service account has no storage quota in a personal Drive; the token should be created with the Drive scope that can write into an existing folder, and the OAuth consent screen must be published (a project left in "Testing" expires the token after 7 days). (2) Old local images are not copied to Drive. (3) Deleting a penalty is not offered, so Drive files are only removed when a request fails part way. (4) This was tested against a local imitation of the Drive API, not against Google itself; the first upload on the real folder is the real test, and the startup log says whether the folder is reachable. Setup steps are in [google-drive-evidence.md](google-drive-evidence.md).

## Announcement images (decision)

The legacy announcement form took only image links, which break when the host removes the file or the link expires. The Owner asked for uploads like the evidence form. Announcements now accept up to 10 images in total, uploaded files and links mixed; links keep working unchanged, so existing announcements need no migration. Uploaded files use the same storage as evidence (disk, or the Google Drive folder) and are served through the API to everyone who may read announcements, not only to people with `evidence:read`, because the home board is meant for all signed-in staff. Deleting an announcement removes its uploaded files; failed uploads leave nothing behind. The option-list icons (rank, unit, department) stay stored in MongoDB: they are at most 32 KB each and are needed on every form, so serving them from Drive would add a Google call per icon.

## Timed suspension (decision)

The Owner asked that a suspension follow the period chosen on the penalty and that the member return to normal when it ends. Previously the status was set when the penalty was recorded and never restored. Now: permanent lasts until pardoned; months and date ranges restore the earlier status at the end; a future start date applies on that date; a period already over does not suspend; overlapping suspensions hold until the last one ends. Only suspensions set by a penalty are restored (`suspended_from` on the member); a manual status change removes that marker. The check runs when member data is read, so there is no background job and the audit time is the time of that read.

Limits and open questions: (1) members suspended before this change carry no marker and must be restored by hand, because a manual suspension cannot be told apart from a penalty one. (2) One penalty record has one duration, so when several types are recorded together the longest one also applies to the suspension. (3) Month arithmetic overflows short months (31 January + 1 month ends 3 March).

## Temporary passwords (decision)

Owners asked for a way to give a newly added user a first password that expires, which the user then replaces themselves (and for users who cannot reach Discord, for example while Discord rate-limits the host). Assumption: legacy had no such feature, so this is a new rule rather than a migrated one.

- Owner only (`POST /users/:id/temporary-password`). The server generates the password (12 characters from an unambiguous alphabet), returns it once, and stores only the Argon2id hash plus `password_expires_at` (now + 7 days).
- Target must be an active account with a linked Police ID and a role other than Guest or Owner, and not the caller. Any earlier password is replaced and the account's token version is bumped, so open sessions end. This is a reset, not an addition.
- Sign-in with an expired temporary password fails like a wrong password; it also cannot be used as the `currentPassword` when changing. Choosing a new password clears the expiry, so the user's own password never expires. Linking or removing a Police ID and closing the account clear the temporary password as they clear other credentials.
- Audit `user.temporary_password_issued` records who issued it, for whom and until when, never the password.
- Unresolved: there is no forced change on first sign-in; the user is only reminded in the account page. Re-issue is allowed at any time and replaces the previous temporary password.

## Passkey removal (decision)

Passkeys are bound to the site's domain and to the device or account that holds them, so one that was registered elsewhere (for example on `localhost` or another host) or lost with a device cannot be used. Until now the only way to clear one was to change the user's Police ID, which also clears the password. Assumption: legacy had no Passkeys, so this is a new rule rather than a migrated one.

- A signed-in user can delete their own Passkey (`POST /auth/passkey/remove`). An account with a password must supply it, so a borrowed or left-open session cannot swap the Passkey; an account without one can delete directly. Other sessions end (token version bump) and the current session is refreshed.
- An Owner can delete another user's Passkey (`DELETE /users/:id/passkey`) without touching the Police ID or password. Not for Owner accounts or the caller's own account, which use the self-service removal. The target's sessions end.
- Audit `auth.passkey_removed` and `user.passkey_reset`. Registering a new Passkey is unchanged.
