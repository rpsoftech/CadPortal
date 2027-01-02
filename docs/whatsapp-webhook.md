# WhatsApp messages: what the portal needs from the WhatsApp server

The portal's WhatsApp chat bot answers visitors who write to the stall number first. It needs three
calls from the WhatsApp server and one thing in the answer to every send.

- **Incoming:** every message **to** the stall number.
- **Outgoing:** every message the stall number **sends by hand** (Keyur or staff typing on the phone).
  A reply by hand pauses the bot in that chat and cancels a waiting auto-reply.
- **Status:** sent, delivered and read for the messages the portal sends.
- **The message id in each send's answer**, so a status can be matched to the message it is about.

Every message the portal sends goes through its send queue, one at a time with the usual gap, using the
same WhatsApp HTTP API 2 address and token as today.

The bot is its own module (`backend/chatbot`, its own tables named `chatbot_*`). The portal reaches it
only through a small adapter, so it can be moved to another app as it is.

## The three calls

| Call | Address |
|---|---|
| Incoming | `POST https://<portal address>/api/v1/public/whatsapp/incoming` |
| Outgoing | `POST https://<portal address>/api/v1/public/whatsapp/outgoing` |
| Status | `POST https://<portal address>/api/v1/public/whatsapp/status` |

Staging: `https://cadportal-staging.goldenoakjewels.in/api/v1/public/whatsapp/...`

- **Headers:** `Content-Type: application/json` and `X-Webhook-Secret: <the secret>`. The admin makes
  the secret on the portal's Chat bot screen (Settings tab, "Make a new secret"), copies it to the
  WhatsApp server and saves. The portal keeps only a hash of it. No secret saved means the bot is off.
- **Body:** one message or one status per request.

A message to the stall number (incoming):

```json
{
  "message_id": "3EB0C767D26A1D2F8E8A",
  "from": "919876543210",
  "name": "Mehta Jewellers",
  "text": "Hi, I visited GGJS Surat (EXH4)",
  "timestamp": 1798349400
}
```

A message the stall number sent by hand (outgoing):

```json
{
  "message_id": "3EB0C767D26A1D2F8E8B",
  "to": "919876543210",
  "text": "Yes, we have it in 999 silver",
  "timestamp": 1798349460
}
```

A status (status):

```json
{ "message_id": "3EB0C767D26A1D2F8E8C", "status": "read", "timestamp": 1798349520 }
```

| Field | Needed | What it is |
|---|---|---|
| `message_id` | yes | WhatsApp's own id of the message. The same id sent twice is handled once. |
| `from` | incoming, or `lid` | The sender's number with its country code (`919876543210`). A `+`, spaces or `@s.whatsapp.net` are also accepted. |
| `to` | outgoing, or `lid` | The receiver's number, in the same form. |
| `lid` | no | WhatsApp's hidden id of the other person, like `123456789012345@lid`. |
| `group_id` | no | The group it was written in. Empty in a chat with one person. |
| `from_me` | no | `true` when it was sent by hand from the stall number. |
| `text` | incoming, outgoing | The message text. Empty for a picture or a voice note. |
| `name` | no | The sender's WhatsApp profile name. |
| `status` | status | `sent`, `delivered` or `read` (`server_ack`, `delivery_ack`, `received`, `played` and `seen` also work). A status never moves back. |
| `timestamp` | no | Unix seconds, or a time like `2026-12-27T09:30:00+05:30`. |

WhatsApp sometimes hides a phone number and gives only the `lid`. The bot knows whose it is when an
earlier message had both. If not, it cannot answer: the answer is `no_number`, and the message waits at the
top of the Chats tab until someone answers from the stall phone. A LID is never read as a phone number.

A message with a `group_id` is never answered. The bot leaves alone anything from or to a group (`@g.us`), a status update (`status@broadcast`) or a
channel (`@newsletter`), so the server may send them or leave them out.

The portal's own messages coming back as outgoing are fine: it knows them by their message id, or by the
same text to the same number within 15 minutes, and does not take them as a reply by hand.

## The message id in the send answer

