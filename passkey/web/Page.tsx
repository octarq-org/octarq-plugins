import { Fragment, useCallback, useEffect, useState } from "react";
import {
  ApiError,
  Button,
  Field,
  Input,
  LoadFailure,
  PageEmpty,
  PageRow,
  PageRows,
  PageSection,
  PageShell,
  Separator,
  Skeleton,
  req,
  useConfirm,
  useToast,
  useTranslation,
} from "@octarq/plugin-sdk";
import { KeyRound, Plus, Trash2 } from "lucide-react";
import {
  isPasskeySupported,
  prepareCreationOptions,
  serializeCreationCredential,
  type RawCreationPublicKey,
} from "./webauthn";

export interface PasskeyCredentialItem {
  id: number;
  name: string;
  createdAt: string;
  lastUsedAt: string | null;
}

const API_BASE = "/api/passkey/credentials";

function formatDate(value: string | null, neverLabel: string): string {
  if (!value) return neverLabel;
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return neverLabel;
  return date.toLocaleString();
}

export default function PasskeysPage() {
  const { t } = useTranslation();
  const toast = useToast();
  const confirm = useConfirm();

  const [items, setItems] = useState<PasskeyCredentialItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [status, setStatus] = useState<number | null>(null);
  const [name, setName] = useState("");
  const [adding, setAdding] = useState(false);
  const [deletingId, setDeletingId] = useState<number | null>(null);

  const supported = isPasskeySupported();

  const loadCredentials = useCallback(async () => {
    try {
      const data = await req<PasskeyCredentialItem[]>("GET", API_BASE);
      setItems(Array.isArray(data) ? data : []);
      setStatus(null);
      setLoading(false);
    } catch (err: unknown) {
      setStatus(err instanceof ApiError ? err.status : 0);
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadCredentials();
  }, [loadCredentials]);

  async function handleAdd(e: React.FormEvent) {
    e.preventDefault();
    const trimmed = name.trim();
    if (!trimmed || trimmed.length > 80) {
      toast.error(t("passkey.nameInvalid", "Enter a passkey name between 1 and 80 characters."));
      return;
    }
    if (!supported) {
      toast.error(t("passkey.unsupported", "This browser does not support passkeys."));
      return;
    }

    setAdding(true);
    try {
      const beginRes = await fetch(`${API_BASE}/register/begin`, {
        method: "POST",
        credentials: "include",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: trimmed }),
      });
      if (!beginRes.ok) {
        toast.error(t("passkey.addFailed", "Could not register passkey. Try again."));
        return;
      }
      const beginData = (await beginRes.json()) as { publicKey?: RawCreationPublicKey };
      if (!beginData.publicKey) {
        toast.error(t("passkey.addFailed", "Could not register passkey. Try again."));
        return;
      }

      const credential = await navigator.credentials.create({
        publicKey: prepareCreationOptions(beginData.publicKey),
      });
      if (!credential || credential.type !== "public-key") {
        toast.error(t("passkey.addFailed", "Could not register passkey. Try again."));
        return;
      }

      const finishRes = await fetch(`${API_BASE}/register/finish`, {
        method: "POST",
        credentials: "include",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(serializeCreationCredential(credential as PublicKeyCredential)),
      });
      if (!finishRes.ok) {
        if (finishRes.status === 409) {
          toast.error(t("passkey.duplicate", "This passkey is already registered."));
        } else {
          toast.error(t("passkey.addFailed", "Could not register passkey. Try again."));
        }
        return;
      }

      setName("");
      toast.success(t("passkey.added", "Passkey added."));
      await loadCredentials();
    } catch {
      toast.error(t("passkey.addFailed", "Could not register passkey. Try again."));
    } finally {
      setAdding(false);
    }
  }

  async function handleDelete(item: PasskeyCredentialItem) {
    const ok = await confirm({
      message: t("passkey.confirmDelete", "Delete this passkey? You will not be able to sign in with it again."),
      danger: true,
    });
    if (!ok) return;

    setDeletingId(item.id);
    try {
      await req("DELETE", `${API_BASE}/${item.id}`);
      toast.success(t("passkey.deleted", "Passkey deleted."));
      await loadCredentials();
    } catch {
      toast.error(t("passkey.deleteFailed", "Could not delete passkey."));
    } finally {
      setDeletingId(null);
    }
  }

  if (status !== null) {
    return (
      <PageShell
        title={t("passkey.pageTitle", "Passkeys")}
        description={t("passkey.pageDesc", "Use device biometrics or security keys to sign in without a password.")}
      >
        <LoadFailure
          status={status}
          feature="Passkeys"
          description={t("passkey.pageDesc", "Use device biometrics or security keys to sign in without a password.")}
          onRetry={() => void loadCredentials()}
        />
      </PageShell>
    );
  }

  return (
    <PageShell
      title={t("passkey.pageTitle", "Passkeys")}
      description={t("passkey.pageDesc", "Use device biometrics or security keys to sign in without a password.")}
    >
      <div className="space-y-6">
        <PageSection
          title={t("passkey.addSectionTitle", "Add a passkey")}
          description={t("passkey.addSectionDesc", "Give this device or security key a clear name.")}
        >
          <form onSubmit={(e) => void handleAdd(e)} className="flex flex-col gap-3 sm:flex-row sm:items-end">
            <div className="flex-1">
              <Field label={t("passkey.nameLabel", "Passkey name")}>
                <Input
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  maxLength={80}
                  placeholder={t("passkey.namePlaceholder", "MacBook Touch ID")}
                  disabled={adding || !supported}
                />
              </Field>
            </div>
            <Button type="submit" disabled={adding || !supported || name.trim().length === 0}>
              <Plus className="h-4 w-4" />
              {adding ? t("passkey.adding", "Adding...") : t("passkey.addButton", "Add passkey")}
            </Button>
          </form>
          {!supported && (
            <p className="mt-2 text-xs text-muted-foreground">
              {t("passkey.unsupported", "This browser does not support passkeys.")}
            </p>
          )}
        </PageSection>

        <PageSection
          title={t("passkey.listSectionTitle", "Your passkeys")}
          description={t("passkey.listSectionDesc", "Passkeys belong to your account across all workspaces.")}
        >
          {loading ? (
            <PageRows>
              {Array.from({ length: 3 }).map((_, idx) => (
                <Fragment key={idx}>
                  {idx > 0 && <Separator />}
                  <PageRow
                    title={<Skeleton className="h-4 w-40" />}
                    control={<Skeleton className="h-8 w-20 rounded-[var(--radius)]" />}
                  />
                </Fragment>
              ))}
            </PageRows>
          ) : items.length === 0 ? (
            <PageEmpty
              icon={<KeyRound className="h-8 w-8 text-foreground/30" />}
              title={t("passkey.emptyTitle", "No passkeys yet")}
              detail={t("passkey.emptyDesc", "Add a passkey above to sign in with biometrics or a security key.")}
            />
          ) : (
            <PageRows>
              {items.map((item, idx) => (
                <Fragment key={item.id}>
                  {idx > 0 && <Separator />}
                  <PageRow
                    title={<span className="truncate">{item.name}</span>}
                    description={
                      <>
                        {t("passkey.createdLabel", "Added")}: {formatDate(item.createdAt, t("passkey.neverUsed", "Never"))}
                        {" · "}
                        {t("passkey.lastUsedLabel", "Last used")}:{" "}
                        {formatDate(item.lastUsedAt, t("passkey.neverUsed", "Never"))}
                      </>
                    }
                    control={
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        disabled={deletingId === item.id}
                        onClick={() => void handleDelete(item)}
                      >
                        <Trash2 className="h-4 w-4" />
                        {t("passkey.deleteButton", "Delete")}
                      </Button>
                    }
                  />
                </Fragment>
              ))}
            </PageRows>
          )}
        </PageSection>
      </div>
    </PageShell>
  );
}
