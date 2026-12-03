# StillHere

A dead man's switch for the self-hosted: check in regularly, or your trusted
contacts receive your handover notes.

You set a check-in interval (say, 7 days). StillHere reminds you 3 days and
1 day before the deadline. If the deadline passes with no check-in, it emails
your trusted contacts the handover notes you prepared — what to do with your
domains, servers, and accounts. A new check-in starts a fresh cycle, and the
handover never fires twice for the same cycle.

## Security model

This is the core of the project — please read it before trusting it.

- **Your handover notes are encrypted in your browser** with AES-256-GCM.
  The key is derived from your passphrase with PBKDF2-HMAC-SHA256
  (100,000 iterations). The passphrase **never leaves your browser** and is
  never sent to, or stored on, the server. The server stores only ciphertext,
  salt, and IV.
- **You give the passphrase to your trusted contacts out of band** (in person,
  or another channel you trust). When the handover triggers, contacts get the
  encrypted bundles by email plus a link to the built-in `/decrypt` page,
  where decryption happens entirely in their browser.
- **The server operator cannot read your notes** — including you, if you lose
  the passphrase. There is no recovery. Keep a copy of the passphrase somewhere
  your contacts can actually find it.
- **The check-in link is a secret URL.** Anyone with the link can check you
  in. Keep it on your own devices only, and regenerate it if it leaks.
- **Admin password** is bcrypt-hashed. There is no password reset: losing it
  means deleting `data/stillhere.db` and setting up again.
- **Email is plain SMTP from your own account.** StillHere never sees any
  credentials except the ones you put in its environment variables.
- **StillHere is a personal safety tool, not a legal will.** It does not
  replace proper estate planning, and it offers no warranty.

## How it works

1. First run: create an admin account (username + password), your email, and
   a check-in interval.
2. Add trusted contacts (name + email) and write handover notes. Notes are
   encrypted in the browser before they reach the server.
3. Check in from the dashboard button, or with one click on your secret
   check-in link (`/checkin/<token>`). Each check-in moves the deadline to
   now + interval.
4. A background scheduler runs hourly: warning emails at 3 days and 1 day
   before the deadline, and the handover itself if the deadline passes.

## Quickstart (Docker)

```bash
docker build -t stillhere .
docker run -d --name stillhere -p 8080:8080 \
  -v stillhere-data:/data \
  -e BASE_URL=https://stillhere.example.com \
  -e SMTP_HOST=smtp.example.com \
  -e SMTP_PORT=587 \
  -e SMTP_USER=you@example.com \
  -e SMTP_PASS='your-smtp-password' \
  -e SMTP_FROM=you@example.com \
  stillhere
```

Then open `http://localhost:8080` and complete the first-run setup.

## Quickstart (binary)

```bash
go build -o stillhere .
DATA_DIR=./data PORT=8080 ./stillhere
```

Requires Go 1.23+. The SQLite driver is pure Go (modernc.org/sqlite), so the
build needs no cgo.

## Environment variables

| Variable    | Default                 | Description |
| ----------- | ----------------------- | ----------- |
| `PORT`      | `8080`                  | HTTP port |
| `DATA_DIR`  | `./data`                | Directory for `stillhere.db` |
| `BASE_URL`  | `http://localhost:PORT` | Public URL used in emails and on the dashboard |
| `BREVO_API_KEY` | (unset)           | Brevo API key. When set, email is sent through Brevo's HTTPS API (`api.brevo.com`) instead of SMTP — use this on hosts where outbound SMTP ports are blocked |
| `SMTP_HOST` | (unset)                 | SMTP server. Used only when `BREVO_API_KEY` is unset. If neither is set, email actions are logged to stdout instead of sent |
| `SMTP_PORT` | `587`                   | SMTP port |
| `SMTP_USER` | (unset)                 | SMTP username |
| `SMTP_PASS` | (unset)                 | SMTP password |
| `SMTP_FROM` | `SMTP_USER`             | From address |
| `SMTP_TLS`  | `false`                 | `true` for implicit TLS (port 465 style); otherwise STARTTLS is used when offered |

## Decrypting a note

Open `<your-instance>/decrypt`, paste the encrypted bundle from the handover
email, enter the passphrase, and click Decrypt. Everything happens locally in
your browser. The same bundle format is used by the server-side test helpers
(`EncryptNote` / `DecryptNote` in `crypto.go`), so the format is covered by
unit tests.

## Development

```bash
go test ./...
go vet ./...
```

## Roadmap

- TOTP / second factor for the admin account
- Multiple check-in intervals per contact group
- Webhook / Matrix / Telegram notifications in addition to email
- Optional PGP-encrypted handover emails
- Health endpoint authentication and Prometheus metrics
- i18n (the UI is English today)

## License

MIT — see [LICENSE](LICENSE).
