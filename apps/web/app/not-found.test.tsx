import { renderToStaticMarkup } from "react-dom/server"
import { beforeEach, expect, it, vi } from "vitest"

import NotFound from "@/app/not-found"

const sessionGate = vi.hoisted(() => ({ open: true }))

vi.mock("@/app/site-header", () => ({
  SiteHeader: () => <header data-testid="app-header" />,
}))

vi.mock("@/features/auth/session-provider", () => ({
  SessionGate: ({ children }: { children: React.ReactNode }) =>
    sessionGate.open ? children : null,
}))

beforeEach(() => {
  sessionGate.open = true
})

it("renders the application header and the not-found message", () => {
  const html = renderToStaticMarkup(<NotFound />)

  expect(html).toContain('<header data-testid="app-header"')
  expect(html).toContain("<h1")
  expect(html).toContain("Página não encontrada")
  expect(html).toContain("Confira o endereço ou use o menu para continuar.")
})

it("keeps the header visible while the session gate hides the not-found message", () => {
  sessionGate.open = false

  const html = renderToStaticMarkup(<NotFound />)

  expect(html).toContain('<header data-testid="app-header"')
  expect(html).not.toContain("Página não encontrada")
  expect(html).not.toContain("Confira o endereço ou use o menu para continuar.")
})
