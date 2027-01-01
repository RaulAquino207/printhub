import Link from "next/link"

import { ApiStatus } from "@/components/api-status"
import { ThemeToggle } from "@/components/theme-toggle"
import { MainNav } from "@/app/main-nav"
import { UserMenu } from "@/features/auth/user-menu"

export function SiteHeader() {
  return (
    <header className="border-b bg-background">
      {/* Keep a separate navigation row where the status and actions need the space. */}
      <div className="mx-auto flex max-w-6xl flex-wrap items-center gap-x-3 px-4 sm:px-6 md:flex-nowrap lg:gap-x-6">
        <Link
          href="/"
          className="flex h-14 items-center rounded-sm font-semibold tracking-tight outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
        >
          PrintHub
        </Link>
        <MainNav className="order-last w-full md:order-none md:w-auto md:shrink-0" />
        <div className="ml-auto flex min-w-0 items-center gap-1 sm:gap-2">
          <ApiStatus className="shrink-0 whitespace-nowrap" />
          <UserMenu />
          <ThemeToggle />
        </div>
      </div>
    </header>
  )
}
