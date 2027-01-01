import { renderToStaticMarkup } from "react-dom/server"
import { beforeEach, expect, it, vi } from "vitest"

import NotFound from "@/app/not-found"

const sessionGate = vi.hoisted(() => ({ open: true }))

vi.mock("@/features/auth/session-provider", () => ({
  SessionGate: ({ children }: { children: React.ReactNode }) =>
    sessionGate.open ? children : null,
  useSession: () =>
    sessionGate.open
      ? { status: "authenticated", user: { username: "maria" } }
      : { status: "loading" },
}))

beforeEach(() => {
  sessionGate.open = true
})

it("renders the application header with the theme button and the not-found message", () => {
  const html = renderToStaticMarkup(<NotFound />)

  expect(html).toMatch(
    /<header[^>]*>.*<button[^>]*aria-label="Alternar entre tema claro e escuro"[^>]*>.*<\/header>/
  )
  expect(html).toContain("<h1")
  expect(html).toContain("Página não encontrada")
  expect(html).toContain("Confira o endereço ou use o menu para continuar.")
})

it("keeps the header and theme button visible while the session gate hides the not-found message", () => {
  sessionGate.open = false

  const html = renderToStaticMarkup(<NotFound />)

  expect(html).toMatch(
    /<header[^>]*>.*<button[^>]*aria-label="Alternar entre tema claro e escuro"[^>]*>.*<\/header>/
  )
  expect(html).not.toContain("Página não encontrada")
  expect(html).not.toContain("Confira o endereço ou use o menu para continuar.")
})
