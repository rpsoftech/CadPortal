# GGJS exhibition module: knowledge base

Last updated: 25 Dec 2026, 13:45 IST. A working record for anyone who picks up this module. Statements marked "Keyur:" are his own decisions. Check anything time-sensitive against the repo and PR before you rely on it.

## What it is
- A module inside the existing CAD portal (repo rpsoftech/CadPortal). Same login, no new portal.
- It serves the GGJS jewelry exhibitions (silver idols): Dec 26-28 2026 and Jan 1-3 2027, with more to come.
- Stack: Go backend (sqlc, Postgres migrations, AUTO_MIGRATE on startup) and an Angular frontend (yarn 4).
- Work branch: ggjs/exhibition-dec26. PR: https://github.com/rpsoftech/CadPortal/pull/152

## Key decisions (Keyur)
- **Items:** item name = design + variant + size (e.g. "Ganesh Ji design 1 size 1"). Stock is kept in pieces and grams (phase 2).
- **Design codes:** typed by hand and unique without regard to case. Migration 000021 adds a lower(code) index, which fails if two codes differ only by case.
- **Size:** plain text, for reference only. It prints on the order slip and the factory order. A custom size per order may come later.
- **Order:** design no + pieces + purity (melting). It is confirmed after the event, with an advance and a delivery date, then goes to the factory.
- **Tags:** thermal label printer, 81 mm long x 12 mm wide.
  - Idol tag: QR (design code) on the left, readable code and size beside it, so staff can type the code if the QR won't scan.
  - Second tag, for CAD designs sampled in silver and shown as gold: QR, code and weight per purity. Staff pick up to 3 purities at print time.
- **Electroformed idols:** 999 only, images only.
- **Staff and roles:** Keyur creates staff logins on a Staff page. One person can hold several roles.
  - Reception cannot see CAD files, original costing or the gross/net difference.
  - Reception sees gross weight for every purity.
- **Settings:** nothing hard coded. A Settings page holds the WhatsApp API address and token (token hidden) and the portal's public address.
- **Per exhibition:** each exhibition has its own form, QR, group link and editable WhatsApp templates (OTP, welcome).
  - Tags: {customer_name} {exhibition_name} {exhibition_address} {exhibition_dates} {visit_time} {otp} {group_link}.
- **Visitors:**
  - A visitor fills the form via QR and verifies their own number by WhatsApp OTP.
  - Details are prefilled by number only after the OTP. Staff have a skip button if sending fails, and can edit the details.
- **Phone storage:** the country code goes in its own column (digits, no plus), with the number in another. They are joined only when sending. Default country is India (91). Input is cleaned, and the duplicate check covers both columns.
- **Shops:** a shop can have several owners or managers. Staff (not the visitor) add the extra numbers, check them against the visiting card (a "checked by staff" mark plus a card photo), and mark them from the send result.
- **Sends:** one API call can go to many numbers, and the API answers true or false for each (false usually means not on WhatsApp).
  - Sends go out with a pause between them, never as a mass blast (default 20 s).
  - A contact card (.vcf) follows the welcome message.
  - Future invites go only to numbers that are on WhatsApp. Opt-out is respected.
- **CRM (planned, not built yet):** 3 staff take visitor info (interested or not), all staff see customers and add remarks, and a follow-up list is assigned to one of two callers. Follow-ups every 5-6 days, with a cooldown. Call recordings can be uploaded.
- **Extras (Keyur: "Everything"):** day-end top designs, a liked-designs list sent on WhatsApp, and paper backup slips. Admins can also send the top designs list to visitors who agreed to updates.
- **Past visitors:** come from Keyur's sheet via CSV import (match by mobile, with column mapping and a preview).

