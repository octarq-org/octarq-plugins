// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { ApiError, I18nProvider, ROUTE_GATE_TEST_ID, confirmDialog } from "@octarq/plugin-sdk";
import { newsletterI18n } from "../i18n";
import type { IssueDTO, NewsletterListDTO, SubscriberDTO } from "../types";

vi.mock("@octarq/plugin-sdk", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@octarq/plugin-sdk")>();
  return {
    ...actual,
    confirmDialog: vi.fn().mockResolvedValue(true),
    toast: {
      success: vi.fn(),
      error: vi.fn(),
      info: vi.fn(),
      warning: vi.fn(),
    },
  };
});

vi.mock("../api", () => ({
  newsletterApi: {
    listLists: vi.fn(),
    createList: vi.fn(),
    updateList: vi.fn(),
    deleteList: vi.fn(),
    listSubscribers: vi.fn(),
    importSubscribers: vi.fn(),
    deleteSubscriber: vi.fn(),
    listIssues: vi.fn(),
    createIssue: vi.fn(),
    updateIssue: vi.fn(),
    deleteIssue: vi.fn(),
    testSendIssue: vi.fn(),
    sendIssue: vi.fn(),
    listDeliveries: vi.fn(),
  },
}));

import { newsletterApi } from "../api";
import NewsletterPage from "./index";

const SAMPLE_LIST: NewsletterListDTO = {
  id: 1,
  listKey: "product-updates",
  name: "Product Updates",
  description: "Monthly changelog",
  fromName: "Editorial",
  replyTo: "reply@example.com",
  allowedOrigins: ["https://example.com"],
  doubleOptIn: true,
  status: "active",
  subscriberCount: 2,
  createdAt: "2027-01-01T00:00:00Z",
  updatedAt: "2027-01-01T00:00:00Z",
};

const SAMPLE_SUBSCRIBER: SubscriberDTO = {
  id: 10,
  listId: 1,
  email: "alice@example.com",
  status: "subscribed",
  source: "import",
  referer: "",
  subscribedAt: "2027-01-01T01:00:00Z",
  createdAt: "2027-01-01T01:00:00Z",
  updatedAt: "2027-01-01T01:00:00Z",
};

const SAMPLE_ISSUE: IssueDTO = {
  id: 20,
  listId: 1,
  subject: "January Release",
  bodyMarkdown: "# Hello\n\nWelcome to **January**.",
  bodyHtml: "<h1>Hello</h1><p>Welcome to <strong>January</strong>.</p>",
  status: "draft",
  totalCount: 0,
  sentCount: 0,
  failedCount: 0,
  createdAt: "2027-01-01T02:00:00Z",
  updatedAt: "2027-01-01T02:00:00Z",
};

const RESOURCES = {
  en: { newsletter: newsletterI18n.en },
};

function renderPage() {
  return render(
    <MemoryRouter initialEntries={["/newsletter"]}>
      <I18nProvider lang="en" resources={RESOURCES}>
        <NewsletterPage />
      </I18nProvider>
    </MemoryRouter>,
  );
}

afterEach(() => {
  cleanup();
});

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(confirmDialog).mockResolvedValue(true);
  vi.mocked(newsletterApi.listLists).mockResolvedValue({ lists: [], total: 0 });
  vi.mocked(newsletterApi.listSubscribers).mockResolvedValue({ subscribers: [], total: 0 });
  vi.mocked(newsletterApi.listIssues).mockResolvedValue({ issues: [], total: 0 });
});

