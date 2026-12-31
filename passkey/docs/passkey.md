---
title: Passkeys
description: Register WebAuthn passkeys on your account and sign in without a password.
category: operations
order: 26
routes:
  - /personal/passkeys
---

Use **Passkeys** to sign in to Octarq with your device biometrics or a hardware security key.

Open **Passkeys** in the sidebar at `/personal/passkeys`.

:::note
Passkeys belong to your user account, not to a single workspace.
:::

## Add a passkey

1. Open **Passkeys** at `/personal/passkeys`.
2. Enter a name for your device or security key (1 to 80 characters).
3. Click **Add passkey**.
4. Approve the browser prompt with Touch ID, Face ID, Windows Hello, or your security key.

The new passkey appears in your list right away.

## Sign in with a passkey

1. Open the Octarq sign-in page.
2. Click **Sign in with passkey**.
3. Select your Octarq passkey in the browser prompt and approve it.

If two-factor authentication (TOTP) is enabled on your account, Octarq asks for your 6-digit verification code after the passkey check succeeds.

## Remove a passkey

1. Open **Passkeys** at `/personal/passkeys`.
2. Find the passkey you want to remove.
3. Click **Delete** and confirm.

After you delete a passkey, you cannot use it to sign in again.