For a status to mean anything, the answer to each send call (`send_message`, `send_media_url`,
`send_media_64`) must carry the id of the WhatsApp message it made. The newer WhatsApp server
(rpsoftech/GolangServers, `servers/whatsapp-server`, PRs 243 to 246) keeps `/v1` answering `true` or
`false` per number and answers the id on `/v2`:

```json
{ "919876543210": "3EB0C767D26A1D2F8E8C", "919812345678": false }
```

So on the portal's Settings screen, set **WhatsApp server API version** to **v2** once that server is
running (v1 is the default, so today's sends keep working). The portal then calls
`/v2/send_message`, `/v2/send_media_64` and `/v2/send_media_url`. It reads the id as a plain string,
or as `message_id`, `messageId`, `id` or `key.id`. Without an id, sends still work, but read
follow-ups never fire. `{"id": "...", "status": "unconfirmed"}` (WhatsApp did not answer in time) counts as
sent, because it may have gone out; it is not sent again.

## Setting it up on the WhatsApp server

In that server's `server.config.json`, each number's token has a `webhooks` entry with `portalUrl` (the
portal's address only, like `https://cadportal-staging.goldenoakjewels.in`) and `secret` (the same
secret as the portal's Chat bot screen). The server adds `/api/v1/public/whatsapp/incoming`,
`/outgoing` and `/status` itself, waits about 3 seconds before a status so the portal has stored the
message id, and tries a call again on no answer or a 5xx. It does not send the portal's own messages
back as outgoing, and statuses of messages typed on the phone come back as `unknown`.

## The answer

- `200` with `{"ok": true, "handled": "..."}` once the call is taken. Also `200` with
  `"handled": "duplicate"` for a message id already handled.
- `401` for a missing or wrong secret, `429` after too many wrong secrets from one address, `400` for a
  body the portal cannot read, `503` when no secret is saved, `404` when the chat bot is turned off in
  Settings.
- Anything else (a time-out, a 5xx) can be sent again with the same `message_id`.

`handled` says what the bot did: `started`, `answer`, `retry`, `asked`, `done`, `handoff`, `paused`,
`opted_out`, `auto_reply`, `ignored`, `no_number`, `outgoing`, `own`, `taken_over`, `updated`, `follow_up`, `unknown`
or `duplicate`.

## What the bot does with an incoming message

1. **STOP** (or `UNSUBSCRIBE`) marks the number as asking for no messages, until they write a flow's code
   again. A pattern or a flow for any message does not start one for them, and what the bot had already
   queued is not sent. For a shop's other contact number it is that number's STOP only, not the shop's.
2. **A chat waiting for a person** (handed off, or taken over by a reply by hand) stays quiet until staff
   hand it back on the Chat bot screen. One that neither side has written in for three days is closed.
3. **A running chat** takes the message as the answer to the question it waits on.
4. **A new chat** starts when the message holds a flow's code (like `EXH4`) or matches its pattern, while
   the flow is on, from 00:00 on its first day to 23:59 on its last day (India time) plus 0 to 30 extra
   days. A flow that is off still runs for its test numbers.
5. **Anything else** may get the auto-reply (off by default): one after the wait (default 5 minutes)
   unless someone answers from the stall number first, at most once a day per number, never after STOP.

A visitor whose country code the portal does not list (such as 49) is answered too, but cannot be saved as
a customer: no visit is counted and no welcome goes. Their answers are in the Chats tab. When a shop's other
contact number writes, the welcome and card go to that number, and the name they give is saved on the contact,
not on the customer.

## Flows

A flow is a set of steps and the links between them, edited on the Chat bot screen:

- **Send a message**, **Ask a question** (keep the answer, save it to the portal, skip when already
  known, check it with a pattern, numbered choices (the choice is kept, not the number typed), a time limit, one follow-up after the question is
  read, delivered or sent and not answered).
- **If / else** on the message, an answer, a variable or a portal detail (equals, contains, pattern,
  empty).
- **Check in the portal** (known customer, missing details, visited before) and **Do in the portal**
  (**save the customer**, in any flow; or, in an exhibition's flow, save the customer, count the visit and send the
  welcome and contact card).
- **Fetch from a web API**: GET or POST to an allowed host only, with a sealed secret in a header, at most
  10 seconds. The host must be on the public internet: an address on this server or its private
  network is refused, also when a public name points at it. At most 4 such calls
  run at the same time; one that gets no turn in its time takes the `error` way. The database is not held
  meanwhile: the person's next message waits, and staff can take the chat over. Values from the JSON answer are kept by path, such as `data.items[*].url`; an empty path
  keeps the whole answer (a plain list of picture addresses).
- **Send pictures** from a kept list, at most 30 at a time, each a message of its own in the send queue, with the pause
  from Settings between them. Texts to other visitors go in between. The WhatsApp server fetches the pictures, so
  each address needs a full public name or IP; one on a private network, or a one-word name, is left out.
- **Set a variable**, or add to one, for paging loops (page 1, 2, 3 until the list comes back empty).
- **Hand to a person**: pauses the chat and messages up to 5 staff numbers. A keyword pattern on the
  flow, too many wrong answers or a reply by hand do the same.
- **End the chat**. A chat quiet for the flow's idle time gets one nudge, then ends.

The Chats tab, and each flow's page, show the chats as they happen: what the visitor wrote, what the bot
sent and how far it got, and what staff typed on the phone. They refresh every 5 seconds.

Each step a chat takes is logged, so the screen shows how many reached each step and which way they went.
Buttons are not sent yet: the WhatsApp server has no send-with-buttons call, so choices go as numbered
lines.

### A flow for days without an exhibition

Answers are saved on a customer only once the number is one. The step that counts a visit saves a new number only in
an exhibition's flow. In any other flow, put "Save the customer" before the questions; without it the answers
stay in the Chats tab.

[hi-without-exhibition.json](chatbot-flows/hi-without-exhibition.json) is a ready flow for a greeting. A new number is
saved and asked for its name, shop and city, a saved customer is thanked, and one with the shop or city missing is
asked only for that. To set it up:

1. **Chat bot, Flows:** "New flow". Give it a name, and leave its code and both dates empty: it then runs every day.
2. **Pattern:** `(?i)^\s*(hi+|hello+|hey+|namaste)[\s!.,]*$`. It takes only a plain greeting, not "hi, what is the price?".
3. Press "Edit as JSON", replace all of it with the file's text and press "Use this JSON".
4. Add your own phone under the test numbers (after the JSON, which clears them), save, and send `hi` from it.
5. Switch the flow on and save.

A flow's code is looked for first, in all flows, so an exhibition's QR still starts the exhibition's chat. When a
greeting matches the pattern of two running flows, **the flow made first answers**. So while an exhibition's flow
has this pattern too, switch this one off, or leave the pattern out of the exhibition's flow.

## Testing with the real WhatsApp server

To run this branch on a server of its own, with settings and rollback: [chatbot-test-server.md](chatbot-test-server.md).

Everything up to the WhatsApp server is tested against a stand-in for it (`TestChatBotWholeRoundTrip`),
so only this is left once the server is ready:

1. **Settings:** the server's address and token, and API version **v2**. Press "Send a test message".
2. **Chat bot, Settings:** make a secret, copy it into the server's `webhooks` entry with the portal's
   address, then save. Stop the server before you edit its config and start it again after: it writes the
   file itself while it runs. Leave `groupMessages` off.
3. **Exhibition, WhatsApp messages:** "Make the chat flow". Leave it off, open it, and add your own phone
   under the test numbers. Today must be within the flow's days.
4. From that phone, send the exhibition's first message to the stall number. The Chats tab shows it, the
   bot's answer, and Sent, Delivered, Read as they come.
5. Answer the questions, then try STOP, "talk to a person", and typing a reply on the stall phone.
6. Switch the flow on.

| What you see | Where to look |
|---|---|
| No chat appears | The server's webhook log: `401` wrong secret, `503` no secret saved, `404` chat bot off in Settings. |
| `handled` is `ignored` | No flow took it: wrong code, the flow is off and the number is not a test number, or today is outside its days. |
| "Waiting to be sent" stays | WhatsApp is not set up in Settings, or other messages are ahead in the queue. |
| "Not sent" | The WhatsApp log in Settings has the server's reason. |
| Sent, but never Delivered | API version is v1, or the status webhook does not arrive. |
