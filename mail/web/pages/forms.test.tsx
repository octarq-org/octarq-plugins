// @vitest-environment happy-dom
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { cleanup, render, screen, waitFor, fireEvent } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { ConfirmProvider, RoleProvider, I18nProvider, IntegrationConfigProvider, type IntegrationConfigFn, registerUIPlugin, resetRegistry } from "@octarq/plugin-sdk";
import mailPlugin from "../index";
import { Compose } from "./Compose";
import { MailboxEditor } from "./MailboxEditor";
import { SMTPSenders } from "./SMTPSenders";
import { SuppressionList } from "./SuppressionList";
import { SMTPSender, Mailbox, MailSuppression } from "../api";

function jsonResponse(body: unknown, status = 200) {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
    headers: { get: (name: string) => (name === "content-type" ? "application/json" : null) },
  };
}

const mockSenders: SMTPSender[] = [
  {
    id: 1,
    name: "Corporate Mailgun",
    host: "smtp.mailgun.org",
    port: 587,
    user: "postmaster@acme.com",
    fromEmail: "noreply@acme.com",
    passSet: true,
    createdAt: "2026-01-01T00:00:00Z",
  },
];

const mockIntegrations = [
  {
    id: 1,
    name: "Corporate Mailgun",
    provider: "smtp",
    providerType: "communication",
    configured: true,
    isDefault: true,
    metadata: {
      fromEmail: "noreply@acme.com",
      fromName: "Acme Mail",
      smtpHost: "smtp.mailgun.org",
      smtpPort: 587,
    },
  },
  {
    id: 2,
    name: "Transactional Resend",
    provider: "resend",
    providerType: "communication",
    configured: true,
    metadata: {
      fromEmail: "alerts@acme.com",
    },
  },
  {
    id: 3,
    name: "Bare SMTP",
    provider: "smtp",
    providerType: "communication",
    configured: false,
  },
];

const mockMailbox: Mailbox = {
  id: 10,
  address: "support@acme.com",
  note: "Customer support queue",
  enabled: true,
  unread: 3,
};

const mockSuppressions: MailSuppression[] = [
  {
    id: 1,
    address: "hardbounce@invalid.com",
    reason: "hard_bounce",
    source: "smtp",
    count: 2,
    createdAt: "2026-05-01T00:00:00Z",
    updatedAt: "2026-05-01T00:00:00Z",
  },
  {
    id: 2,
    address: "complaint@spam.com",
    reason: "complaint",
    source: "fbl",
    count: 1,
    createdAt: "2026-05-02T00:00:00Z",
    updatedAt: "2026-05-02T00:00:00Z",
  },
  {
    id: 3,
    address: "manual@blocked.com",
    reason: "manual",
    source: "admin",
    count: 1,
    createdAt: "2026-05-03T00:00:00Z",
    updatedAt: "2026-05-03T00:00:00Z",
  },
];

const testResources = {
  en: {
    uiCommon: {
      confirm: "Confirm",
      cancel: "Cancel",
    },
    settings: {
      noSmtpConfigured: "No SMTP outgoing senders configured.",
      noSmtpSenders: "No SMTP outgoing senders configured.",
      smtpPasswordSet: "password set",
      smtpNoPassword: "no password",
      integrationsHubBanner: "Manage third-party credentials and cloud provider integrations centrally.",
      openIntegrationsHub: "Integrations Hub",
      addSmtpSender: "Add SMTP Sender",
      addSmtp: "Add SMTP",
      test: "Test",
      editSmtp: "Edit SMTP",
      remove: "Remove",
      cancel: "Cancel",
      save: "Save",
      confirmRemoveSmtp: "Remove this SMTP sender?",
      modifySmtpRelay: "Edit SMTP Sender",
      configureSmtpRelay: "Add SMTP Sender",
      senderConnectionName: "Connection Name",
      senderConnectionPlaceholder: "e.g. Corporate SMTP",
      smtpHostLabel: "SMTP Host",
      smtpPortLabel: "Port",
      smtpUsernameLabel: "Username",
      smtpUsernamePlaceholder: "e.g. postmaster@domain.com",
      smtpPasswordLabel: "Password",
      smtpFromEmailLabel: "From Email",
      senderLeavePasswordBlank: "Leave blank to keep existing password",
      saveRelay: "Save",
      saving: "Saving...",
      saveSettings: "Save Settings",
      saved: "Saved.",
    },
  },
};

