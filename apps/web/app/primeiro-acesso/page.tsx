import type { Metadata } from "next"

import { FirstAccessForm } from "@/features/auth/first-access-form"

export const metadata: Metadata = {
  title: "Criar a primeira conta",
}

export default function FirstAccessPage() {
  return (
    <div className="mx-auto flex w-full max-w-sm flex-col gap-8 pt-4 sm:pt-12">
      <FirstAccessForm />
    </div>
  )
}
