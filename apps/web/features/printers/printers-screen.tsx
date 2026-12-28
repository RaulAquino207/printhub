"use client"

import { useEffect } from "react"

import { fetchPrintServer } from "@/features/printers/print-server"
import { PrintServerPanel } from "@/features/printers/print-server-panel"
import { PrintersPanel } from "@/features/printers/printers-panel"
import { fetchPrinters } from "@/features/printers/printers"
import { useLoad } from "@/hooks/use-load"

/** The "Impressoras" page: the print server and the registered printers. */
export function PrintersScreen() {
  const server = useLoad(fetchPrintServer)
  const printers = useLoad(fetchPrinters)

  // A link to the page title scrolls to it, but Next.js leaves the focus on
  // the link that is gone.
  useEffect(() => {
    if (location.hash) document.getElementById(location.hash.slice(1))?.focus()
  }, [])

  return (
    <div className="grid gap-8 lg:grid-cols-[24rem_minmax(0,1fr)] lg:items-start">
      {/* Every printer's status comes from the server at the address. */}
      <PrintServerPanel server={server} onSaved={printers.refresh} />
      <PrintersPanel
        printers={printers}
        serverUrl={server.status === "success" ? server.data.url : undefined}
      />
    </div>
  )
}