function renderWithProviders(ui: React.ReactElement, integrationHandler?: IntegrationConfigFn) {
  const content = <ConfirmProvider>{ui}</ConfirmProvider>;
  return render(
    <MemoryRouter>
      <I18nProvider resources={testResources}>
        <RoleProvider value={{ role: "admin", isInstanceAdmin: true }}>
          {integrationHandler ? (
            <IntegrationConfigProvider handler={integrationHandler}>{content}</IntegrationConfigProvider>
          ) : (
            content
          )}
        </RoleProvider>
      </I18nProvider>
    </MemoryRouter>
  );
}

describe("Mail Forms", () => {
  let fetchMock: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    cleanup();
    resetRegistry();
    registerUIPlugin(mailPlugin);

    fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const method = (init?.method ?? "GET").toUpperCase();
      const rawUrl = typeof input === "string" ? input : input instanceof URL ? input.toString() : (input as Request).url;
      const urlObj = new URL(rawUrl, "http://localhost");
      const path = urlObj.pathname;

      if (method === "GET" && path === "/api/vault/items") {
        return jsonResponse(mockIntegrations);
      }
      if (method === "POST" && path.startsWith("/api/vault/items/") && path.endsWith("/test")) {
        return jsonResponse({ ok: true, message: "Sent test email via Corporate Mailgun." });
      }

      if (method === "GET" && path === "/api/smtp-senders") {
        return jsonResponse(mockSenders);
      }
      if (method === "POST" && path === "/api/smtp-senders") {
        const body = init?.body ? JSON.parse(init.body as string) : {};
        return jsonResponse({ id: 2, ...body, passSet: !!body.pass, createdAt: new Date().toISOString() });
      }
      if (method === "PUT" && path.startsWith("/api/smtp-senders/")) {
        const body = init?.body ? JSON.parse(init.body as string) : {};
        return jsonResponse({ id: 1, ...body, passSet: true });
      }
      if (method === "DELETE" && path.startsWith("/api/smtp-senders/")) {
        return jsonResponse({ ok: true });
      }
      if (method === "POST" && path.endsWith("/test") && path.startsWith("/api/smtp-senders/")) {
        return jsonResponse({ ok: true });
      }

      if (method === "GET" && path === "/api/mail/settings") {
        return jsonResponse({ autoWrapLinks: true });
      }

      if (method === "POST" && path === "/api/emails/send") {
        return jsonResponse({ ok: true });
      }

      if (method === "GET" && path === "/api/mailboxes") {
        return jsonResponse([mockMailbox]);
      }
      if (method === "POST" && path === "/api/mailboxes") {
        const body = init?.body ? JSON.parse(init.body as string) : {};
        return jsonResponse({ id: 11, ...body, unread: 0 });
      }
      if (method === "PUT" && path === "/api/mailboxes/10") {
        const body = init?.body ? JSON.parse(init.body as string) : {};
        return jsonResponse({ ...mockMailbox, ...body });
      }
      if (method === "DELETE" && path === "/api/mailboxes/10") {
        return jsonResponse({ ok: true });
      }

      if (method === "GET" && path === "/api/mail/suppressions") {
        return jsonResponse(mockSuppressions);
      }
      if (method === "POST" && path === "/api/mail/suppressions") {
        const body = init?.body ? JSON.parse(init.body as string) : {};
        return jsonResponse({
          id: 4,
          address: body.address,
          reason: "manual",
          source: "admin",
          count: 1,
          createdAt: new Date().toISOString(),
          updatedAt: new Date().toISOString(),
        });
      }
      if (method === "DELETE" && path.startsWith("/api/mail/suppressions/")) {
        return jsonResponse({ ok: true });
      }

      throw new Error(`Unhandled fetch in Mail test: ${method} ${rawUrl}`);
    });
    vi.stubGlobal("fetch", fetchMock);
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  describe("Compose", () => {
    it("renders compose modal, validates required fields, and sends email successfully", async () => {
      const onClose = vi.fn();

      renderWithProviders(<Compose onClose={onClose} />);

      expect(screen.getByText("Compose mail")).toBeDefined();
      expect((screen.getByRole("button", { name: "Send mail" }) as HTMLButtonElement).disabled).toBe(true);

      await waitFor(() => {
        expect(screen.getByRole("checkbox")).toBeDefined();
        expect(screen.getAllByText("Corporate Mailgun (noreply@acme.com)").length).toBeGreaterThan(0);
      });
      expect(document.body.textContent).not.toContain("undefined");

      const toInput = screen.getByPlaceholderText("hello@world.com");
      fireEvent.change(toInput, {
        target: { value: "alice@example.com, bob@example.com" },
      });
      const subjectInput = screen.getByPlaceholderText("Subject line");
      fireEvent.change(subjectInput, {
        target: { value: "Important System Update" },
      });
      fireEvent.change(screen.getByPlaceholderText("Type email content here…"), {
        target: { value: "Hello team,\nPlease read https://example.com/update" },
      });
      fireEvent.change(screen.getByPlaceholderText("e.g. custom@domain.com"), {
        target: { value: "team@acme.com" },
      });

      const sendBtn = screen.getByRole("button", { name: "Send mail" });
      expect((sendBtn as HTMLButtonElement).disabled).toBe(false);
      fireEvent.click(sendBtn);

      await waitFor(() => {
        expect(screen.getByText("Message sent.")).toBeDefined();
      });

      const sendCall = fetchMock.mock.calls.find(c => {
        const url = typeof c[0] === "string" ? c[0] : (c[0] as Request).url;
        return url.includes("/api/emails/send");
      });
      expect(sendCall).toBeDefined();
      const payload = JSON.parse(sendCall![1]?.body as string);
      expect(payload).toMatchObject({
        to: ["alice@example.com", "bob@example.com"],
        from: "team@acme.com",
        subject: "Important System Update",
        text: "Hello team,\nPlease read https://example.com/update",
        smtpSenderId: 1,
        smtpSenderSource: "integration",
        trackLinks: true,
      });

      fireEvent.click(screen.getByRole("button", { name: "Done" }));
      expect(onClose).toHaveBeenCalledTimes(1);
    });

    it("cancels compose when cancel button is clicked", async () => {
      const onClose = vi.fn();
      renderWithProviders(<Compose onClose={onClose} />);

      fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
      expect(onClose).toHaveBeenCalledTimes(1);
    });

    it("pre-fills draft reply data", async () => {
      renderWithProviders(
        <Compose
          draft={{ to: "customer@example.com", subject: "Re: Order #1234" }}
          onClose={vi.fn()}
        />
      );

      const toInput = screen.getByPlaceholderText("hello@world.com") as HTMLInputElement;
      expect(toInput.value).toBe("customer@example.com");

      const subjectInput = screen.getByPlaceholderText("Subject line") as HTMLInputElement;
      expect(subjectInput.value).toBe("Re: Order #1234");
    });

    it("displays FormError when sending email fails", async () => {
      fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
        const method = (init?.method ?? "GET").toUpperCase();
        const rawUrl = typeof input === "string" ? input : input instanceof URL ? input.toString() : (input as Request).url;
        const urlObj = new URL(rawUrl, "http://localhost");
        const path = urlObj.pathname;

        if (method === "GET" && (path === "/api/vault/items" || path === "/api/smtp-senders")) return jsonResponse(mockIntegrations);
        if (method === "GET" && path === "/api/mail/settings") return jsonResponse({});
        if (method === "POST" && path === "/api/emails/send") {
          return jsonResponse({ message: "SMTP relay authentication failed" }, 400);
        }
        throw new Error(`Unhandled fetch: ${method} ${rawUrl}`);
      });

      renderWithProviders(<Compose onClose={vi.fn()} />);

      expect(screen.getByText("Compose mail")).toBeDefined();

      fireEvent.change(screen.getByPlaceholderText("hello@world.com"), { target: { value: "test@example.com" } });
      fireEvent.change(screen.getByPlaceholderText("Subject line"), { target: { value: "Test" } });

      const sendBtn = screen.getByRole("button", { name: "Send mail" });
      await waitFor(() => {
        expect((sendBtn as HTMLButtonElement).disabled).toBe(false);
      });
      fireEvent.click(sendBtn);

      await waitFor(() => {
        expect(screen.getByText("SMTP relay authentication failed")).toBeDefined();
      });
    });

    it("renders fail-closed callout, configures SMTP in-place, and reloads senders on save", async () => {
      let configured = false;
      const handler = vi.fn(async () => {
        configured = true;
        return { saved: true, itemId: 1, provider: "smtp" };
      });
      fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
        const method = (init?.method ?? "GET").toUpperCase();
        const rawUrl = typeof input === "string" ? input : input instanceof URL ? input.toString() : (input as Request).url;
        const urlObj = new URL(rawUrl, "http://localhost");
        const path = urlObj.pathname;
        if (method === "GET" && (path === "/api/vault/items" || path === "/api/smtp-senders")) {
          return jsonResponse(configured ? mockIntegrations : []);
        }
        if (method === "GET" && path === "/api/mail/settings") return jsonResponse({});
        throw new Error(`Unhandled fetch: ${method} ${rawUrl}`);
      });

      renderWithProviders(<Compose onClose={vi.fn()} />, handler);

      await waitFor(() => {
        expect(screen.getByText("No SMTP outgoing senders configured.")).toBeDefined();
        expect((screen.getByRole("button", { name: "Send mail" }) as HTMLButtonElement).disabled).toBe(true);
        expect(screen.getByRole("link", { name: /Integrations Hub/ })).toBeDefined();
      });

      fireEvent.click(screen.getByRole("button", { name: "Add SMTP" }));

      await waitFor(() => {
        expect(handler).toHaveBeenCalledWith({
          category: "communication",
          provider: "smtp",
          mode: "create",
        });
        expect(screen.getAllByText("Corporate Mailgun (noreply@acme.com)").length).toBeGreaterThan(0);
      });
    });

    it("falls back to local SMTP senders when Core Vault is absent", async () => {
      fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
        const method = (init?.method ?? "GET").toUpperCase();
        const rawUrl = typeof input === "string" ? input : input instanceof URL ? input.toString() : (input as Request).url;
        const urlObj = new URL(rawUrl, "http://localhost");
        const path = urlObj.pathname;

        if (method === "GET" && path === "/api/vault/items") return jsonResponse({ detail: "Not Found" }, 404);
        if (method === "GET" && path === "/api/smtp-senders") return jsonResponse(mockSenders);
        if (method === "GET" && path === "/api/mail/settings") return jsonResponse({});
        if (method === "POST" && path === "/api/emails/send") return jsonResponse({ ok: true });
        throw new Error(`Unhandled fetch: ${method} ${rawUrl}`);
      });

      renderWithProviders(<Compose onClose={vi.fn()} />);

      fireEvent.change(screen.getByPlaceholderText("hello@world.com"), { target: { value: "alice@example.com" } });
      fireEvent.change(screen.getByPlaceholderText("Subject line"), { target: { value: "Local relay" } });

      const sendBtn = screen.getByRole("button", { name: "Send mail" });
      await waitFor(() => {
        expect((sendBtn as HTMLButtonElement).disabled).toBe(false);
      });
      fireEvent.click(sendBtn);

      await waitFor(() => {
        const sendCall = fetchMock.mock.calls.find((c) => {
          const url = typeof c[0] === "string" ? c[0] : (c[0] as Request).url;
          return url.includes("/api/emails/send");
        });
        expect(sendCall).toBeDefined();
        const payload = JSON.parse(sendCall![1]?.body as string);
        expect(payload).toMatchObject({
          smtpSenderId: 1,
          smtpSenderSource: "local",
        });
      });
    });
  });

  describe("MailboxEditor", () => {
    it("renders new mailbox form, validates prefix & domain, and creates mailbox", async () => {
      const onSaved = vi.fn();
      const onClose = vi.fn();

      renderWithProviders(
        <MailboxEditor
          box={null}
          hosts={["acme.com", "mail.acme.com"]}
          onClose={onClose}
          onSaved={onSaved}
        />
      );

      expect(screen.getByText("Create mailbox")).toBeDefined();
      const prefixInput = screen.getByPlaceholderText("e.g. sales");
      const noteInput = screen.getByPlaceholderText("e.g. support operations");

      fireEvent.change(prefixInput, { target: { value: "hello" } });
      fireEvent.change(noteInput, { target: { value: "General contact inbox" } });

      const saveBtn = screen.getByRole("button", { name: "Save configuration" });
      fireEvent.click(saveBtn);

      await waitFor(() => {
        expect(onSaved).toHaveBeenCalledTimes(1);
      });
    });

    it("renders warning when no mail hosts are configured", async () => {
      renderWithProviders(
        <MailboxEditor
          box={null}
          hosts={[]}
          onClose={vi.fn()}
          onSaved={vi.fn()}
        />
      );

      expect(screen.getByText("No mail-enabled hosts. Configure your custom domain first.")).toBeDefined();
    });

    it("renders edit mailbox mode, updates note/enabled, and deletes mailbox with confirmation", async () => {
      const onSaved = vi.fn();

      renderWithProviders(
        <MailboxEditor
          box={mockMailbox}
          hosts={["acme.com"]}
          onClose={vi.fn()}
          onSaved={onSaved}
        />
      );

      expect(screen.getByText("Edit mailbox")).toBeDefined();
      const addressInput = screen.getByDisplayValue("support@acme.com") as HTMLInputElement;
      expect(addressInput.disabled).toBe(true);

      const noteInput = screen.getByPlaceholderText("e.g. support operations") as HTMLTextAreaElement;
      expect(noteInput.value).toBe("Customer support queue");

      fireEvent.change(noteInput, { target: { value: "Updated support queue note" } });

      const saveBtn = screen.getByRole("button", { name: "Save configuration" });
      fireEvent.click(saveBtn);

      await waitFor(() => {
        expect(onSaved).toHaveBeenCalledTimes(1);
      });

      const delBtn = screen.getByRole("button", { name: "Delete mailbox completely" });
      fireEvent.click(delBtn);

      await waitFor(() => {
        expect(screen.getByText("Delete mailbox support@acme.com and all its email messages?")).toBeDefined();
      });

      const confirmBtn = screen.getByRole("button", { name: "Confirm" });
      fireEvent.click(confirmBtn);

      await waitFor(() => {
        expect(screen.queryByText("Delete mailbox support@acme.com and all its email messages?")).toBeNull();
      });
    });
  });

  describe("SMTPSenders", () => {
    it("uses Core Vault with global integration modal for add/edit and hides local remove", async () => {
      const handler = vi.fn(async () => ({ saved: true, itemId: 1 }));
      renderWithProviders(<SMTPSenders />, handler);

      await waitFor(() => {
        expect(screen.getByText("Corporate Mailgun")).toBeDefined();
        expect(screen.getByText("noreply@acme.com via smtp.mailgun.org:587")).toBeDefined();
        expect(screen.getByText("alerts@acme.com")).toBeDefined();
        expect(screen.getByText("Bare SMTP")).toBeDefined();
        expect(screen.getAllByText("password set").length).toBeGreaterThan(0);
        expect(screen.getByText("no password")).toBeDefined();
        expect(screen.getByText("Manage third-party credentials and cloud provider integrations centrally.")).toBeDefined();
      });

      expect(document.body.textContent).not.toContain("undefined");
      expect(screen.getAllByText(/Integrations Hub/).length).toBeGreaterThan(0);
      expect(screen.queryByRole("button", { name: "Remove" })).toBeNull();

      fireEvent.click(screen.getAllByRole("button", { name: "Test" })[0]);

      await waitFor(() => {
        const tested = fetchMock.mock.calls.some((c) => {
          const url = typeof c[0] === "string" ? c[0] : (c[0] as Request).url;
          return url.includes("/api/vault/items/1/test");
        });
        expect(tested).toBe(true);
      });

      const vaultCallsBefore = fetchMock.mock.calls.filter((c) => String(c[0]).includes("/api/vault/items?provider_type=communication")).length;
      fireEvent.click(screen.getByRole("button", { name: "Add SMTP" }));
      await waitFor(() => {
        expect(handler).toHaveBeenCalledWith({
          category: "communication",
          provider: "smtp",
          mode: "create",
        });
        expect(fetchMock.mock.calls.filter((c) => String(c[0]).includes("/api/vault/items?provider_type=communication")).length).toBeGreaterThan(vaultCallsBefore);
      });

      fireEvent.click(screen.getAllByRole("button", { name: "Edit SMTP" })[0]);
      await waitFor(() => {
        expect(handler).toHaveBeenCalledWith({
          category: "communication",
          provider: "smtp",
          itemId: 1,
          mode: "edit",
        });
      });

      fireEvent.click(screen.getAllByRole("button", { name: "Edit SMTP" })[1]);
      await waitFor(() => {
        expect(handler).toHaveBeenCalledWith({
          category: "communication",
          provider: "resend",
          itemId: 2,
          mode: "edit",
        });
      });
    });

    it("unwraps { body: [...] } envelope from Core Vault API", async () => {
      fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
        const method = (init?.method ?? "GET").toUpperCase();
        const rawUrl = typeof input === "string" ? input : input instanceof URL ? input.toString() : (input as Request).url;
        const urlObj = new URL(rawUrl, "http://localhost");
        if (method === "GET" && urlObj.pathname === "/api/vault/items" && urlObj.searchParams.get("provider_type") === "communication") {
          return jsonResponse({ body: mockIntegrations });
        }
        throw new Error(`Unhandled fetch: ${method} ${rawUrl}`);
      });

      renderWithProviders(<SMTPSenders />);

      await waitFor(() => {
        expect(screen.getByText("Corporate Mailgun")).toBeDefined();
      });
    });

    it("renders empty state with in-place Add SMTP action and Integrations Hub link when Core Vault has no senders", async () => {
      const handler = vi.fn(async () => ({ saved: false }));
      fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
        const method = (init?.method ?? "GET").toUpperCase();
        const rawUrl = typeof input === "string" ? input : input instanceof URL ? input.toString() : (input as Request).url;
        const urlObj = new URL(rawUrl, "http://localhost");
        const path = urlObj.pathname;
        if (method === "GET" && path === "/api/vault/items") return jsonResponse([]);
        throw new Error(`Unhandled fetch: ${method} ${rawUrl}`);
      });

      renderWithProviders(<SMTPSenders />, handler);

      await waitFor(() => {
        expect(screen.getByText("No SMTP outgoing senders configured.")).toBeDefined();
        expect(screen.getAllByText(/Integrations Hub/).length).toBeGreaterThan(0);
      });

      const vaultCallsBefore = fetchMock.mock.calls.length;
      fireEvent.click(screen.getAllByRole("button", { name: "Add SMTP" })[0]);
      await waitFor(() => {
        expect(handler).toHaveBeenCalledWith({
          category: "communication",
          provider: "smtp",
          mode: "create",
        });
      });
      expect(fetchMock.mock.calls.length).toBe(vaultCallsBefore);
    });

    it("serves the local sender registry when Core Vault is absent", async () => {
      fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
        const method = (init?.method ?? "GET").toUpperCase();
        const rawUrl = typeof input === "string" ? input : input instanceof URL ? input.toString() : (input as Request).url;
        const urlObj = new URL(rawUrl, "http://localhost");
        const path = urlObj.pathname;

        if (method === "GET" && path === "/api/vault/items") return jsonResponse({ detail: "Not Found" }, 404);
        if (method === "GET" && path === "/api/smtp-senders") return jsonResponse(mockSenders);
        if (method === "POST" && path === "/api/smtp-senders/1/test") return jsonResponse({ ok: true });
        if (method === "POST" && path === "/api/smtp-senders") {
          const body = init?.body ? JSON.parse(init.body as string) : {};
          return jsonResponse({ id: 2, ...body, passSet: true, createdAt: new Date().toISOString() });
        }
        throw new Error(`Unhandled fetch: ${method} ${rawUrl}`);
      });

      renderWithProviders(<SMTPSenders />);

      await waitFor(() => {
        expect(screen.getByText("Corporate Mailgun")).toBeDefined();
        expect(screen.getByText("noreply@acme.com via smtp.mailgun.org:587")).toBeDefined();
        expect(screen.getByRole("button", { name: "Add SMTP" })).toBeDefined();
        expect(screen.getByRole("button", { name: "Edit SMTP" })).toBeDefined();
      });

      fireEvent.click(screen.getByRole("button", { name: "Test" }));
      await waitFor(() => {
        const tested = fetchMock.mock.calls.some((c) => {
          const url = typeof c[0] === "string" ? c[0] : (c[0] as Request).url;
          return url.includes("/api/smtp-senders/1/test");
        });
        expect(tested).toBe(true);
      });

      fireEvent.click(screen.getByRole("button", { name: "Add SMTP" }));
      await waitFor(() => {
        expect(screen.getByText("Add SMTP Sender")).toBeDefined();
      });
      fireEvent.change(screen.getByPlaceholderText("e.g. Corporate SMTP"), { target: { value: "Local relay" } });
      fireEvent.change(screen.getByPlaceholderText("smtp.mailgun.org"), { target: { value: "smtp.example.com" } });
      fireEvent.change(screen.getByPlaceholderText("587"), { target: { value: "587" } });
      fireEvent.change(screen.getByPlaceholderText("e.g. postmaster@domain.com"), { target: { value: "user@example.com" } });
      fireEvent.change(screen.getByPlaceholderText("noreply@domain.com"), { target: { value: "noreply@example.com" } });
      fireEvent.change(screen.getByPlaceholderText("••••••••"), { target: { value: "secret" } });
      fireEvent.click(screen.getByRole("button", { name: "Save" }));

      await waitFor(() => {
        const createCall = fetchMock.mock.calls.find((c) => {
          const url = typeof c[0] === "string" ? c[0] : (c[0] as Request).url;
          const method = ((c[1] as RequestInit | undefined)?.method ?? "GET").toUpperCase();
          return method === "POST" && url.endsWith("/api/smtp-senders");
        });
        expect(createCall).toBeDefined();
        const payload = JSON.parse(createCall![1]?.body as string);
        expect(payload).toMatchObject({ pass: "secret", host: "smtp.example.com" });
      });
    });
  });

  describe("SuppressionList", () => {
    it("renders suppression list with reason badges, adds new suppression, and removes item", async () => {
      renderWithProviders(<SuppressionList />);

      await waitFor(() => {
        expect(screen.getByText("hardbounce@invalid.com")).toBeDefined();
        expect(screen.getByText("complaint@spam.com")).toBeDefined();
        expect(screen.getByText("manual@blocked.com")).toBeDefined();
        expect(screen.getByText("Hard bounce")).toBeDefined();
        expect(screen.getByText("Complaint")).toBeDefined();
        expect(screen.getByText("Manual")).toBeDefined();
      });

      const addBtn = screen.getByRole("button", { name: "Add address" });
      fireEvent.click(addBtn);

      expect(screen.getByText("Add to suppression list")).toBeDefined();

      const addrInput = screen.getByPlaceholderText("colleague@example.com");
      fireEvent.change(addrInput, { target: { value: "spammer@bad.org" } });

      const saveBtn = screen.getByRole("button", { name: "Save configuration" });
      fireEvent.click(saveBtn);

      await waitFor(() => {
        expect(screen.queryByText("Add to suppression list")).toBeNull();
      });

      const delButtons = screen.getAllByTitle("Remove");
      fireEvent.click(delButtons[0]);

      await waitFor(() => {
        expect(screen.getByText("Remove hardbounce@invalid.com from suppression list?")).toBeDefined();
      });

      const confirmBtn = screen.getByRole("button", { name: "Confirm" });
      fireEvent.click(confirmBtn);

      await waitFor(() => {
        expect(screen.queryByText("Remove hardbounce@invalid.com from suppression list?")).toBeNull();
      });
    });
  });
});
