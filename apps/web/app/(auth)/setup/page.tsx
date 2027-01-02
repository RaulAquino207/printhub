import type { Metadata } from "next"

import { FirstAccessForm } from "@/features/auth/first-access-form"

export const metadata: Metadata = {
  title: "Criar a primeira conta",
}

export default function FirstAccessPage() {
  return <FirstAccessForm />
}
