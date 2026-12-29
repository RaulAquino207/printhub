import { Printer } from "lucide-react"

import { cn } from "@/lib/utils"

const sizes = {
  sm: { box: "h-9 w-12", icon: "size-4" },
  md: { box: "h-12 w-16", icon: "size-5" },
}

/** Always shown next to the printer's name, so it is decorative. */
export function PrinterImage({
  size = "md",
  className,
}: {
  size?: keyof typeof sizes
  className?: string
}) {
  const s = sizes[size]

  return (
    <span
      aria-hidden
      className={cn(
        "flex shrink-0 items-center justify-center rounded-md border bg-muted",
        s.box,
        className
      )}
    >
      <Printer className={cn(s.icon, "text-muted-foreground")} />
    </span>
  )
}
