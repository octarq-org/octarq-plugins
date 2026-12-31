import type { ModelPriceDTO } from "./api";

export const PRICE_PAGE_SIZE = 25;

export function modelId(row: ModelPriceDTO): string {
  return row.providerId ? `${row.providerId}/${row.model}` : row.model;
}

export function priceRowKey(row: ModelPriceDTO): string {
  return `${row.providerId || "_"}:${row.model}`;
}

export function formatPrice(value: number | undefined | null): string {
  if (value === undefined || value === null || Number.isNaN(value)) return "—";
  if (value === 0) return "$0";
  if (value < 0.01) return `$${value.toFixed(4)}`;
  return `$${Number(value.toFixed(3))}`;
}

export function filterModelPrices(
  prices: ModelPriceDTO[],
  query: string,
  provider: string,
): ModelPriceDTO[] {
  const q = query.trim().toLowerCase();
  return prices.filter((row) => {
    if (provider !== "all" && row.providerId !== provider) return false;
    if (!q) return true;
    return (
      row.model.toLowerCase().includes(q) ||
      row.providerId.toLowerCase().includes(q) ||
      (row.displayName && row.displayName.toLowerCase().includes(q))
    );
  });
}

export function paginatePrices(
  rows: ModelPriceDTO[],
  page: number,
  pageSize: number,
): { page: number; pageCount: number; rows: ModelPriceDTO[] } {
  const safeSize = Math.max(1, pageSize);
  const pageCount = Math.max(1, Math.ceil(rows.length / safeSize));
  const safePage = Math.min(Math.max(1, page), pageCount);
  const start = (safePage - 1) * safeSize;
  return {
    page: safePage,
    pageCount,
    rows: rows.slice(start, start + safeSize),
  };
}
