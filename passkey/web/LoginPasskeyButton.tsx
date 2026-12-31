import { useState } from "react";
import { Button, useTranslation } from "@octarq/plugin-sdk";
import { KeyRound } from "lucide-react";
import {
  isPasskeySupported,
  prepareRequestOptions,
  serializeAssertionCredential,
  type RawRequestPublicKey,
} from "./webauthn";

export interface LoginPasskeyButtonProps {
  onNavigate?: (url: string) => void;
}

export default function LoginPasskeyButton({ onNavigate }: LoginPasskeyButtonProps = {}) {
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  if (!isPasskeySupported()) {
    return null;
  }

  async function handleSignIn() {
    if (busy) return;
    setBusy(true);
    setError("");

    try {
      const beginRes = await fetch("/api/auth/passkey/login/begin", {
        method: "POST",
        credentials: "include",
      });
      if (!beginRes.ok) {
        setError(t("passkey.signInFailed", "Passkey sign-in failed. Try again."));
        return;
      }
      const beginData = (await beginRes.json()) as { publicKey?: RawRequestPublicKey };
      if (!beginData.publicKey) {
        setError(t("passkey.signInFailed", "Passkey sign-in failed. Try again."));
        return;
      }

      const credential = await navigator.credentials.get({
        publicKey: prepareRequestOptions(beginData.publicKey),
      });
      if (!credential || credential.type !== "public-key") {
        setError(t("passkey.signInFailed", "Passkey sign-in failed. Try again."));
        return;
      }

      const finishRes = await fetch("/api/auth/passkey/login/finish", {
        method: "POST",
        credentials: "include",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(serializeAssertionCredential(credential as PublicKeyCredential)),
      });
      if (!finishRes.ok) {
        setError(t("passkey.signInFailed", "Passkey sign-in failed. Try again."));
        return;
      }
      const finishData = (await finishRes.json()) as { ok?: boolean; twoFactorRequired?: boolean };
      if (!finishData.ok) {
        setError(t("passkey.signInFailed", "Passkey sign-in failed. Try again."));
        return;
      }

      const target = finishData.twoFactorRequired ? "/admin/?twofa=1" : "/admin/";
      if (onNavigate) {
        onNavigate(target);
      } else {
        window.location.assign(target);
      }
    } catch {
      setError(t("passkey.signInFailed", "Passkey sign-in failed. Try again."));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="mt-3 space-y-2">
      <Button
        type="button"
        variant="secondary"
        className="h-11 w-full"
        disabled={busy}
        onClick={() => void handleSignIn()}
      >
        <KeyRound className="h-4 w-4" />
        {busy
          ? t("passkey.signingIn", "Checking passkey...")
          : t("passkey.signInButton", "Sign in with passkey")}
      </Button>
      {error && (
        <p role="alert" className="text-center text-xs text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}