## WhatsApp API (rpsoftech/whatsapp-http-api-2)
- Requests, with header X-Api-Token: POST {base}/v1/send_message with {to, msg}, and POST {base}/v1/send_media_64 with {to, msg, fileName, base64}. Client: backend/internal/whatsapp.
- "to" holds number strings with the country code and no plus. The response maps each number to true/false.
- Never paste the token in chat. It goes on the Settings page, or in env WHATSAPP_API_TOKEN.
- Settings address: the server's address, with or without /v1 (the portal strips a trailing /v1 and adds /v1/... itself). On Dec 25 staging had the address saved with /v1 (as in the API's Postman collection), so calls went to /v1/v1/send_message and got 404; codes never arrived.
- Settings has a "Send a test message" button (shows the WhatsApp server's own error and the address called) and a WhatsApp log (every send, codes masked, failures with the reason).

## Code checks (Dec 25 fix PR)
- The visitor form always needs a WhatsApp code; with WhatsApp down, visitors are told to ask staff.
- Staff may save without the code (marked "not checked") unless the Settings switch "Staff must check every new number" is on (migration 000030). The switch only applies while WhatsApp is set up.
- Customers list: filter and column for checked / not checked.
- Messages to many people (top designs) go only to numbers checked with a code or known to be on WhatsApp from an earlier send.
- Contact card: each exhibition can switch it off, or take its own uploaded .vcf (sent as it is through send_media_64; Keyur checked on Dec 25 that a .vcf sent that way opens as "Add contact"). Tags {contact_name} and {contact_numbers} work in the welcome. Settings can send a test card.
- A welcome that failed (wrong address, server down) no longer counts as sent: the next visit sends it again.
- Bulk photos and sizes: backend/cmd/bulkupload (PR 155), CSV code,name,category,size,ref_weight_g,ref_metal,locked_alloy,photo plus a photo folder. The photo column (Keyur, Dec 26) names the photo file, with or without .jpg, so codes and categories can change without renaming photos; empty means photos named after the code. Extra photos add _2, _3 to the name.
- Customer page: Send welcome per visit (asks first if one already went). Settings links to "Message to many visitors" (admin): exhibition or everyone, welcome tags, preview with count, confirm, queued one by one, can be stopped (migration 000031).
- Order entry: alloy dropdown from Master data (was four typed purities). Alloy lock per design (Keyur, Dec 25: lock is per design, not category; migration 000032): "Made only in" on the design page; orders take only that alloy; weight tags show only it.
- Order entry keeps the alloy staff last picked: every next design (typed, added or scanned) starts with it until they pick another (Keyur, Dec 25). A locked design takes its own alloy and does not change what is remembered; swapping it for an open design goes back to the remembered alloy.
- Tag printing (Dec 25 evening): the first PC42t prints showed only a QR code because the printer's own stored media width was 22 mm (set by another program); Keyur reset it and the PDF prints correctly. Print with Scale 100% (Actual size), Margins None. Caliper on a printed tag: each printable half is 27.6 mm (55.2 mm in all), the whole tag 81.5 mm, height 12.15 mm. The print came out 1.7 mm too far left, so the print dialog moves the print 1.7 mm right by default; "Move right", "First half" and "Second half" are editable and saved per computer. Each half's QR code and text are centred in the half with 1.5 mm kept clear at the ends and the fold. Weight tags take up to four alloys: 1st and 3rd on the front half, 2nd and 4th on the back; with one alloy per half the code stays large, with two it matches the print Keyur checked (code plus two weight lines). Weight lines are bold. (PR 156, a picture-based print path, was built but is not needed and stays unmerged.)
- WhatsApp code limits (Keyur, Dec 25 night): 5 codes per number per 5 minutes (visitor form and staff alike); 60 per address per 15 minutes on the public form (loose because a venue Wi-Fi shares one address). Before this the API saw every visitor as the web container, so all visitors shared one limit of 10 codes per 15 minutes. The API now reads the visitor's address from X-Forwarded-For, trusting only loopback and private-network proxies (Caddy on the same server, the web container); TRUSTED_PROXIES adds a proxy elsewhere.
- Staff phone lookup (Keyur, Dec 26: agreed earlier, staff type the number and the details fill in): the staff New customer / Add visitor form asks for the mobile number first; once the number is whole (10 digits for India) the saved customer's name, city, shop, type, GST and consent fill in without leaving the field, Save waits for the answer, and edits go to the same customer. Changing the number to an unknown one clears those details. A shop's other number (added on its customer page) names that shop and cannot be added as a new customer. The public visitor form still fills in only after the WhatsApp code. Correcting a number (Keyur, Dec 26: a customer was saved with a wrong digit; "only me"): only the admin logins named in the server setting CUSTOMER_MOBILE_EDITORS (sign-in emails, comma-separated, in .env; empty means nobody) can change a saved customer's mobile number, with Change number in the customer's Edit form. The number is checked like a new one and cannot be another customer's; the customer then counts as not checked (WhatsApp code and staff check cleared), messages still waiting for the old number are skipped, and a remark records old and new. Both staff forms now say at once when an Indian number does not have 10 digits; the server already refused such numbers, so a saved number with a digit missing was most likely saved under another country code, or with one digit typed wrong.
- Reception flow (Keyur, Dec 26 evening: "we might be filling every time"; only one exhibition per date range): the add form (New customer on the customer list, or Add visitor on an exhibition) still takes the number first. A saved customer (own number or a shop's other number) is shown read-only: name, shop, city, numbers, whether a visiting card photo is saved, and whether they are already marked as a visitor of today's exhibition, with one button, Mark today's visit. Their details are changed only on their customer page. A new number is typed in and saved as a visitor. On the customer list the form ticks today's exhibition (the one whose dates cover today in EXHIBITION_TZ) by default; untick it to save a customer with no visit. After saving or marking, a visitor without a card photo opens their page for the photo, and once it saves the page goes back to the exhibition's Visitors tab; a visitor with a card goes straight there. The Visitors tab shows which visitors have a card photo. API: GET /exhibitions/current, GET /customers/lookup?exhibition_id= (adds contacts and visited), POST /exhibitions/:id/visitors/:customer_id (marks the visit, queues the welcome once).
- Today counter and visitor history (Keyur, Dec 26 evening call: "we can leave the offline, but we can at least add a dashboard"; yes to history, "their orders as well ... reception can open the order"): the exhibition page shows big counts for the day picked on the Orders tab (today by default; every day when cleared): visitors, new, returning, orders, pieces, interested, and visitors still without a card photo. It reads again every minute. A visitor counts on the day they were first marked at that exhibition, so someone who comes back on day 2 still counts on day 1 only; new means their customer record was made that day, returning means they were already in the list. The reception summary for a saved number also shows their 5 newest orders (number, exhibition, date, pieces and what was asked for, as code × pieces purity; tap the number to open the order), their liked designs and their 3 newest remarks (the automatic note about a skipped WhatsApp code is left out). Counts and orders carry no prices, costing or weights. Offline saving of visitors is left until after the stall (Keyur's word). API: GET /exhibitions/:id/day-stats?day=; the lookup adds recent_orders, liked_designs and last_remarks.
- Stall pictures (Keyur, Dec 26 evening call, after WhatsApp blocked his number because people who got messages had not saved it: "I can upload as many as with the label and the QR image"): the exhibition page has a "Show a visitor" row of tiles under the today counter. Each tile is a label and a picture he makes himself, such as the QR code for the announcement group, for saving the contact card, or for a WhatsApp chat. Tapping a tile shows the picture full screen for the visitor to scan. Only admins add (label, picture, "This exhibition" or "Every exhibition") and remove them; everyone else only shows them. Pictures go up made smaller on the phone (2000 px long side) with upload progress. A picture for every exhibition is a default (no exhibition) and shows after the exhibition's own. No QR is made by the portal; no click-to-chat link on the visitor form (his word). API: GET/POST /exhibitions/:id/stall-assets, GET/POST /stall-assets, DELETE /stall-assets/:id; migration 000033 adds stall_assets.
- City suggestions (Keyur, Dec 27 morning call: "show them the previous unique list of cities so they don't need to type with autocomplete"): the staff New customer / Add visitor / Edit form's city field offers the cities already saved on customers, most used first, as staff type (those starting with the letters first, then those containing them). Spellings that differ only in capitals or spaces count as one and show the way they were typed most often; a known city typed in other capitals is saved in that spelling ("surat" saves as "Surat"). Variants like "Surat city" still count as separate cities. The public visitor form does not show other people's cities. API: GET /customers/cities.
- Camera scan (Keyur, Dec 26 morning: too slow, and unclear whether a tag was added): the scanner reads a frame every 60 ms (ZXing had waited 500 ms between tries), and only the white square drawn in the middle of the camera view (80% of the frame's height), so another tag in view is never read. On a read it beeps, buzzes, flashes green, turns the camera off and closes. Order entry puts the design on a new line, or adds a piece to its line if it is there already, flashes that line green and shows "added on line N" with a Scan next button that opens the camera again. The customer page's liked designs have a Scan a tag button too. Android fix (Dec 26 stall): the web server sent "Permissions-Policy: camera=()" (added Dec 23 with other security headers), which makes Chrome and Android refuse the camera without asking and without anything shown in site settings; Safari ignores it, so iPhones worked. It is now camera=(self). The scanner names the browser's reason in brackets (for example NotAllowedError) and says when the page itself is not allowed. If a phone still refuses after the deploy, check that the proxy in front (Caddy) does not add its own Permissions-Policy.
- Order slip on WhatsApp (Keyur, Dec 26: every order is sent its slip right away): when a new order is saved, its slip PDF and text go to the customer at once, in the background so saving stays fast. It goes once (the same claim as the button), is logged in the WhatsApp log and on the order, and is skipped with a note on screen when WhatsApp is not set up, the customer has no mobile number or asked for no messages. Edits don't resend; the order page's button resends. The new-order form has a "Send the order slip to the customer on WhatsApp when saved" switch, on by default, so staff can turn it off for one order. Until a send succeeds, the order page shows "Slip not sent on WhatsApp" with the last failed reason, and the orders list marks it "Slip not sent".
- Uploads on slow stall internet (Keyur, Dec 26: no sign that a photo is uploading or how long it takes): a visiting card photo first opens a crop step (Keyur: photos carry a lot of background): a card-shaped frame in the middle that staff move with a finger and resize by its corners, Turn for a sideways card, and Use full photo; only the frame is sent. The photo then shows "Uploading 45% (1.1 MB of 2.4 MB)" with a bar, then "Saving…", keeps the button off meanwhile, and on failure says why with Try again. Phone photos are made smaller on the phone before sending: visiting cards at most 1600 px on the long side, design photos 2000 px, as JPEG, upright; small pictures, video and other files go as they are. Gzip was considered and left out: photos are already compressed, so it saves almost nothing; resizing is what makes them fast. Design photo uploads already had a bar and now show the percentage; the messages screen shows a waiting bar while the contact card file saves.
- Installable app (Keyur, Dec 26: "just make it fast and easy", Angular's own PWA support; build after the stall day): the portal can be added to a phone's home screen and opens full screen. Angular's service worker keeps only the app's own files on the phone (never API answers; every /api call and /api link goes to the server), checks for a new deploy every 10 minutes and when the app is shown, and offers "A new version of the portal is ready. Reload" instead of reloading under someone typing. Production builds only. No offline order entry.
- Staying signed in (Keyur, Dec 26: a busy staff member should not be signed out mid-order; build after the stall day): while staff use the portal, it renews the login shortly before the token runs out (POST /auth/refresh, same login). Only a phone nobody uses signs out (IDLE_TIMEOUT_MINUTES). Renewing stops SESSION_MAX_HOURS after sign-in (default 7 days). A new order not saved yet is kept in that browser as it is typed, per staff login and exhibition, for a day; opening a new order brings it back ("Start over" clears it), and saving the order forgets it.
- Tags fold (Keyur, Dec 25): 81 x 12 mm, two 27.7 mm halves and a blank tail that wraps under. Both halves: QR + code; item tag the same on both (with size); weight tag adds two weights at most on the back. "Folding tag" box in the print dialog; layout=single prints the old strip.
- Camera QR scan: order entry "Scan tags with camera" (continuous), Catalog "Scan a tag" opens the design. BarcodeDetector, else @zxing/browser. Needs https.
- Dropped for now (Keyur, Dec 25): Reception creating new designs from order entry.

## Built so far (PR 152)
- **Migrations:** 000021 codes; 000022 exhibitions, customers, visits, orders, lines, whatsapp_messages log and the reception role; 000024 app_settings; 000025 country code split; 000026 OTP challenges; 000027 wording, opt-out and outbox; 000028 customer_contacts, staff checks and card photo; 000029 liked designs.
- **Stage 1:** visitor OTP form, order entry, size field, both tags, order slip, Reception limits, settings page, staff page.
- **Stage 2:** templates, shop contacts, CSV import, send queue, opt-out, .vcf, top designs (plus sending them), liked list, backup slips.
- **S3_KEY_PREFIX** (commit 6c78b27): optional env var that keeps an installation's files in one folder of a shared bucket, e.g. `S3_KEY_PREFIX=test/`. Empty by default, so staging and production are unchanged. Keys in the database stay without the folder; set it before the first upload and never change it. A bad value stops the API at start.
- **Checks:** all 9 GitHub checks pass on 6c78b27 (Go tests, sqlc, vulncheck, Angular build and tests, Playwright, backup and multi-instance stacks). A smoke run against a fake WhatsApp server worked (OTP, welcome and vcf through the queue, batched contacts with per-number results, import, backup slip PDF).

## WhatsApp chat bot (Dec 27, draft PR 171, not merged until he tests it after this exhibition)
- His number was blocked on Dec 26 because people who got messages had not saved it, so visitors now write first: the stall's chat link or QR opens WhatsApp with `Hi, I visited <exhibition> (EXH<id>)` typed. The exhibition's WhatsApp messages tab shows the code, the first message and the link (to the first contact card number).
- Three webhooks with one `X-Webhook-Secret`: `POST /api/v1/public/whatsapp/incoming`, `/outgoing` (messages typed on the stall phone) and `/status` (sent, delivered, read). Every send keeps WhatsApp's message id. Full format: docs/whatsapp-webhook.md.
- Separate module, his words: "plug and play... we don't want any dependable tables". Code in backend/chatbot, its own tables (chatbot_*) and own migrations table (chatbot_schema_migrations); no foreign keys to the portal. The portal plugs in through an adapter (internal/service/bot_host.go) that gives flows the customer fields, checks and actions, and queues the bot's messages in the portal's send queue. Portal migration 000040 (after 000039, the brand and order letters of CAD portal PR 210, whose settings it keeps working) only adds the queue's bot reference, picture lists and message ids.
- Screens: Chat bot in the admin menu (flows, chats, settings) and a step editor per flow. The flow editor opens on a canvas (Dec 28, Keyur: "build it as soon as you can"): drag a step by its heading to move it, drag from a way out's dot to a step to link it, click a step to edit it below the canvas; Tab, Enter and the arrow keys do the same from the keyboard. Each box shows how many chats reached it and each link how many went that way (from chatbot_steps). A List button shows the old list of every step. Live view (Dec 31): the Chats tab, and each flow's page, list the chats and show the messages of the picked one, with how far each of the bot's got (waiting, not sent, sent, delivered, read). They and the canvas counts look for news every 5 seconds while the page is in front. A tick box counts the test numbers' chats instead of visitors'. The bot is a module of its own in Settings ("WhatsApp chat bot"): off means no screens, no webhooks (404) and no timed messages. A message to many visitors now waits behind every other message in the send queue, so a chat is answered at once during a big send.
- Each exhibition gets a flow from its messages tab ("Make the chat flow", switched off): count the visit and send the welcome and card, ask only missing name, shop and city, then thank them. Its dates follow the exhibition's. A visitor with name "Visitor" or no shop or city shows "details missing" on the visitor list.
- Auto-reply (off by default): a message outside any flow that nobody answers from the stall number within the wait (default 5 minutes) gets one auto-reply, at most once a day per number, never after STOP or to groups.
- WhatsApp server API version (Dec 28, Keyur said "Yes" on a call to a setting set to v2 for this PR): Settings has "WhatsApp server API version" beside the address, v1 by default. v2 is the newer server (rpsoftech/GolangServers PRs 243-246, issue 247), which answers each send with the message id; the portal then calls /v2/send_message, /v2/send_media_64 and /v2/send_media_url. Read follow-ups need v2. The module's webhooks are tested with that server's exact bodies (chatbot/contract_test.go). Migration 000040 also allows the new setting.

## Photo items, design links and picture caching (Dec 27 evening)
- Photo items (his words: "allow receptions to click the picture of the product and a piece and notes as well for that"): order entry has "+ Photo item (no design code yet)". The phone takes the photo (made a JPEG, 1600 px long side), it goes to `POST /exhibitions/:id/order-photos`, and the line holds the photo, pieces, alloy and notes with no design code. The order, the exhibition's order list and the slip mark it "needs a design code". Staff match it later by typing the code on the line; the photo stays. There is no factory step on exhibition orders yet: when it is built, it must refuse an order with `needs_design` > 0.
- Design links (his words: "a unique link for specifically them, and show them the designs, and then they can add to the cart"): the customer page has "Design link". Staff pick the exhibition, the categories and 1 to 30 days (7 by default), then press "Send a link on WhatsApp" or "Make a link only" (to copy). Dec 28, Keyur: "Always use the API": the link goes through the portal's WhatsApp server and send queue (outbox kind `design_link`, migration 000035), never a wa.me link. The screen shows Sending, Sent, or the WhatsApp server's reason when it failed, with a Send again button; nothing goes again on its own. Any failed message in a customer's WhatsApp list also has Send again. A send is refused before the link is made when WhatsApp is off, the customer asked for no messages or the public address is not set. The page at `/pick/<token>` shows photo, code, name and size (no prices, weights or CAD data), takes pieces and alloy per design and a note, and sends an order request: an exhibition order with status `requested`, which staff confirm (asked) or drop. Only a hash of the token is kept; a link takes at most 5 requests, can be turned off, and an expired, turned off or unknown link gives one message.
- Picture caching (his words: "It loads every time from the server. I think it should be cached"): picture links are signed at the start of a fixed window instead of each time, so the same picture has the same address for the window and the phone keeps it (stall pictures 12 hours, other photos 1 hour; a link stays good at least that long after it is handed out). The app's own files were already cached for a year by name.
- Migration 000034 adds exhibition_order_photos, customer_design_links, the photo and notes on order lines, the `requested` status and the order's link. Back up before deploying it.

## Known gaps
- Import takes CSV only, so save the sheet as CSV.
- The .vcf contact card is untested on the real API.
- A welcome to staff-added contacts says they visited "now".
- Staff-entered numbers still get the welcome as a first message (the cold-message risk that blocked the number on Dec 26); the chat link avoids it only for visitors who write first.
- Chat bot: choices go as numbered lines until his WhatsApp server has a send-with-buttons call; read follow-ups need message ids in his server's send answer and the status webhook.
- Top designs is a screen, with no day-end WhatsApp to the team. The liked list has no photos.

## Deploy
- **Production:** runs only tagged versions. Merging to main doesn't change it.
- **Staging (https://cadportal-staging.goldenoakjewels.in/):**
  - An image is built for each commit on main that passes CI.
  - A timer on the server runs scripts/deploy.sh staging, which pulls the image and restarts the app. The database keeps running, and migrations apply on startup.
  - So PR 152 must be merged to main before staging gets it. As of 13:30 IST on 25 Dec it was NOT merged, and the merge waits on Keyur's yes.
- **Storage:**
  - With the backup service on (`COMPOSE_PROFILES=backup`), each backup copies the database AND every file in the bucket (the whole bucket, test copy files included) to the backup bucket. Without it, nothing is backed up.
  - Every stored file name has a random part (e.g. media/<code>/<random>.jpg), so two copies sharing a bucket don't overwrite each other; S3_KEY_PREFIX also gives the test copy its own folder.
  - Each copy deletes only files listed in its own database.

### Test copy on the same server, another port
1. Clone and set up:
   ```
   git clone https://github.com/rpsoftech/CadPortal /opt/cadportal-test
   cd /opt/cadportal-test && git checkout ggjs/exhibition-dec26
   cp .env.example .env
   ```
2. In .env, set a new POSTGRES_PASSWORD and a JWT_SECRET of 32 or more characters. Also set a free WEB_PORT (e.g. 8081), APP_BASE_URL for its own domain, and a test WhatsApp number (or leave it empty and fill it on Settings).
3. For storage, use `STORAGE=local`, or the shared bucket with `S3_KEY_PREFIX=test/`. Leave `COMPOSE_PROFILES` empty: the copy must not run the backup service against staging's backup bucket, because its retention would thin staging's dumps.
4. Start the copy:
   ```
   docker compose -p cadportal-test -f docker-compose.prod.yml up -d --build
   ```
5. Create its first admin:
   ```
   docker compose -p cadportal-test -f docker-compose.prod.yml exec api /app/adduser -email you@example.com -role admin
   ```
6. Put Caddy in front for https (see deploy/Caddyfile.example).
- ALWAYS pass -p cadportal-test. Without it, the copy takes over the staging containers, and `down -v` would wipe the staging database.
- Never run deploy.sh or the staging timer for the copy, because they pull main.
- Give testers a separate test login, not the main admin.

### Clean-up of the test copy
1. Delete its containers, database and local uploads:
   ```
   cd /opt/cadportal-test && docker compose -p cadportal-test -f docker-compose.prod.yml down -v
   ```
2. Delete the folder, then remove its Caddy entry and reload Caddy:
   ```
   rm -rf /opt/cadportal-test
   ```
3. If it used the bucket with a prefix, delete only the test/ folder. Without a prefix, its files sit mixed in with staging's and need manual clean-up.

## Local dev and testing notes (from the build session)
- Start Postgres 16 with `sudo pg_ctlcluster 16 main start` (user cad/cad).
- Point tests at a local database with TEST_DATABASE_URL (see .env.example).
- Install sqlc v1.31.1 with go install.
- For the frontend, run `node .yarn/releases/yarn-4.18.1.cjs install` (corepack can't fetch yarn).
- Never run prettier on all of src/app. It reformats untouched files.

## Waiting on Keyur
- Yes to merge PR 152 into main, so staging gets it (not merged as of 13:45 IST, 25 Dec).
- Enter the WhatsApp settings and public address on staging.
- The group link, the idol upload with photos (about 1 hour), the CSV of past visitors, staff logins and a test of the contact card.

## Open until Jan 1
- 999 lock per category or per design.
- How advances are taken.
- When follow-ups stop.
- How long call recordings are kept.
- Delivery date per order or per item.

## After the stall (Dec 28)

- Design number change (Keyur, Dec 28: "at least admin should have a right to change that... for silver idols"): admins get "Change number" on a design's page. The number follows the typed-code rules. Everything that points at the design by id keeps working (variations, CAD files, photos, liked designs, design links, stall orders). Variation codes follow (<new>-V1) and stall order lines take the new number. Every earlier number is kept in design_code_history (migration 000036) with who and when: printed tags, typed or scanned codes, catalog searches and /designs/<old> still find the design, and an earlier number stays taken for good (capitals do not count). Going back to its own earlier number is allowed. What it cannot change: tags already printed show the old number (they still scan), WhatsApp messages already sent, production order snapshots, and CAD file storage paths (internal only).
- Module switches (Keyur, Dec 26): Settings, Modules: Orders, Costing sheets, Exhibitions and customers can each be turned off. A module that is off is gone from the menu for everyone and its API answers 404 (backend/internal/handlers/modules.go maps routes to modules). Nothing is deleted. Designs, master data, users and settings are the base and always on, because every module uses the designs. A per-person view is still done with roles.
- Firm name (Keyur, Dec 26): Settings, Firm: the full name prints on job bags, slips and posters (Latin letters only, since the PDFs use the built-in fonts), and the short name shows in the top bar. Since CAD portal issue 208 the logos, colours, tab title and installed app come from Settings too, and nothing in the code names a firm: see README, "The firm's brand".
- Orders without internet (Keyur, Dec 26: offline order form only, design list on the phone, order numbers given on sync; "we can move it after the stall"; built Dec 28 in CAD portal PR 162): the new order form keeps a copy of every design (GET /stall/design-codes: code, name, size, alloy lock) and the alloys on the phone while online. With no internet it says so, suggests designs and alloy locks from that copy, and takes a new customer as name and mobile typed on the form. Saving keeps the order on the phone (per staff login) with a reference of its own; the exhibition page and the order form list "orders kept on this phone". As soon as the phone is online (and every 30 seconds while any wait) they go to the portal oldest first: a typed customer is found by number or saved without a WhatsApp code check, then the order is made with its reference (migration 000037, exhibition_orders.client_ref), so a resend after a lost answer never makes a second order or a second slip. An order the server refuses keeps the reason and waits for staff (Try again, Fix in the form, Remove); nothing is dropped on its own. What it cannot do offline: photo items (they need an upload), customer search, sending slips (they go when the order reaches the portal), and signing in (a phone whose login ran out needs internet).

