import { renderToStaticMarkup } from "react-dom/server"
import { expect, it, vi } from "vitest"

import AuthLayout from "@/app/(auth)/layout"
import { FirstAccessForm } from "@/features/auth/first-access-form"

vi.mock("@/app/site-header", () => ({
  SiteHeader: () => <header data-testid="app-header" />,
}))

vi.mock("@/components/api-status", () => ({
  ApiStatus: () => <span data-testid="api-status" />,
}))

vi.mock("@/features/auth/session-provider", () => ({
  SessionGate: ({ children }: { children: React.ReactNode }) => children,
  useSession: () => ({ retry: vi.fn() }),
}))

it("frames first access in Relevo without the application header", () => {
  const html = renderToStaticMarkup(
    <AuthLayout>
      <FirstAccessForm />
    </AuthLayout>
  )

  expect(html).toContain("auth-relevo")
  expect(html.match(/<img[^>]+>/)?.[0]).toEqual(
    expect.stringMatching(/alt=""[^>]+src="\/auth-relevo.webp"/)
  )
  expect(html).toContain('data-auth-view="first-access"')
  expect(html).toMatch(
    /<header[^>]*>.*<button[^>]*aria-label="Alternar entre tema claro e escuro"[^>]*>.*<\/header>/
  )
  expect(html).not.toContain('data-testid="app-header"')
  expect(html).not.toContain('data-testid="api-status"')
})
