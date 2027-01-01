import { SiteHeader } from "@/app/site-header"
import { SessionGate } from "@/features/auth/session-provider"

export function AppShell({ children }: { children: React.ReactNode }) {
  return (
    <>
      <SiteHeader />
      <main className="mx-auto w-full max-w-6xl px-4 py-8 sm:px-6">
        <SessionGate>{children}</SessionGate>
      </main>
    </>
  )
}
