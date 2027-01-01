import { renderToStaticMarkup } from "react-dom/server"
import { expect, it, vi } from "vitest"

import NotFound from "@/app/not-found"

vi.mock("@/app/site-header", () => ({
  SiteHeader: () => <header data-testid="app-header" />,
}))

vi.mock("@/features/auth/session-provider", () => ({
  SessionGate: ({ children }: { children: React.ReactNode }) => children,
}))

it("renders the application header and the not-found message", () => {
  const html = renderToStaticMarkup(<NotFound />)

  expect(html).toContain('<header data-testid="app-header"')
  expect(html).toContain("<h1")
  expect(html).toContain("Página não encontrada")
  expect(html).toContain("Confira o endereço ou use o menu para continuar.")
})
