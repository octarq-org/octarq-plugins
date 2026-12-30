import { beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ApiError, ConfirmProvider, I18nProvider, ToastProvider, req } from "@octarq/plugin-sdk";
import TwoFAPage from "./Page";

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
      <ToastProvider>
        <ConfirmProvider>
          <TwoFAPage />
        </ConfirmProvider>
      </ToastProvider>
    </I18nProvider>,
  );
}

beforeEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("TwoFAPage retry recovery", () => {
  it("clears the error card and shows accounts when retry succeeds after 500", async () => {
    const mockedReq = vi.mocked(req);
    mockedReq.mockRejectedValueOnce(new ApiError(500, "server error"));
    mockedReq.mockResolvedValueOnce([
      {
        id: 1,
        name: "GitHub",
        issuer: "GitHub",
        account: "dev@example.com",
        digits: 6,
        period: 30,
        algorithm: "SHA1",
        pinned: false,
        shared: false,
        tags: "",
        code: "123456",
        seconds_remaining: 20,
      },
    ]);

    renderPage();

    const retry = await screen.findByRole("button", { name: /retry|try again/i });
    fireEvent.click(retry);

    await waitFor(() => {
      expect(screen.getByText("dev@example.com")).toBeTruthy();
    });
    expect(screen.queryByRole("button", { name: /retry|try again/i })).toBeNull();
  });
});
