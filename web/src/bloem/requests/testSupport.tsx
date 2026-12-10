import type { ReactNode } from "react";
import { render } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router";
import type { BookCatalogResult } from "@/api/bloemBookCatalog";

export function catalogResult(
  title: string,
  overrides: Partial<BookCatalogResult> = {},
): BookCatalogResult {
  return {
    result_id: `id-${title}`,
    kind: "audiobook",
    title,
    authors: ["Frank Herbert"],
    marks: { in_library: false, requested_by_you: false, requested_here: false },
    ...overrides,
  };
}

export function renderWithProviders(ui: ReactNode) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}
