import { Field, Input, Textarea, Modal, Button, Select, FormError, buttonVariants, openIntegrationConfig, toast, useTranslation } from "@octarq/plugin-sdk";
import { useCallback, useEffect, useState, useRef } from "react";
import { NavLink } from "react-router-dom";
import { mailApi, MailContact } from "../api";
import { CheckCircle, Save, AlertTriangle } from "lucide-react";
import { ReplyDraft } from "./types";

export function Compose({
  draft,
  onClose,
  onDraftSaved,
}: {
  draft?: ReplyDraft;
  onClose: () => void;
  onDraftSaved?: () => void;
}) {
  const [draftId, setDraftId] = useState<number | undefined>(draft?.id);
  const [to, setTo] = useState(draft?.to ?? "");
  const [from, setFrom] = useState("");
  const [subject, setSubject] = useState(draft?.subject ?? "");
  const [text, setText] = useState(draft?.text ?? "");
  const [smtpSenderId, setSmtpSenderId] = useState<number>(0);
  const [senderSource, setSenderSource] = useState<"local" | "integration" | null>(null);
  const [senders, setSenders] = useState<any[]>([]);
  const [loadingSenders, setLoadingSenders] = useState(true);
  const [err, setErr] = useState<string | { message?: string; status?: number; requestId?: string }>("");
  const [ok, setOk] = useState(false);
  const [autoWrapLinksEnabled, setAutoWrapLinksEnabled] = useState(false);
  const [trackLinks, setTrackLinks] = useState(false);

  const [contacts, setContacts] = useState<MailContact[]>([]);
  const [showSuggestions, setShowSuggestions] = useState(false);
  const toContainerRef = useRef<HTMLDivElement>(null);
  const blurTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const mountedRef = useRef(true);
  const { t } = useTranslation();

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      if (blurTimerRef.current) clearTimeout(blurTimerRef.current);
    };
  }, []);

  const loadSenders = useCallback(async (preferredId?: number) => {
    setLoadingSenders(true);
    try {
      const res = await fetch("/api/vault/items?provider_type=communication", {
        credentials: "same-origin",
      });
      if (res.status === 404) {
        const list = await mailApi.smtpSenders();
        if (!mountedRef.current) return;
        setSenderSource("local");
        setSenders(list);
        const preferred =
          (preferredId ? list.find((s: any) => s.id === preferredId) : undefined) ||
          list[0];
        setSmtpSenderId(preferred ? preferred.id : 0);
        return;
      }
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      const raw = Array.isArray(data) ? data : (data?.body ?? []);
      const commSenders = (Array.isArray(raw) ? raw : []).filter(
        (item: any) => item.provider === "smtp" || item.provider === "resend"
      );
      if (!mountedRef.current) return;
      setSenderSource("integration");
      setSenders(commSenders);
      const preferred =
        (preferredId ? commSenders.find((s: any) => s.id === preferredId) : undefined) ||
        commSenders.find((s: any) => s.isDefault) ||
        commSenders[0];
      setSmtpSenderId(preferred ? preferred.id : 0);
    } catch {
      if (!mountedRef.current) return;
      setSenderSource(null);
      setSenders([]);
      setSmtpSenderId(0);
    } finally {
      if (mountedRef.current) setLoadingSenders(false);
    }
  }, []);

  useEffect(() => {
    void loadSenders();

    mailApi.settings().then((s: any) => {
      if (mountedRef.current && s.autoWrapLinks) {
        setAutoWrapLinksEnabled(true);
        setTrackLinks(true);
      }
    }).catch(() => {});
  }, [loadSenders]);

  async function handleConfigureSmtp() {
    const res = await openIntegrationConfig({
      category: "communication",
      provider: "smtp",
      mode: "create",
    });
    if (res.saved) {
      await loadSenders(res.itemId);
    }
  }

  useEffect(() => {
    if (!to.trim()) {
      mailApi.contacts({ limit: 5 }).then(setContacts).catch(() => {});
      return;
    }
    const timer = setTimeout(() => {
      mailApi.contacts({ query: to.trim(), limit: 5 }).then(setContacts).catch(() => {});
    }, 150);
    return () => clearTimeout(timer);
  }, [to]);

  async function handleSaveDraft() {
    try {
      const res = await mailApi.saveDraft({
        id: draftId,
        to,
        subject,
        text,
      });
      setDraftId(res.id);
      toast.success(t("mail.draftSaved"));
      onDraftSaved?.();
    } catch (e: any) {
      toast.error(e.message || "Failed to save draft");
    }
  }

  async function send() {
    setErr("");
    try {
      await mailApi.sendEmail({
        to: to.split(",").map((s) => s.trim()).filter(Boolean),
        from,
        subject,
        text,
        smtpSenderId: smtpSenderId || undefined,
        smtpSenderSource: senderSource ?? undefined,
        trackLinks: autoWrapLinksEnabled ? trackLinks : false,
      });
      if (draftId) {
        mailApi.deleteDraft(draftId).catch(() => {});
      }
      setOk(true);
    } catch (e: any) {
      setErr(e);
    }
  }

  function selectContact(c: MailContact) {
    setTo(c.address);
    setShowSuggestions(false);
  }

  return (
    <Modal title={t("mail.composeMail")} onClose={onClose}>
      {ok ? (
        <div className="py-6 text-center space-y-4">
          <div className="h-12 w-12 rounded-full bg-success-bg border border-success-border flex items-center justify-center text-success-fg mx-auto">
            <CheckCircle className="h-6 w-6" />
          </div>
          <p className="text-foreground font-semibold">{t("mail.messageSent")}</p>
          <Button variant="primary" onClick={onClose} >
            {t("mail.done")}
          </Button>
        </div>
      ) : (
        <div className="space-y-4">
          {!loadingSenders && senders.length === 0 ? (
            <div className="rounded-lg border border-warning-border bg-warning-bg p-4 text-xs text-foreground space-y-3">
              <div className="flex items-start gap-2.5">
                <AlertTriangle className="h-4 w-4 text-warning-fg shrink-0 mt-0.5" />
                <div className="space-y-1">
                  <p className="font-semibold text-foreground">
                    {t("settings.noSmtpSenders")}
                  </p>
                  <p className="text-muted-foreground">
                    {senderSource === "local"
                      ? t("settings.smtpLocalSenderHint", "Add a local SMTP sender in Outgoing Gateways, then return here.")
                      : t("settings.integrationsHubBanner")}
                  </p>
                </div>
              </div>
              {senderSource === "integration" && (
                <div className="flex flex-wrap items-center gap-2">
                  <Button
                    type="button"
                    variant="primary"
                    size="sm"
                    onClick={() => void handleConfigureSmtp()}
                  >
                    {t("settings.addSmtp")}
                  </Button>
                  <NavLink
                    to="/settings/integrations?category=communication"
                    className={buttonVariants({ variant: "outline", size: "sm" })}
                  >
                    {t("settings.openIntegrationsHub")} →
                  </NavLink>
                </div>
              )}
            </div>
          ) : (
            <Field label={t("mail.smtpConnection")} hint={t("mail.smtpConnectionHint")}>
              <Select
                className="text-sm"
                value={String(smtpSenderId)}
                onValueChange={(v) => setSmtpSenderId(Number(v))}
                options={senders.map((s) => {
                  const detail =
                    s.metadata?.fromEmail ||
                    s.fromEmail ||
                    s.summary ||
                    s.metadata?.smtpHost ||
                    s.provider;
                  return {
                    value: String(s.id),
                    label: detail ? `${s.name} (${detail})` : s.name,
                  };
                })}
              />
            </Field>
          )}
          <Field label={t("mail.fromOverride")} hint={t("mail.fromOverrideHint")}>
            <Input className="font-mono text-sm" value={from} onChange={(e) => setFrom(e.target.value)} placeholder={t("mail.fromPlaceholder")} />
          </Field>
          <div ref={toContainerRef} className="relative">
            <Field label={t("mail.toRecipients")} hint={t("mail.toHint")}>
              <Input
                className="font-mono text-sm"
                value={to}
                onChange={(e) => {
                  setTo(e.target.value);
                  setShowSuggestions(true);
                }}
                onFocus={() => setShowSuggestions(true)}
                onBlur={() => {
                  blurTimerRef.current = setTimeout(() => setShowSuggestions(false), 200);
                }}
                placeholder={t("mail.toPlaceholder")}
                required
              />
            </Field>
            {showSuggestions && contacts.length > 0 && (
              <div className="absolute left-0 right-0 top-full mt-1 z-30 bg-card border border-border rounded-lg shadow-lg overflow-hidden divide-y divide-border">
                {contacts.map((c) => (
                  <button
                    key={c.id}
                    type="button"
                    className="px-3.5 py-2 text-left text-xs hover:bg-well transition-colors flex items-center justify-between cursor-pointer"
                    onMouseDown={(e) => {
                      e.preventDefault();
                      selectContact(c);
                    }}
                  >
                    <span className="font-mono text-foreground">{c.name ? `${c.name} <${c.address}>` : c.address}</span>
                    <span className="text-[10px] text-muted-foreground font-mono">{c.interactionCount}</span>
                  </button>
                ))}
              </div>
            )}
          </div>
          <Field label={t("mail.subjectTitle")}>
            <Input className="text-sm" value={subject} onChange={(e) => setSubject(e.target.value)} placeholder={t("mail.subjectPlaceholder")} required />
          </Field>
          <Field label={t("mail.bodyLabel")}>
            <Textarea className="text-sm font-sans" rows={6} value={text} onChange={(e) => setText(e.target.value)} placeholder={t("mail.bodyPlaceholder")} required />
          </Field>
          {autoWrapLinksEnabled && (
            <label className="flex items-center gap-2 cursor-pointer text-[13px] text-foreground select-none">
              <Input
                type="checkbox"
                checked={trackLinks}
                onChange={(e) => setTrackLinks(e.target.checked)}
                className="h-4 w-4 rounded border-border accent-primary"
              />
              <span>{t("mail.trackLinks")}</span>
            </label>
          )}
          {err && <FormError err={err} />}
          <div className="flex items-center justify-between gap-2.5 pt-4 border-t border-border">
            <Button
              variant="outline"
              type="button"
              onClick={handleSaveDraft}
              className="text-xs py-1.5 px-3 gap-1.5"
            >
              <Save className="h-3.5 w-3.5" />
              {t("mail.saveDraft")}
            </Button>
            <div className="flex gap-2">
              <Button variant="ghost" onClick={onClose}>
                {t("mail.cancel")}
              </Button>
              <Button variant="primary" onClick={send} disabled={!to || !subject || senders.length === 0}>
                {t("mail.sendMail")}
              </Button>
            </div>
          </div>
        </div>
      )}
    </Modal>
  );
}
