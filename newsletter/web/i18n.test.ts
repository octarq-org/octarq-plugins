import { describe, expect, it } from "vitest";
import { newsletterI18n } from "./i18n";

const LOCALES = ["en", "zh", "es", "pt", "ja"] as const;

function flattenLeaves(obj: Record<string, unknown>, prefix = ""): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [key, value] of Object.entries(obj)) {
    const nextKey = prefix ? `${prefix}.${key}` : key;
    if (value && typeof value === "object" && !Array.isArray(value)) {
      Object.assign(out, flattenLeaves(value as Record<string, unknown>, nextKey));
    } else if (typeof value === "string") {
      out[nextKey] = value;
    }
  }
  return out;
}

function extractPlaceholders(value: string): string[] {
  const matches = value.match(/\{\{\s*([a-zA-Z0-9_]+)\s*\}\}/g) ?? [];
  return Array.from(new Set(matches.map((m) => m.replace(/^\{\{\s*|\s*\}\}$/g, "")))).sort();
}

describe("newsletterI18n", () => {
  it("contains all five supported locales", () => {
    expect(Object.keys(newsletterI18n).sort()).toEqual([...LOCALES].sort());
  });

  it("maintains exact leaf-key parity across en, zh, es, pt, ja", () => {
    const enLeaves = flattenLeaves(newsletterI18n.en as unknown as Record<string, unknown>);
    const enKeys = Object.keys(enLeaves).sort();

    for (const locale of LOCALES) {
      const leaves = flattenLeaves(newsletterI18n[locale] as unknown as Record<string, unknown>);
      expect(Object.keys(leaves).sort(), `locale ${locale} key mismatch`).toEqual(enKeys);
      for (const [key, text] of Object.entries(leaves)) {
        expect(text.trim().length, `empty string for ${locale}.${key}`).toBeGreaterThan(0);
      }
    }
  });

  it("maintains identical interpolation placeholders across all locales", () => {
    const enLeaves = flattenLeaves(newsletterI18n.en as unknown as Record<string, unknown>);

    for (const locale of LOCALES) {
      if (locale === "en") continue;
      const leaves = flattenLeaves(newsletterI18n[locale] as unknown as Record<string, unknown>);
      for (const [key, enText] of Object.entries(enLeaves)) {
        const expected = extractPlaceholders(enText);
        const actual = extractPlaceholders(leaves[key] ?? "");
        expect(actual, `placeholder mismatch at ${locale}.${key}`).toEqual(expected);
      }
    }
  });
});
