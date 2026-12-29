"use client"

import { useState } from "react"
import { Printer } from "lucide-react"

import { cn } from "@/lib/utils"

const sizes = {
  sm: { box: "h-9 w-12", icon: "size-4" },
  md: { box: "h-12 w-16", icon: "size-5" },
}

/**
 * The photo of a printer, or an icon when there is none or it does not open.
 * Always shown next to the printer's name, so it is decorative.
 */
export function PrinterImage({
  src,
  size = "md",
}: {
  src?: string
  size?: keyof typeof sizes
}) {
  const [failedSrc, setFailedSrc] = useState<string>()
  const showsPhoto = src !== undefined && src !== failedSrc
  const s = sizes[size]

  return (
    <span
      aria-hidden
      className={cn(
        "flex shrink-0 items-center justify-center overflow-hidden rounded-md border",
        // Product photos have a white background, also in the dark theme.
        showsPhoto ? "bg-white" : "bg-muted",
        s.box
      )}
    >
      {showsPhoto ? (
        // next/image would fetch it from the web server, without the session.
        // eslint-disable-next-line @next/next/no-img-element
        <img
          src={src}
          alt=""
          className="size-full object-contain"
          onError={() => setFailedSrc(src)}
        />
      ) : (
        <Printer className={cn(s.icon, "text-muted-foreground")} />
      )}
    </span>
  )
}
