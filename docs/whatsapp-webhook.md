# WhatsApp messages: what the portal needs from the WhatsApp server

Each WhatsApp message **to** the stall number, and each message the stall number **sends by hand**
(Keyur or staff typing on the phone), goes to the portal as one HTTPS request. The portal uses them for
two things:

- **The exhibition chat.** A visitor scans the stall's chat QR, which opens WhatsApp with a message like
  `Hi, I visited GGJS Surat (EXH4)` already typed. The portal answers with the welcome and the contact
  card, then asks only what it is missing: name, shop and city, one question at a time.
- **The auto-reply.** Any other message that nobody answers from the stall number within a wait
  (5 minutes unless changed) gets one short auto-reply. A reply by hand before then means no auto-reply.

Every reply the portal sends goes through its send queue, one message at a time with the usual gap,
using the same WhatsApp HTTP API 2 address and token as today.

## The request

- **Method and address:** `POST https://<portal address>/api/v1/public/whatsapp/inbound`
  (staging: `https://cadportal-staging.goldenoakjewels.in/api/v1/public/whatsapp/inbound`)
- **Headers:**
  - `Content-Type: application/json`
  - `X-Webhook-Secret: <the secret>`. The admin makes the secret on the portal's Settings screen
    (Incoming WhatsApp messages, "Make a new secret") and gives the same one to the WhatsApp server.
    The portal stores it hidden, like the API token.
- **Body:** one message per request.

A message to the stall number:

```json
{
  "message_id": "3EB0C767D26A1D2F8E8A",
  "direction": "in",
  "from": "919876543210",
  "name": "Mehta Jewellers",
  "text": "Hi, I visited GGJS Surat (EXH4)",
  "timestamp": 1798349400
}
```

A message the stall number sent by hand:

```json
{
  "message_id": "3EB0C767D26A1D2F8E8B",
  "direction": "out",
  "to": "919876543210",
  "text": "Yes, we have it in 999 silver",
  "timestamp": 1798349460
}
```

| Field | Needed | What it is |
|---|---|---|
| `message_id` | yes | WhatsApp's own id of the message. A message sent twice with the same id is handled once. |
| `direction` | no | `in` (the default) for a message to the stall number, `out` for one the stall number sent. `incoming` and `outgoing` also work. |
| `from` | for `in` | The sender's number with its country code (`919876543210`). A `+`, spaces or `@s.whatsapp.net` after it are also accepted. |
| `to` | for `out` | The receiver's number, in the same form. |
| `text` | yes | The message text. Empty for a picture or a voice note. |
| `name` | no | The sender's WhatsApp profile name, if the server has it. |
| `timestamp` | no | When it was sent: Unix seconds, or a time like `2026-12-27T09:30:00+05:30`. |

The portal leaves alone anything from or to a group (`@g.us`), a status update (`status@broadcast`)
or a channel (`@newsletter`), so the server may send them or leave them out.

**Messages the portal itself sends** (welcome, chat questions, order slips) need not come back as
`out`. If the server sends them anyway, that is fine.

## The answer

- `200` with `{"ok": true, "handled": "..."}` once the message is taken. Also `200` (with
  `"handled": "duplicate"`) for a message id the portal already had, so the server does not send it again.
- `401` for a missing or wrong secret, `429` after too many wrong secrets from one address,
  `400` for a body the portal cannot read, `503` when no secret is saved (incoming messages are off).
- Anything else (a time-out, a 5xx) can be sent again with the same `message_id`.

The portal answers within a second or two: it only records the message and queues the replies.

`handled` says what the portal did: `started` (chat begun), `welcomed` (a saved customer, nothing to
ask), `already_welcomed`, `answer` (a chat answer saved), `done` (the last answer), `opted_out`,
`auto_reply` (an auto-reply is waiting), `outgoing`, `ignored` or `duplicate`.

## What the portal does with an incoming message

1. **STOP.** A text that is just `STOP` (or `UNSUBSCRIBE`) marks the number as asking for no messages.
   Nothing more goes to it until they write again with the chat QR.
2. **The exhibition chat.** Only a message that holds an exhibition's code (`EXH4`), while that
   exhibition's chat is switched on, from 00:00 on its first day to 23:59 on its last day (India time)
   plus any extra days set for late scans. Then the portal:
   - saves the sender as a customer if the number is new (their WhatsApp name, or "Visitor"), marks
     the number as on WhatsApp with their consent (they wrote first), and counts today's visit;
   - queues the welcome and the contact card, once per exhibition;
   - asks the exhibition's questions in order, skipping any detail it already has. A saved customer
     often gets the welcome alone. Each answer saves into the customer, then the next question goes;
     after the last one, the closing line.
   - Anyone who stops halfway shows as "details missing" on the exhibition's visitor list, for staff
     to fill from the visiting card.
3. **Anything else** (no code, or outside the dates): left as an ordinary chat. If the auto-reply is
   switched on, one goes after the wait unless the stall number answers first, at most once a day per
   number, and never to a number that sent STOP.

The questions, the closing line and the auto-reply are editable: defaults on the Settings screen, and
each exhibition can have its own questions on its WhatsApp messages tab, where its switch, extra days,
code and the chat QR's first message are too.
