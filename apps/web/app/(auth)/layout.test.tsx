import { renderToStaticMarkup } from "react-dom/server"
import { expect, it, vi } from "vitest"

import AuthLayout from "@/app/(auth)/layout"
import { FirstAccessForm } from "@/features/auth/first-access-form"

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
  expect(html).not.toMatch(/<nav|API online|API indisponível/)
})
