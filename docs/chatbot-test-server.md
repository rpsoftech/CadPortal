# Chat bot on a test server: status and deploy steps

For CAD portal PR 171, to run its branch on a server of its own and try it with the real WhatsApp server at the
Jan 1 to 3 show. Not for staging or production, and not merged to main. Webhook format and the bot's behaviour:
[whatsapp-webhook.md](whatsapp-webhook.md).

## Status (Jan 1, 2027)

**Done**
- The bot module, its flows, screens, Settings switch and three webhooks; the 20 review findings are fixed.
- The branch holds all of main (up to CAD portal PR 210). All CI checks passed on commit 343d92b.
- Dry run of these steps on a local Docker stack: start main, back it up, move to this branch, save a secret, call all three
  webhooks, make an exhibition flow, chat from a test number, STOP, switch the module off, roll back. WhatsApp
  was not connected, so nothing was sent.

**Missing**
- No test yet with the real WhatsApp server or a real phone. That is what this server is for.
- No buttons: choices go as numbered lines.
- Customers and visits taken on the test server stay there. Nothing copies them to the live portal.
- `scripts/restore.sh` cannot put a backup from before this branch over the upgraded database. Use the steps
  under Rollback.

## Before you start

- **Migration number:** the portal's migration for this PR is **000040**. It was 000039 until main took that number
  for the brand and order letters. The bot also makes its own tables (`chatbot_*`, own version 2). All of it runs by itself
  when the API starts.
- **Start with an empty database.** A copy of a live database can hold queued messages for real customers, and
  they would go out as soon as WhatsApp is connected.
- **The WhatsApp server** must be a build of `rpsoftech/GolangServers` main with its PR 300 in it (Jan 1 or later).
- **One number reports to one portal.** Each token has one `portalUrl`. If the stall number reports to staging now,
  this moves it to the test server.
- **Adding visitors by hand still sends them a welcome first**, the kind of cold message behind the Dec 26 block. On this server, let visitors write first and do not use the send to many visitors.

## 1. Get the code

On the server (Docker with Compose, a DNS name, ports 80 and 443 open):

```bash
git clone https://github.com/rpsoftech/CadPortal.git cadportal-bot && cd cadportal-bot
git fetch origin pull/171/head && git checkout -B chatbot-test FETCH_HEAD
cp .env.example .env
```

## 2. Settings in `.env`

| Name | Value |
|---|---|
| `COMPOSE_PROJECT_NAME` | `cadportal-bot` (add this line; keeps it apart from any other portal on the server) |
| `POSTGRES_PASSWORD` | new: `openssl rand -hex 24` |
| `JWT_SECRET` | new: `openssl rand -hex 32`. Do not change it later: saved tokens are locked with it. |
| `APP_BASE_URL` | `https://<test address>` |
| `WEB_BIND`, `WEB_PORT` | `127.0.0.1` and a free port, such as `8080` |
| `STORAGE` | `local` (fine for a test; files are not backed up) |
| `S3_*`, `BACKUP_*` keys, `COMPOSE_PROFILES` | empty, so the live buckets are never touched |
| `WHATSAPP_API_URL`, `WHATSAPP_API_TOKEN` | empty; set them on the Settings screen in step 4 |
| `ALERT_SERVER_NAME` | `chatbot-test` |

## 3. Start it

```bash
docker compose -f docker-compose.prod.yml up -d --build --wait
docker compose -f docker-compose.prod.yml exec api /app/adduser -email you@example.com -name "Your Name" -role admin
docker compose -f docker-compose.prod.yml exec db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "select version, dirty from schema_migrations"'
```

The last line must print `40|f`. Then put HTTPS in front with `deploy/Caddyfile.example` (your test address, and the
port from `.env`). The WhatsApp server refuses a plain `http` address on another machine.

Check from outside. `503` is right here, because no secret is saved yet:

```bash
curl -s -o /dev/null -w "%{http_code}\n" -X POST https://<test address>/api/v1/public/whatsapp/incoming
```

## 4. Connect the WhatsApp server

1. **Portal, Settings:** the WhatsApp server's address, its token, and **WhatsApp server API version: v2**. Save.
   Send a test message to your own phone only.
2. **Portal, Chat bot, Settings tab:** "Make a new secret", copy it, save. Leave the auto-reply off.
3. **Stop the WhatsApp server**, then edit its `server.config.json`. An edit made while it runs is lost.

   ```json
   "webhooks": {
     "<api token of the stall number>": {
       "portalUrl": "https://<test address>",
       "secret": "<the secret from step 2>",
       "groupMessages": false
     }
   }
   ```

   Keep a copy of the old entry for rollback. `portalUrl` has no path: the server adds these itself.

   | Call | Address |
   |---|---|
   | Incoming | `https://<test address>/api/v1/public/whatsapp/incoming` |
   | Outgoing | `https://<test address>/api/v1/public/whatsapp/outgoing` |
   | Status | `https://<test address>/api/v1/public/whatsapp/status` |

4. **Start it.** Its log must say `reporting to https://<test address>/...` and `group messages: false`.

## 5. Test, then go live

1. Make the exhibition with its dates (Jan 1 to 3) and the stall number on its contact card. Press "Make the chat flow"
   on its WhatsApp messages tab. It starts switched off.
2. Add your own phone as a test number in the flow. Send the first message shown on that tab from that phone.
3. Check the answer, Sent / Delivered / Read in the Chats tab, then STOP, "talk to a person", and a reply typed on
   the stall phone (the bot must go quiet).
4. Make the chat QR from **this** server's link. The code (`EXH1`) is counted per portal, so a QR from another portal
   can carry a code this one does not know.
5. Switch the flow on. From here it answers real visitors.

If something is off, see the table at the end of [whatsapp-webhook.md](whatsapp-webhook.md#testing-with-the-real-whatsapp-server).

## Rollback

Use the smallest step that helps.

1. **Stop one chat flow:** switch the flow off. New visitors get no answer and running chats end. Test numbers still work.
2. **Stop the bot:** Settings, untick "WhatsApp chat bot". The webhooks answer `404` and no timed message goes. Messages already in the
   send queue still go.
3. **Stop all sending now:**

   ```bash
   docker compose -f docker-compose.prod.yml stop api web
   ```

4. **Give the number back:** stop the WhatsApp server, put the old `webhooks` entry back (or remove the new one), start it.
5. **Remove the test server:** `docker compose -f docker-compose.prod.yml down` keeps its data. Adding `-v` deletes the
   data for good.

**If you put the branch on a portal that already ran main** (not advised), make a backup first with
`scripts/backup.sh`. Starting main again on the upgraded database fails with `no migration found for version 40`, and
`scripts/restore.sh` fails too. Put the backup into an emptied database. **This deletes everything entered since the backup:**

```bash
git checkout main
docker compose -f docker-compose.prod.yml build api web
docker compose -f docker-compose.prod.yml stop api web
docker compose -f docker-compose.prod.yml exec -T db sh -c 'dropdb -U "$POSTGRES_USER" --force "$POSTGRES_DB" && createdb -U "$POSTGRES_USER" "$POSTGRES_DB"'
docker compose -f docker-compose.prod.yml exec -T db sh -c 'pg_restore --no-owner --single-transaction -U "$POSTGRES_USER" -d "$POSTGRES_DB"' < backups/<the backup>.dump
docker compose -f docker-compose.prod.yml up -d --wait
```
