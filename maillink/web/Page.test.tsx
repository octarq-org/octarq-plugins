import { beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ApiError, I18nProvider, req } from "@octarq/plugin-sdk";
import MailLinksPage from "./Page";

vi.mock("@octarq/plugin-sdk", async () => {
  const actual = await vi.importActual<typeof import("@octarq/plugin-sdk")>("@octarq/plugin-sdk");
  return {
    ...actual,
    req: vi.fn(),
  };
});

function renderPage() {
  return render(
    <I18nProvider>
      <MailLinksPage />
    </I18nProvider>,
  );
}

beforeEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("MailLinksPage retry recovery", () => {
  it("clears the error state and renders rows after a transient 500", async () => {
    const mockedReq = vi.mocked(req);
    mockedReq.mockRejectedValueOnce(new ApiError(500, "temporary error"));
    mockedReq.mockResolvedValueOnce([
      {
        ID: 1,
        Slug: "abc123",
        Target: "https://example.com",
        Subject: "Welcome",
        From: "noreply@example.com",
      },
    ]);

    renderPage();

    const retry = await screen.findByRole("button", { name: /retry|try again/i });
    fireEvent.click(retry);

    await waitFor(() => {
      expect(screen.getByText("/abc123")).toBeTruthy();
    });
    expect(screen.queryByRole("button", { name: /retry|try again/i })).toBeNull();
  });
});
