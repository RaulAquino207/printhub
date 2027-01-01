import Image from "next/image"
import { Printer } from "lucide-react"

import { ThemeToggle } from "@/components/theme-toggle"
import { SessionGate } from "@/features/auth/session-provider"

export default function AuthLayout({
  children,
}: {
  children: React.ReactNode
}) {
  return (
    <main className="auth-relevo group/auth grid min-h-svh grid-rows-[auto_auto_1fr] content-start gap-y-4 bg-background px-5 pt-5 pb-7 text-foreground md:grid-cols-[54%_46%] md:grid-rows-[auto_1fr] md:gap-y-5 md:px-[clamp(28px,3.8vw,58px)] md:pt-[30px] md:pb-[clamp(26px,3.8vw,58px)]">
      <header className="relative flex items-center gap-2.5 text-xl font-semibold tracking-tight md:col-span-2">
        <span className="grid size-9 place-items-center rounded-lg bg-primary text-primary-foreground">
          <Printer aria-hidden className="size-[22px]" strokeWidth={1.5} />
        </span>
        PrintHub
        <ThemeToggle className="absolute top-1/2 right-0 -translate-y-1/2" />
      </header>
      <div className="relative h-[clamp(118px,35vw,180px)] overflow-hidden rounded-xl max-md:group-has-[[data-auth-view=first-access]]/auth:hidden md:h-auto md:min-h-[360px] md:rounded-[22px] dark:border dark:border-border/30">
        <Image
          src="/auth-relevo.webp"
          alt=""
          width={1240}
          height={1240}
          unoptimized
          preload
          className="absolute inset-0 size-full object-cover object-[center_49%]"
        />
      </div>
      <div className="flex w-full max-w-[380px] min-w-0 flex-col gap-7 justify-self-center pt-2 md:w-[calc(100%-52px)] md:self-center md:py-6">
        <SessionGate>{children}</SessionGate>
      </div>
    </main>
  )
}
