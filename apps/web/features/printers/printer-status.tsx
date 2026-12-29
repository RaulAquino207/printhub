import {
  CircleAlert,
  CircleCheck,
  TriangleAlert,
  Unlink,
  WifiOff,
} from "lucide-react"

import type { PrinterStatus } from "@/features/printers/printers"
import { cn } from "@/lib/utils"

const statusDisplay = {
  online: { label: "Online", icon: CircleCheck, className: "text-success" },
  offline: {
    label: "Offline",
    icon: CircleAlert,
    className: "text-destructive",
  },
  unlinked: {
    label: "Sem conexão",
    icon: Unlink,
    className: "text-muted-foreground",
  },
  queue_missing: {
    label: "Fila não encontrada",
    icon: TriangleAlert,
    className: "text-warning",
  },
  server_unreachable: {
    label: "Servidor indisponível",
    icon: WifiOff,
    className: "text-destructive",
  },
} satisfies Record<PrinterStatus, unknown>

export function PrinterStatusLabel({ status }: { status: PrinterStatus }) {
  const { label, icon: Icon, className } = statusDisplay[status]

  return (
    <span
      className={cn("flex items-center gap-1 text-xs font-medium", className)}
    >
      <Icon aria-hidden className="size-3.5" />
      {label}
    </span>
  )
}
