import { renderToStaticMarkup } from "react-dom/server"
import { expect, it, vi } from "vitest"

import { SignInForm } from "@/features/auth/sign-in-form"

vi.mock("@/features/auth/session-provider", () => ({
  useSession: () => ({ signIn: vi.fn() }),
}))

it("keeps credential autocomplete and the accessible password toggle", () => {
  const html = renderToStaticMarkup(<SignInForm />)

  expect(html).toMatch(/<form[^>]+noValidate=""/i)
  expect(html).toContain('autoComplete="username"')
  expect(html).toContain('autoComplete="current-password"')
  expect(html).toContain('aria-label="Mostrar senha"')
})
