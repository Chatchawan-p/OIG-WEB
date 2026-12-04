# OIG Police Management API

Production-oriented Go REST backend for migrating the OIG Police Management System away from Google Apps Script and Google Sheets. It implements Discord OAuth2, Police ID login with a password or Passkey, JWT authorization, members, disciplinary penalties, catalog administration, users/RBAC, audit logs, metadata, and protected evidence storage.

## Requirements

- Go 1.26+
- MongoDB 7 (local compose configuration provided)
- Docker with Compose (optional)

## Local configuration

```sh
cp .env.example .env
# Replace all placeholder secrets and Discord values.
set -a
source .env
set +a
```

The process validates all required configuration at startup. `JWT_SECRET` must be at least 32 characters, example placeholders are rejected, CORS accepts exact origins only, and evidence defaults to a private `data/evidence` directory. Do not commit `.env`.

Users are deliberately not self-registered. At least one Owner with a Discord ID must be provisioned through the migration process or an audited administrative database procedure before login can succeed.

## Run

With a local MongoDB:

```sh
make run
```

With Docker Compose:

```sh
cp .env.example .env
# Edit .env first.
make docker-up
```

The API listens on `http://localhost:8080` by default.

## Police ID and password login

1. In **ตั้งค่าระบบ** → **จัดการยศผู้ใช้งาน**, an Owner can add a user with a Discord ID, role, optional display name, and optional Police ID. An Owner can link an existing account from its Police ID column. The user signs in through Discord for the first time.
2. In **ตั้งค่าระบบ**, select **ตั้งรหัสผ่าน**, choose a password, and confirm it. Use 1–128 characters for `oig_test` in development or test mode. Other configurations require 8–128 characters.
3. At subsequent sign-ins, enter the Police ID and password. Use **เปลี่ยนรหัสผ่าน** with the current password to change it.

If an account holder forgets their password, they can still sign in through Discord. An Owner can clear and relink the Police ID to allow a new password. Clearing or changing the link also clears any enrolled Passkey and revokes existing sessions.

## Police ID and Passkey login

1. Sign in through Discord. In **ตั้งค่าระบบ**, an Owner links a Police ID to the existing account under **จัดการยศผู้ใช้งาน**. Treat the input as a string so leading zeros are preserved.
2. The account holder opens **ตั้งค่าระบบ** → **ลงทะเบียน Passkey** and confirms with their device.
3. At subsequent sign-ins, enter the linked Police ID and use **เข้าสู่ระบบด้วย Passkey**. The device prompts for verification. One Passkey can be active per account. To reset it, an Owner can remove the link and assign the Police ID again after confirming the account. Changing or removing an existing link clears the password and Passkey and revokes current sessions.

Use the same web origin for enrollment and login, and include it in `CORS_ALLOWED_ORIGINS`. The Passkey origin defaults to the scheme and host of `DISCORD_REDIRECT_URI`. Set `PASSKEY_ORIGIN` to the exact frontend origin if it differs. Use HTTPS or HTTP on `localhost` for local development.

## Implemented endpoints

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/health` | Process liveness; does not depend on MongoDB |
| GET | `/ready` | Readiness; checks the MongoDB primary |
| GET | `/swagger/index.html` | Swagger UI when `SWAGGER_ENABLED=true` |
| GET/POST/PATCH | `/api/v1/auth/...` | Discord, password and Passkey login, settings, current user, logout/revocation |
| PATCH | `/api/v1/users/:id/police-id` | Owner links or clears the Police ID used for login |
| GET/POST/PATCH/DELETE | `/api/v1/members...` | Member search, profile, bulk CRUD, status, disciplinary summary |
| GET/POST/PATCH/DELETE | `/api/v1/penalty-types...` | Penalty types and their configurable behavior |
| GET/POST | `/api/v1/penalties...` | Multipart penalty creation, details, pardon |
| GET | `/api/v1/evidence/:id` | Authorized evidence image retrieval |
| GET/POST/PATCH/DELETE | `/api/v1/penalty-rules...` | Penalty catalog |
| GET/POST/PATCH | `/api/v1/users...` | User list, add by Discord ID, hierarchical role changes |
| GET/PATCH | `/api/v1/role-permissions...` | View and configure system role permissions |
| GET | `/api/v1/audit-logs` | Paginated immutable audit records |
| GET/POST/DELETE | `/api/v1/announcements...` | Home-board announcements (Owner writes by default) |
| GET | `/api/v1/metadata/departments` | Default plus stored department options |

Every JSON response uses the documented `{status,message,data}` or `{status,message,error}` envelope. Evidence retrieval returns image bytes. See [docs/api-contract.md](docs/api-contract.md) and generated Swagger for complete route schemas.

## Development commands

```sh
make fmt       # format Go source
make swagger   # regenerate docs/docs.go and OpenAPI files
make test      # go test ./...
TEST_MONGO_URI=mongodb://localhost:27017 make test-integration
make vet       # go vet ./...
make build     # build bin/oig-api
make test-web  # node --test tests/ (frontend tests; needs Node 20+)
make verify    # Go tests, vet, build, and frontend tests
node scripts/build-manual.mjs   # rebuild manual/ (HTML + PDF) from docs/user-manual.md; see the script header
```

## Documentation

- [User manual (Thai)](docs/user-manual.md)
- [Architecture](docs/architecture.md)
- [Proposed API contract](docs/api-contract.md)
- [Legacy feature and migration mapping](docs/legacy-migration.md)
- [Frontend/API mapping](docs/frontend-api-mapping.md)
- [Frontend integration guide](docs/frontend-integration.md)

## Open items

- The Apps Script source was reviewed and its rules are recorded in [docs/legacy-migration.md](docs/legacy-migration.md), including the deliberate deviations. The script is not committed because it embeds a Discord client secret and production identifiers; commit a redacted copy as `legacy/google-apps-script.js` and rotate that secret.
- The Sheets exports were imported into `oig_dev` with `cmd/import-legacy` (see [docs/legacy-migration.md](docs/legacy-migration.md#legacy-data-import-tool-cmdimport-legacy)); keep the CSV files outside the repository.
- Penalty evidence (1 to 10 images per penalty) is stored on the server's disk (`EVIDENCE_STORAGE_PATH`), or in a Google Drive folder when the `GOOGLE_DRIVE_*` settings are set (files inherit that folder's sharing, so keep it restricted; see [docs/google-drive-evidence.md](docs/google-drive-evidence.md)). On Render the persistent disk declared in `render.yaml` is still needed for images saved before Drive was enabled; without a disk they are lost on every deploy.
- The user manual has no screenshots yet.
