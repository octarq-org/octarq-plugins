# Octarq Passkey Plugin

WebAuthn passkey sign-in and personal passkey credential management for [Octarq](https://github.com/octarq-org/octarq).

## Features

- Discoverable passkey sign-in from the Octarq login page (`POST /api/auth/passkey/login/begin`, `POST /api/auth/passkey/login/finish`)
- Personal passkey management at `/personal/passkeys` (`GET /api/passkey/credentials`, `POST /api/passkey/credentials/register/begin`, `POST /api/passkey/credentials/register/finish`, `DELETE /api/passkey/credentials/{id}`)
- Per-request Relying Party ID and Origin derived strictly from the request host and scheme
- One-time 5-minute WebAuthn ceremony challenges bound to HttpOnly cookies and backed by `ctx.Cache`
- Core policy enforcement via `ctx.LoginVerified` (email verification, workspace membership, TOTP second factor, session cookie, audit log)

## Usage

```bash
OCTARQ_PLUGINS='[
  {"go":"github.com/octarq-org/octarq-plugins/passkey","npm":"@octarq/plugin-passkey"}
]' make plugin-build
```