describe("NewsletterPage", () => {
  it("renders empty state when no lists exist", async () => {
    renderPage();

    await waitFor(() => {
      expect(
        screen.getByText("No newsletter lists yet. Create one to start collecting subscribers."),
      ).toBeTruthy();
    });
  });

  it("renders LoadFailure for 402, 403, and 404 responses", async () => {
    const cases: Array<{ status: number; testId: string }> = [
      { status: 402, testId: ROUTE_GATE_TEST_ID.unlicensed },
      { status: 403, testId: ROUTE_GATE_TEST_ID.denied },
      { status: 404, testId: ROUTE_GATE_TEST_ID.unavailable },
    ];

    for (const item of cases) {
      vi.mocked(newsletterApi.listLists).mockRejectedValueOnce(
        new ApiError(item.status, `Error ${item.status}`),
      );
      const { unmount } = renderPage();
      await waitFor(() => {
        expect(screen.getByTestId(item.testId)).toBeTruthy();
      });
      unmount();
    }
  });

  it("validates list key and creates a new list", async () => {
    vi.mocked(newsletterApi.listLists)
      .mockResolvedValueOnce({ lists: [], total: 0 })
      .mockResolvedValueOnce({ lists: [SAMPLE_LIST], total: 1 });
    vi.mocked(newsletterApi.createList).mockResolvedValueOnce(SAMPLE_LIST);

    renderPage();

    await waitFor(() => {
      expect(
        screen.getByText("No newsletter lists yet. Create one to start collecting subscribers."),
      ).toBeTruthy();
    });

    fireEvent.click(screen.getAllByRole("button", { name: "Create list" })[0]);

    const keyInput = screen.getByPlaceholderText("product-updates");
    const nameInput = screen.getByPlaceholderText("Product Updates");

    fireEvent.change(keyInput, { target: { value: "Invalid Key!" } });
    fireEvent.change(nameInput, { target: { value: "Product Updates" } });
    fireEvent.click(screen.getByRole("button", { name: "Create" }));

    await waitFor(() => {
      expect(
        screen.getByText(
          "Enter a valid list key (lowercase letters, numbers, hyphens, underscores).",
        ),
      ).toBeTruthy();
    });
    expect(newsletterApi.createList).not.toHaveBeenCalled();

    fireEvent.change(keyInput, { target: { value: "product-updates" } });
    fireEvent.click(screen.getByRole("button", { name: "Create" }));

    await waitFor(() => {
      expect(newsletterApi.createList).toHaveBeenCalledWith(
        expect.objectContaining({
          listKey: "product-updates",
          name: "Product Updates",
        }),
      );
    });

    await waitFor(() => {
      expect(screen.getByText("Product Updates")).toBeTruthy();
    });
  });

  it("switches between Lists, Subscribers, and Issues tabs", async () => {
    vi.mocked(newsletterApi.listLists).mockResolvedValue({ lists: [SAMPLE_LIST], total: 1 });
    vi.mocked(newsletterApi.listSubscribers).mockResolvedValue({
      subscribers: [SAMPLE_SUBSCRIBER],
      total: 1,
    });
    vi.mocked(newsletterApi.listIssues).mockResolvedValue({
      issues: [SAMPLE_ISSUE],
      total: 1,
    });

    renderPage();

    await waitFor(() => {
      expect(screen.getByText("Product Updates")).toBeTruthy();
    });

    fireEvent.click(screen.getByTestId("newsletter-tab-subscribers"));
    await waitFor(() => {
      expect(screen.getByText("alice@example.com")).toBeTruthy();
    });

    fireEvent.click(screen.getByTestId("newsletter-tab-issues"));
    await waitFor(() => {
      expect(screen.getByText("January Release")).toBeTruthy();
    });
  });

  it("imports subscribers with dry-run preview and apply", async () => {
    vi.mocked(newsletterApi.listLists).mockResolvedValue({ lists: [SAMPLE_LIST], total: 1 });
    vi.mocked(newsletterApi.listSubscribers).mockResolvedValue({
      subscribers: [SAMPLE_SUBSCRIBER],
      total: 1,
    });
    vi.mocked(newsletterApi.importSubscribers)
      .mockResolvedValueOnce({ inserted: 2, skipped: 1, invalid: 0 })
      .mockResolvedValueOnce({ inserted: 2, skipped: 1, invalid: 0 });

    renderPage();

    await waitFor(() => {
      expect(screen.getByText("Product Updates")).toBeTruthy();
    });

    fireEvent.click(screen.getByTestId("newsletter-tab-subscribers"));
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "Import subscribers" })).toBeTruthy();
    });

    fireEvent.click(screen.getByRole("button", { name: "Import subscribers" }));

    const emailsTextarea = screen.getByPlaceholderText(/alice@example\.com/);
    fireEvent.change(emailsTextarea, {
      target: { value: "bob@example.com\ncarol@example.com\nalice@example.com" },
    });

    fireEvent.click(screen.getByRole("button", { name: "Preview import" }));

    await waitFor(() => {
      expect(newsletterApi.importSubscribers).toHaveBeenCalledWith(1, {
        emails: ["bob@example.com", "carol@example.com", "alice@example.com"],
        source: "import",
        dryRun: true,
      });
      expect(screen.getByText("Preview: 2 to add, 1 existing, 0 invalid.")).toBeTruthy();
    });

    const importButtons = screen.getAllByRole("button", { name: "Import subscribers" });
    fireEvent.click(importButtons[importButtons.length - 1]);

    await waitFor(() => {
      expect(newsletterApi.importSubscribers).toHaveBeenCalledWith(1, {
        emails: ["bob@example.com", "carol@example.com", "alice@example.com"],
        source: "import",
        dryRun: false,
      });
    });
  });

  it("creates a draft issue and confirms sending it", async () => {
    vi.mocked(newsletterApi.listLists).mockResolvedValue({ lists: [SAMPLE_LIST], total: 1 });
    vi.mocked(newsletterApi.listIssues)
      .mockResolvedValueOnce({ issues: [], total: 0 })
      .mockResolvedValueOnce({ issues: [SAMPLE_ISSUE], total: 1 })
      .mockResolvedValueOnce({
        issues: [{ ...SAMPLE_ISSUE, status: "sent", totalCount: 2, sentCount: 2 }],
        total: 1,
      });
    vi.mocked(newsletterApi.createIssue).mockResolvedValueOnce(SAMPLE_ISSUE);
    vi.mocked(newsletterApi.sendIssue).mockResolvedValueOnce({
      ...SAMPLE_ISSUE,
      status: "sent",
      totalCount: 2,
      sentCount: 2,
    });

    renderPage();

    await waitFor(() => {
      expect(screen.getByText("Product Updates")).toBeTruthy();
    });

    fireEvent.click(screen.getByTestId("newsletter-tab-issues"));
    await waitFor(() => {
      expect(
        screen.getByText("No issues yet. Draft one to send to your subscribers."),
      ).toBeTruthy();
    });

    fireEvent.click(screen.getAllByRole("button", { name: "New draft" })[0]);

    fireEvent.change(screen.getByPlaceholderText("April product update"), {
      target: { value: "January Release" },
    });
    fireEvent.change(screen.getByPlaceholderText("Write the issue content in Markdown..."), {
      target: { value: "# Hello\n\nWelcome to **January**." },
    });

    fireEvent.click(screen.getByRole("button", { name: "Create" }));

    await waitFor(() => {
      expect(newsletterApi.createIssue).toHaveBeenCalledWith(1, {
        subject: "January Release",
        bodyMarkdown: "# Hello\n\nWelcome to **January**.",
      });
    });

    await waitFor(() => {
      expect(screen.getByText("January Release")).toBeTruthy();
    });

    fireEvent.click(screen.getByRole("button", { name: "Send" }));

    await waitFor(() => {
      expect(confirmDialog).toHaveBeenCalledWith(
        expect.objectContaining({
          title: "Send newsletter issue",
          message: "Send issue January Release to all subscribed recipients in Product Updates?",
        }),
      );
      expect(newsletterApi.sendIssue).toHaveBeenCalledWith(20);
    });
  });
});
