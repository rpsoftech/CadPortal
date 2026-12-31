# CLAUDE.md — Internal Jewelry CAD Vault & Product Management Portal

## What this is
Internal manufacturing catalog, CAD/CAM file vault, and dynamic Job-Bag spec generator.
**Out of scope:** public storefront, customer payments, live spot-gold pricing. Don't build or suggest these.
**In scope since Dec 2026 (owner's decision):** exhibitions with a visitor CRM (customer list, visitor form, exhibition orders, WhatsApp order slips). Exhibition orders record what a visitor asked for; they carry no prices and take no payments.

## Environment
- **Go 1.23+**, **Angular CLI 22** (needs Node 22.22.3+ or 24.15+), and **Docker** are installed locally.
- **Local dev/test DB:** run Postgres 18 (alpine) in Docker (see `docker-compose.yml`). All automated tests run against this.
- **Shared testing Postgres on the server:** reached via `TEST_SERVER_DATABASE_URL` in `.env` (never commit credentials).
  - Read-only checks are fine. **Ask before** running migrations, seeds, `DROP`, `TRUNCATE`, or bulk writes against it.
- Secrets live in `.env` (gitignored); keep `.env.example` up to date.

## Repo layout
```
backend/            Go service (Gin, pgx, sqlc, golang-migrate)
  migrations/       000001_init_schema, 000002_seed_masters (up/down)
  internal/         handlers, services, db (sqlc output), storage (S3/R2)
frontend/           Angular 22 app (standalone components, Signals, zoneless, Vitest); package manager: Yarn 4 (`yarn.lock`, release pinned via `.yarnrc.yml`)
docker-compose.yml  Postgres 18 for local dev
docker-compose.prod.yml  production-style stack: db + api + web (nginx); images from backend/Dockerfile and frontend/Dockerfile
docker-compose.images.yml  overlay for prod: run the published ghcr.io images instead of building (see README, Releases)
deploy/             Caddyfile.example: TLS reverse proxy for going live
scripts/            backup.sh, restore.sh, deploy.sh, e2e.sh, ratelimit_test.sh, multi_instance_test.sh, backup_service_test.sh, deploy_test.sh and their tests (run in CI)
backend/cmd/backup  the backup service (own image, target `backup`): nightly encrypted database dump + incremental copy of files to a second bucket
```

## Stack decisions
- **Backend:** Gin REST API, `pgx/v5` + `sqlc`, `golang-migrate`.
- **Money and weights:** use `shopspring/decimal` in Go, never `float64`. Round only when storing (grams to 3 dp, carats to 4 dp).
- **Files:** `crypto/sha256` + `compress/gzip`, streamed (no full file in memory), stored in S3 or Cloudflare R2 behind role-protected presigned URLs.
- **Frontend:** Angular `ReactiveFormsModule` (`FormArray` for stone-seat rows), Signals `computed()` for live BOM math, Angular Material for tables and tag chips (decided; not PrimeNG).

## Domain model
**Taxonomy:** each Master Design has exactly one Category (Rings, Earrings, Pendants, Pendant Sets, Necklaces, Bangles, Bracelets) plus any number of Tags from an admin-controlled pool. The pool is grouped as Audience / Sub-Style / Motif / Attribute.

**Hierarchy:** Master Design (`LR001`) → CAD Variations (`LR001-V1`, `LR001-V2`). Each variation has:
- one base input (volume **or** weight + reference alloy)
- its CAD files
- its stone seats
- a pre-computed weight row per active metal

## Formulas (source of truth)
- Net weight from volume: `net_g = volume_mm3 × SG / 1000`
- Net weight from a reference weight: `net_target = net_ref × (SG_target / SG_ref)`
- Stone weight: `stone_g = total_carats × 0.200` (grams are the unit people enter and read; carats are what is stored; a weight per stone keeps 8 decimals of carats, totals are rounded to 4)
- Gross weight: `gross_g = net_g + total_carats × 0.200`
- Line carats: `stone_count × carats_per_stone`, where `carats_per_stone` comes from `stone_size_matrix(size_mm, stone_code)`

### Stone BOM resolution
- **CAD operator input:** enters only `size_mm` + `stone_count` per seat. A stone code is set only when a seat needs a lock (`locked_stone_code_id`).
- **Catalog cache:** flexible seats use the single `is_default_baseline` stone code (1HD), which gives `baseline_stone_carats` and `baseline_gross_weight_g`.
- **Job-bag / simulate-bom:** the planner picks a stone code. Flexible seats use that code; locked seats keep their own.
- **Missing matrix row:** if a size has no row for the chosen code, return an error that lists the missing (size, code) pairs. Never silently treat it as 0. The `v_seat_matrix_gaps` view finds these gaps ahead of time.

### Test fixtures (must pass)
Volume 200 mm³ gives these net weights:

| Metal | Net weight |
|---|---|
| 22KY (17.75) | 3.550 g |
| 18KY (15.58) | 3.116 g |
| 18KR (15.25) | 3.050 g |

The 2HD pointer values below are for tests only; real values come from Admin.

| Seat | Code | Pointer | Line carats |
|---|---|---|---|
| 24 × 1.10 mm | 2HD | 0.0070 | 0.1680 ct |
| 12 × 1.20 mm | 2HD | 0.0095 | 0.1140 ct |
| 1 × 2.50 mm | 2HD (locked) | 0.0650 | 0.0650 ct |

Expected totals: 37 pcs, 0.3470 ct (0.069 g), and 18KR gross 3.119 g.

## Database
- **Migrations are the schema source of truth.** Never edit an applied migration; add a new numbered one instead.
- **Key constraints already enforced:**
  - the base-input check (NULL-safe)
  - unique SHA-256 checksums, separately for 3dm and stl
  - only one default input metal and one default baseline stone code
  - a locked seat must match a `stone_size_matrix` row (composite FK, `ON DELETE SET NULL (locked_stone_code_id)`)
  - `updated_at` triggers
- **Weight cache rebuild:** `variation_metal_weights` and the baseline rollups on `cad_variations` must be recalculated whenever any of these change:
  1. a metal's SG
  2. stone matrix carats for the baseline code
  3. which code is the baseline
  4. a variation's base input or seats (do this one synchronously, in the same transaction)
- **Recalc jobs:** 1–3 enqueue a row in `weight_recalc_jobs`. A worker claims it with `FOR UPDATE SKIP LOCKED` and holds `pg_advisory_xact_lock` while running, so two recalcs never interleave. The full rebuild is set-based (two reads, three bulk writes, one transaction; the same Go math as the single-variation path, tested equal). Several API instances may run: see README, "Running more than one API instance".

## API (v1)
| Group | Endpoints |
|---|---|
| Audit log | `GET /api/v1/audit` (admin; filters `action` prefix, `user_id`, `from`, `to`; paging with `X-Total-Count`) |
| Auth & users | `POST /api/v1/auth/login`, `GET /api/v1/auth/me`, `POST /api/v1/auth/logout` (ends the login on the server), `POST /api/v1/auth/change-password`, `GET /api/v1/auth/config`, `POST /api/v1/auth/forgot-password` (public; same answer for every address), `POST /api/v1/auth/reset-password` (public; one-time token), `POST /api/v1/users/:id/reset-link` (admin; one-hour link, shown once), `GET/POST /api/v1/users`, `PUT /api/v1/users/:id`, `POST /api/v1/users/:id/password` |
| Masters | `GET /api/v1/masters/setup-status` (admin; what master data is still missing), `GET /api/v1/masters/export` (admin; zip of CSVs: alloys, stone codes, stone matrix, categories, tags), `GET/POST/PUT /api/v1/masters/categories[/:id]` (a prefix change restarts numbering for new designs), `GET/POST/PUT /api/v1/masters/tags[/:id]`, `GET/POST /api/v1/masters/metals`, `PUT /api/v1/masters/metals/:id`, `GET/POST /api/v1/masters/stone-codes`, `PUT /api/v1/masters/stone-codes/:id`, `GET/PUT/DELETE /api/v1/masters/stone-matrix`, `GET /api/v1/masters/matrix-gaps`, `GET /api/v1/masters/recalc-status` (writes admin only) |
| Brand | `GET /api/v1/brand`, `GET /api/v1/brand/manifest.webmanifest`, `GET /api/v1/brand/images/:name` (public: names, colours, pictures, app icons), `PUT/DELETE /api/v1/settings/brand/:kind` (admin; `paper`, `logo`, `mark`, `icon`); names, colours and order prefixes go through `PUT /api/v1/settings` |
| Undo | `GET /api/v1/trash` (editor; deleted designs, deleted variations and removed files), `POST /api/v1/trash/files/:id/restore`, `POST /api/v1/designs/:id/restore`, `POST /api/v1/variations/:id/restore` (refused while its design is deleted). Removed or replaced files and deleted variations are kept `DELETED_FILE_RETENTION_DAYS` (default 30) before an hourly purge deletes them (0 = at once). A deleted variation is a soft delete (`cad_variations.deleted_at`): hidden everywhere, code and CAD checksums stay reserved until purged |
| Designs | `POST/GET /api/v1/designs` (POST takes no code: it is assigned; `q` text search, `limit`/`offset` paging, total in `X-Total-Count`), `GET /api/v1/designs/:code`, `PUT/DELETE /api/v1/designs/:id` (soft delete; the code stays reserved), `POST /api/v1/designs/:id/duplicate` (editor; body `name?`, `variation_ids?` default all live, `copy_tags` default true; new design with the next automatic code, variations with the same base input and seats, never CAD files or photos; one transaction), `POST /api/v1/designs/import` (admin/designer; bulk create from CSV rows, all-or-nothing, `dry_run` validates only; never changes existing designs) |
| Variations & CAD vault | `POST /api/v1/designs/:id/variations`, `POST /api/v1/variations/:id/upload-cad`, `POST /api/v1/variations/:id/clone-seats`, `PUT /api/v1/variations/:id/seats`, `DELETE /api/v1/variations/:id`, `GET /api/v1/variations/:id/download`, `POST /api/v1/designs/:id/media` (editor; multipart `file`, optional `variation_id` BEFORE it; photo or video, max 5 per design or variation), `DELETE /api/v1/media/:id`, `PUT /api/v1/media/:id/cover` (media arrive with `GET /api/v1/designs/:code`), `DELETE /api/v1/variations/:id/cad?kind=3dm\|stl` (frees the checksum) |
| Backups | `GET /api/v1/backups` (admin; run history, stored dumps when the portal has a read-only token for the backup bucket), `POST /api/v1/backups/run` (admin; "Back up now": queues one request for the backup service, 409 if one is waiting or running), `GET /api/v1/backups/download?key=` (admin, audited; signed link to one encrypted dump, dumps only) |
| Order ZIP | `GET /api/v1/orders/:id/download?files=stl\|3dm\|stl,3dm` and `GET /api/v1/orders/:id/package?files=...` (any role; the CAD files recorded in the order snapshot, hash-checked, as one ZIP; the package adds the job-bag PDF of all lines and a summary CSV; `MANIFEST.csv` has order/metal/stone/quantity and `current_file` = same/changed/removed/variation-gone; same caps and one-running-download limit as the CAD ZIP; audited `order.download`), `.../download/link` and `.../package/link` (estimate with `changed` plus a 2-minute signed `url`), `GET /api/v1/downloads/order-zip/file?ticket=` |
| CAD ZIP | `POST /api/v1/downloads/cad-zip` (any role; body `variation_ids?`, `design_ids?`, `kinds` `["stl"\|"3dm"]`; streams one ZIP of the original files plus `MANIFEST.csv`; 413 over `CAD_ZIP_MAX_FILES`/`CAD_ZIP_MAX_MB`, 429 while the same user has one running, audited `download.cad_zip`), `POST /api/v1/downloads/cad-zip/link` (same body; returns files/bytes/missing and a 2-minute signed `url`), `GET /api/v1/downloads/cad-zip/file?ticket=` (the link a browser opens; no bearer token) |
| Costing sheets | `POST /api/v1/costing-sheets` (admin/designer; computes and stores a snapshot), `GET /api/v1/costing-sheets` (newest first, `limit`/`offset`, `X-Total-Count`), `GET/DELETE /api/v1/costing-sheets/:id` (delete: admin or the creator), `GET /api/v1/costing-sheets/:id/csv` (the stored CSV, audited), `POST /api/v1/costing-sheets/:id/recost` (new sheet with current masters + difference), `POST /api/v1/exports/costing-preview` |
| Orders | `POST/GET /api/v1/orders`, `GET/PUT /api/v1/orders/:id`, `PUT /api/v1/orders/:id/lines` (draft only), `POST /api/v1/orders/:id/status` (draft -> placed -> in_production -> done, or cancelled; history of who/when), `POST /api/v1/orders/:id/clone` (re-snapshot + diff), `GET /api/v1/orders/:id/live` (each line vs the catalog today: unchanged / changed with the fields / unavailable with the reason; read only, any role), `GET /api/v1/orders/:id/summary.pdf`, `GET /api/v1/orders/:id/job-bags.pdf?per_piece=`, `GET /api/v1/orders/:id/csv`, `GET /api/v1/exports/orders-csv` (any role), `POST /api/v1/orders/:id/costing` and `GET /api/v1/orders/:id/costing-sheets` (admin/designer), Read: any role; write: admin/designer. Lines are immutable snapshots; missing stone data is a 422 listing the variations; storage keys never reach the client |
| Billing (estimate slips) | `POST/GET /api/v1/billing/docs` (`client_ref` makes a resend safe), `GET/PUT /api/v1/billing/docs/:id` (PUT needs `updated_at`), `POST /api/v1/billing/docs/:id/status` (cancel and bring back, never delete; needs `updated_at`), `GET /api/v1/billing/docs/:id/slip.pdf`, `GET /api/v1/billing/items`, `GET /api/v1/billing/stock` (opening + purchases - bills per item; admin and designer only). Admin and designer; reception for bills (`sale`) only |
| BOM & exports | `GET /api/v1/variations/:id/simulate-bom?code=2HD`, `POST /api/v1/exports/job-bag-pdf`, `POST /api/v1/exports/job-bags-pdf` (many bags, one PDF; max 200; `items` and/or `design_ids`, shared `metal_code`/`stone_code`; 422 lists every variation with missing stone data, `skip_incomplete` prints the rest and lists the skipped in `X-Skipped` and on a last page), `POST /api/v1/exports/costing-csv` (also several designs/variations at once: `design_ids`/`variation_ids`, max 500, all-or-nothing unless `skip_incomplete`), `GET /api/v1/exports/designs-csv` (any role; the import format, no wastage or rates) |

`GET /api/v1/designs` filter parameters: `category_id`, `tag_ids[]`, `metal_code`, `min_net_wt`, `max_net_wt`, `min_gross_wt`, `max_gross_wt`, `max_stone_cts`, `stone_code` (default baseline; stone figures and gross range are computed on the fly for it), `min_stone_pct`, `max_stone_pct` (percent of gross, 0..100, 2 dp, need `metal_code`), `sort` (`net|gross|stone_pct` + `_asc|_desc`). Each row carries net g, stone g, gross g, stone % for the shown variation, or `stone_status: no_data` + `stone_note` (never 0).

**Uploads:** hash the original bytes (not the gzipped bytes). Reject a duplicate with 409 and name the existing variation. Gzip while streaming to storage.

**Costing CSV:** net gold + wastage %, stone weight (grams and carats) and stone cost, and setting labour (pcs × rate). Stones are priced per piece by default (count × price per pc) per carat (carats × price per ct) or per gram (line grams × price per g, where line grams = unrounded line carats × 0.200), chosen per matrix row (`rate_basis` `pc`/`ct`/`g`; a `g` row must have `rate_per_g`). The CSV's last column `stone_pricing` says how each stone line was priced and the quantity priced. Stone weight in grams is carats × 0.200, shown wherever carats are (BOM lines at 4 dp, totals at 3 dp), including the job-bag PDF.

## Frontend screens
1. **Catalog + filter dashboard:** category, target purity, net/gross weight ranges, tags; cards show net/gross for the selected purity.
2. **CAD upload + stone-seat grid:** base input, 3dm/stl dropzones with SHA status, `FormArray` seat rows, clone seats from another variant.
3. **Design detail:**
   - full weight matrix across all metals
   - BOM simulator with a stone-code selector (live via Signals)
   - job-bag PDF and costing CSV export

## Open decisions (ask, don't guess)
- Which alloy is the default input/reference.
- The specific gravity of 20KY (the alloy does not exist yet; its wastage is decided below).
- Real `stone_size_matrix` values (sizes, sieve, carats, rates), except the STAR price decided below. STAR at 0.90 mm is
  not in the supplier weight list, so it has no row yet.

## Decided
- Wastage % (owner, approximate): 22KY 6, 20KY 5.5, 18KY 6, 18KR 7. An admin enters it under Master data, Alloys. It is
  deliberately not set by a migration: that would also fill every test database and hide the "missing wastage" paths.
- STAR stone price: 0.55 per piece (550 per 1000 pieces) for 1.00 to 1.50 mm; ready to import as
  `docs/imports/cz-stone-weights-star-priced.csv`.
- Storage: Cloudflare R2 in production (bucket `cad-vault`, keys `cad/<design>/<variation>/<id>.<kind>.gz`); local disk (`STORAGE=local`) for development only.
- Design codes are automatic and sequential by default: category prefix (1 to 6 letters, set by an admin) plus a 4-digit number, e.g. `LR0001`, `LR0002`, counted per category. Since the GGJS exhibition work (Dec 2026, owner's decision) a code may also be typed by hand, uploaded in the import or sent through the API, e.g. `Lakshmiji-1-1` (design-variant-size): one format (`NormalizeManualCode`: letters and digits joined by single `-` or `_`, 2 to 40 characters, not ending in `-V1`), kept as typed, unique ignoring capitals (migration 000021, `lower(code)` index), and never changed after creation. A category without a prefix can take only designs with a typed code.
- White label (issue #208): no firm's name, logo or colour in shipped code (`scripts/brand_guard.sh`, run in CI). All of it is in Settings, one server and database per firm; with nothing set the portal says "CAD Portal" and prints no logo.
- Order-number letters (issue #207): Settings, separately for orders (`ORD-`) and exhibition orders (`EXO-`); empty means no letters. They never end in a digit and the two kinds never share them, so no number repeats. Saved orders keep their number. Billing numbers stay fixed.
- CAD file types: `.stl` and one native file per variation, a `.3dm` or a `.jcd` (JewelCAD). A `.jcd` is kept in the
  native slot (`kind` `3dm`, `file_3dm_*` columns) under its own file name and is zipped with its own extension; the
  API kinds stay `3dm` and `stl`. No migration.
- Costing can leave out large stones: a choice made when a cost sheet (or an order costing) is made, `ignore_stones_over_mm`
  (a tick box and a size in the costing dialogs, default 2.00 mm). Every seat larger than that is left out of the stone
  carats and grams, the stone cost, the setting pieces and the gross weight, needs no stone matrix row, and is named per
  piece in the row's `ignored_stones` (an `ignored_stones` CSV column appears only when something was left out). The
  choice is stored with a saved sheet and kept by a re-cost. It is not a standing setting and not applied to the catalog.
- Roles: `admin` (everything), `designer` (edit designs, seats, CAD, costing), `production` (read, job bags, CAD downloads; never sees wastage % or stone rates), `reception` (exhibition stall staff: exhibitions, customers, exhibition orders, catalog reads and bills (owner, Dec 30 2026: `sale` only, not purchases or opening stock); `auth.SignedIn`/`auth.Stall`; never CAD files, costing, an alloy's wastage, stone rates or production orders). `auth.AllRoles` deliberately leaves reception out.

## How to work
- Build in stages, and stop for review after each:
  1. Masters + design/variation CRUD + weight calculation
  2. Seats + simulate-bom
  3. CAD upload/download
  4. Exports
  5. Angular screens 1 → 3
  6. Login (users, Argon2id, lockout) and a protected API
  7. Admin screens for master data (alloys, stone matrix with CSV import, categories, tags)
  8. Deployment: container images, production compose, health checks, CI image build and smoke test
  9. Catalog management: text search, paging, edit/delete designs, delete variations
  10. Audit log: who changed what (append-only, no request bodies), admin Audit screen, optional retention
  11. CAD file management: remove a wrong 3dm/stl file from a variation (deletes the stored object, frees its checksum)
  12. Backup and restore: scripts/backup.sh and scripts/restore.sh, with a round-trip test in CI
  13. Design import: bulk-create designs and variations from CSV (validate first, all-or-nothing)
  14. Design export: catalog CSV in the import format (round-trips into a fresh install)
  15. Release: tag-triggered publish of the api and web images to GHCR, and a compose overlay to run them
  16. Browser smoke tests: Playwright (frontend/e2e) against the production stack in the CI docker job
  17. Sign-in rate limit in the web container (per client address), tested in CI
  18. Automatic design codes (prefix + sequence) and the admin setup checklist (`GET /api/v1/masters/setup-status`)
  19. Stone weight in grams everywhere; master-data export (zip of CSVs); design media (images and video)
  20. Job-bag PDF carries the design photo
  21. Undo: deleted designs and removed or replaced files are recoverable (Removed screen, retention period)
  22. Stone weight in grams first; stone price per piece (default) or per carat
  23. Weight per stone kept to 8 decimals of carats; ready-made CZ stone weight list (docs/imports/cz-stone-weights.csv)
  24. Backups: nightly database dump (7 daily, 4 weekly, 12 monthly, one per year forever; age-encrypted) and incremental copy of all stored files to a second bucket, run history in `backup_runs`, setup-checklist warning when stale; photos and video stay un-gzipped on purpose
  25. Backups screen (admin): run history, "Back up now" (picked up by the backup service within a minute), list and download of encrypted dumps via a read-only token (`BACKUP_VIEW_*`)
  26. Phone-width layout: the top bar collapses into a Menu, wide tables scroll inside their own box, and a Playwright test asserts no screen scrolls sideways at 375 px
  27. Staging and production images: every green main commit is published as :staging (and :sha-<commit>); production runs only tagged versions (no :latest); scripts/deploy.sh pulls and restarts only the app containers, never the database
  28. Structured JSON logs with request ids (API and web), Docker log rotation, heartbeat pings for uptime (`HEARTBEAT_URL`) and for good backups (`BACKUP_HEARTBEAT_URL`)
  29. Forgotten passwords: one-hour single-use reset links (admin-made on the Users screen, or emailed when SMTP is configured), rate limited, audited
  30. Reliability: every Go test package gets its own database (`internal/testdb`), idle sign-out in the web app (`IDLE_TIMEOUT_MINUTES`, token lifetime `SESSION_HOURS`, renewed while in use up to `SESSION_MAX_HOURS`, see 45; shared across tabs), and backups several times a day (`BACKUP_AT` list, `BACKUP_KEEP_RECENT_HOURS`); point-in-time recovery (WAL) deliberately not built
  31. Scale: the full weight rebuild is set-based (about 3 s at 15,000 variations instead of about 100 s; `TestScaleRecalc` with `SCALE_TEST=1`, equivalence test against the per-variation math); more than one API instance is safe (migration advisory lock, one heartbeat pinger via `maintenance_claims`, audit-retention try-lock, `SKIP LOCKED` everywhere else) and proven by `scripts/multi_instance_test.sh`
  32. Accessibility (WCAG 2.2 AA) and phone layout: axe Playwright test over every screen and dialog (light/dark, desktop/375 px; docs/accessibility.md), skip link, landmarks, focus after navigation; phone filters panel, tables as cards (`table.plain.stack` + `data-label`), seat cards, 44 px targets
  33. Stone price per gram: a third `rate_basis` `g` with `rate_per_g` (migration 000014), line cost = line grams × price per gram from unrounded carats; `stone_pricing` column in the costing CSV; matrix CSV gains `rate_per_g`
  34. Duplicate a design (next automatic code, chosen variations with base input and seats, optional tags, never files) and restore deleted variations (soft delete, Removed screen, purge after the retention period)
  35. Costing several designs at once (catalog multi-select, one CSV with a total row, missing data listed and never zero, optional skip) and saved costing sheets (immutable snapshot of result, rates and CSV; list, detail, re-cost with difference, delete; admin/designer only)
  36. Job bag QR code (a link to the design page from `APP_BASE_URL` with `?v=<variation>`, else the plain variation code) and many job bags in one PDF (`POST /exports/job-bags-pdf`, "Print all job bags" / "Print selected" on the design page)
  37. Catalog filter by stone code and stone % computed on the fly (set-based SQL, same rounding as simulate-bom, proven equal by a randomized test), sort by net/gross/stone %, stone figures on every card, filters/sort/page kept in the URL
  38. Orders: a selection of variations (quantity each, one metal and stone code) with an immutable per-line snapshot (weights, stone %, BOM, CAD file names and hashes, cover photo), sequential gap-free numbers `ORD-0001`, validated status flow with who/when history, clone with a diff, cancel never delete (migration 000018; API only, screens later)
39. Orders screens: `/orders` (status and text filters, paging, cards on phones), `/orders/new` (review step from the catalog selection: variations of the ticked designs, quantity each, remove, metal and stone code defaulting to the catalog's, title/buyer, due date, notes, lines the server refuses named and leavable in one tap), `/orders/:id` (snapshot lines, status actions with a note, history, order again with the diff, cancel, draft lines editable, "changed since" / "no longer available" markers from `GET /orders/:id/live`); production reads only; the detail has a marked `.order-extra-actions` slot for the ZIP / summary / costing buttons
  40. CAD ZIP download (part of the orders work, issue #63): `internal/ziparchive` streams entries (name, storage key, expected sha256 and size of the ORIGINAL bytes) as one ZIP with bounded memory, verifies hashes on the fly and ends with `MANIFEST.csv` (ok/missing/hash-mismatch/error); catalog selection bar gets Download STL / Download 3dm for any role; the order endpoint plugs into the same package after the orders feature lands
  40b. Order downloads (issue #63, no migration): the order CAD ZIP and the order package (job-bag PDF drawn from the snapshot + summary CSV) from the snapshot's recorded keys and hashes, `current_file` in the manifest, signed link flow, audit `order.download`; the order screen has Download STL / Download 3dm / Download package (any role; `order-download-dialog.component.ts` shows the `/link` estimate first, then a browser navigation to the signed URL; a kind no line recorded is disabled with a note); the retention purge keeps files recorded by an order that is not cancelled (`ClaimExpiredTrash`, `ObjectKeyInOpenOrder`)
  41. What an order produces (issue #64): summary PDF (`GET /orders/:id/summary.pdf`, totals = snapshot weight x quantity, QR, paginated table), job bags for the whole order (`GET /orders/:id/job-bags.pdf`, `per_piece`), CSV of one order and of the orders list, "Cost this order" (`POST /orders/:id/costing`: live masters, quantity multiplies the pieces via `SheetRequest.Quantities`, immutable sheet linked by `costing_sheets.order_id`, migration 000019, grouped problems, `drift` against the snapshot), catalog selection bar "Print job bags"
  42. Server-side idle sign-out (migration 000020): every login is a row in `sessions` and the token carries its id (`sid`); the server ends a login with no request for `IDLE_TIMEOUT_MINUTES` + 2 minutes (401 with `code: idle_timeout`; 0 = no idle limit) and `POST /auth/logout` ends one at once. Time is the database clock, last-seen is written at most every 30 s. The web app sends `GET /auth/me` while the user is active (every `min(5 min, timeout/3)`) and at once on "Stay signed in"; a quiet browser sends nothing. Tokens without a session are refused, so everyone signs in once after the upgrade.
  43. Alerts to a phone: `internal/alert` sends a message (levels info/warning/critical) to a Telegram bot and/or a webhook (`TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID`, `ALERT_WEBHOOK_URL`, `ALERT_SERVER_NAME`, `ALERT_MIN_LEVEL`); the backup service tells after every good backup (`ALERT_BACKUP_OK`) and on failure, the API on a database outage and on bursts of 5xx, and `scripts/watchdog.sh` (systemd timer in `deploy/systemd`, tested by `scripts/watchdog_test.sh`) on sustained CPU, memory, disk, container and web-address problems (optionally pushed to an Uptime Kuma monitor, `WATCHDOG_PUSH_URL`); secrets never reach logs or errors. A Grafana/Prometheus/Loki stack was tried and removed in favour of these alerts
  44. Exhibitions (GGJS, Dec 2026; decisions, deploy and test-copy steps, gaps and open items in docs/ggjs-exhibition.md; migrations 000021, 000022): typed design codes (`NormalizeManualCode`, unique ignoring capitals); exhibitions with a random visitor form token (`/visit/:token`, public `GET/POST /api/v1/public/visit/:token`, rate limited in the API and nginx, honeypot, add-only, same answer for known numbers); one customer list (mobile as digits with country code, unique); visits, remarks; exhibition orders `EXO-0001` (design code + pieces + purity, no prices, asked/dropped); slip PDF, day-end PDF, QR poster; WhatsApp send via the owner's WhatsApp HTTP API 2 (`WHATSAPP_API_URL`, `WHATSAPP_API_TOKEN`; claimed once per order, every attempt logged); `EXHIBITION_TZ` (default Asia/Kolkata); `reception` role. Screens: `/exhibitions`, `/exhibitions/:id`, order entry, `/customers`. Migration 000023: a design's default `size` (free text, reference only, never in codes or uniqueness), copied to exhibition order lines unless a custom size is typed, printed on slips, day sheets, job bags and production order snapshots (`design_size`). Item tags `POST /exports/item-tags-pdf`: one 81 x 12 mm page per tag for the owner's thermal label printer, QR = design code only, code printed large beside it, then the size (`item`) or the gross weight in 1 to 3 metals picked at print time (`weights`). Migrations 000024 to 000029: Settings screen (`/settings`, admin; WhatsApp address, token encrypted with a key from JWT_SECRET and never returned, public portal address, default message wording, contact card, send pause) that wins over the env vars; customer phones stored as `country_code` + `mobile` (digits, no +), unique together, joined only to send (`WhatsAppNumber`); the WhatsApp client sends one message to a list of numbers in one call and reads a result per number; WhatsApp OTP (`otp_challenges`, only hashes; 10 min, 5 tries, 3 per number and 10 per address per 15 min) required on the visitor form whenever WhatsApp is set up, giving a one-use proof; staff may skip (noted as a remark); per-exhibition OTP and welcome wording with `{tags}` (unknown tags refused); `whatsapp_outbox` queue sent one at a time by `RunSendQueue` with the Settings pause (default 20 s); welcome + .vcf contact card once per visitor per exhibition; opt-out per customer and per contact; `customer_contacts` (staff-added numbers of a shop, WhatsApp status from the send result, staff check against the visiting card; a number belongs to one customer only, a contact can be moved); visiting card photo; CSV customer import with column mapping and preview, matched by number; Reception design lookup `/stall/designs` (gross weight only); day-end top designs, liked designs list sent through the queue, blank paper backup slips PDF.
  45. Staying signed in (owner, Dec 26 2026): `POST /auth/refresh` renews the same `sessions` row and returns a new token ending `SESSION_HOURS` from now, never past `SESSION_MAX_HOURS` (default 168) after sign-in and never earlier than it was; the session row is the refresh credential (no second token). The web app (`SessionRenewService`) renews 10 minutes before the end only if the user was active within the idle timeout, so only an unused login signs out. New exhibition orders not saved yet are kept in localStorage per staff login and exhibition for a day (`order-draft.ts`) and brought back on the order form.
  46. Bare billing (estimate slips, never a tax invoice; migration 000038): sale, purchase and opening stock on one line screen, gap-free `EST-`, `PUR-`, `OPN-` numbers. Fine g = net x (touch + wastage) / 100. Labour rule (confirmed by the owner, Dec 30 2026): percent and fine labour add to fine; per-gram and fixed stay rupees
- CI layout and test speed (issue #69): the CI `docker` check is an aggregate over three parallel jobs (`docker-stack`, `docker-backup`, `docker-multi`; images from a buildx GHA layer cache). Playwright has two projects: `main` (data tests, serial, file order) and `a11y` (axe scans, parallel; `smoke.zz-a11y.e2e.ts`). Tests sign in with `signIn` from `frontend/e2e/auth.ts` (a session saved once per run; never a local copy of the form login, except tests of the form: `signInViaForm`). Subsets: `scripts/e2e.sh <file>`, `scripts/e2e.sh --project=main -g "title"`, `scripts/e2e.sh --project=a11y --no-deps` (README, "Browser smoke tests").
- API documentation (`docs/api`): `openapi.yaml` is the source, the Postman files are generated from it (`python3 docs/api/gen_postman.py`). The `test` job fails if a registered route and the spec disagree (`backend/internal/apidocs`), if the spec is invalid, or if the Postman files are stale (`gen_postman.py --check`). Dependency updates: `docs/dependabot.md`.
- Every service function that does weight/BOM math gets table-driven tests using the fixtures above.
- Run `go vet`, `go test ./...`, and `ng build` (plus `ng test --watch=false` in `frontend/`) before saying a stage is done.
