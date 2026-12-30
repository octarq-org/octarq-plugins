import { beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { I18nProvider } from "@octarq/plugin-sdk";
import MyPluginPage from "./Page";

beforeEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("MyPluginPage load failure details", () => {
  it("shows error details when fetch rejects", async () => {
    vi.spyOn(globalThis, "fetch").mockRejectedValueOnce(new TypeError("Failed to fetch"));
    render(
      <I18nProvider>
        <MyPluginPage />
      </I18nProvider>,
    );

    expect(await screen.findByText("Failed to fetch")).toBeTruthy();
    expect(screen.getByRole("button", { name: /retry|try again/i })).toBeTruthy();
  });
});
