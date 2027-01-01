"use client"

import { useEffect, useRef, useState } from "react"
import { CircleAlert } from "lucide-react"

import { Alert, AlertTitle } from "@/components/ui/alert"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { explainFailure } from "@/features/printers/messages"
import { deletePrinter, type Printer } from "@/features/printers/printers"
import { ApiError } from "@/lib/api"

/** Asks for confirmation and deletes a printer. Its print history stays. */
export function DeletePrinter({
  open,
  printer,
  onClose,
  onDeleted,
  onUncertain,
  finalFocus,
}: {
  open: boolean
  printer?: Printer
  onClose: () => void
  onDeleted: (printer: Printer) => void
  /** The printer may have been deleted, or not. */
  onUncertain: () => void
  finalFocus: () => HTMLElement | null
}) {
  const [deleting, setDeleting] = useState(false)
  const [error, setError] = useState<string>()
  const alertRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (error) alertRef.current?.focus()
  }, [error])

  function close() {
    if (deleting) return
    setError(undefined)
    onClose()
  }

  async function confirm() {
    if (deleting || !printer) return
    setError(undefined)
    setDeleting(true)
    try {
      await deletePrinter(printer.id)
      onDeleted(printer)
    } catch (err) {
      // Deleted in another tab, or by a request whose answer was lost.
      if (err instanceof ApiError && err.code === "printer_not_found") {
        onDeleted(printer)
      } else {
        setError(explainFailure(err, "deletePrinter").alert)
        onUncertain()
      }
    }
    setDeleting(false)
  }

  return (
    <AlertDialog open={open} onOpenChange={(next) => !next && close()}>
      <AlertDialogContent
        finalFocus={finalFocus}
        className="motion-reduce:data-open:animate-none motion-reduce:data-closed:animate-none"
      >
        <AlertDialogHeader>
          <AlertDialogTitle>Apagar impressora?</AlertDialogTitle>
          <AlertDialogDescription className="wrap-anywhere">
            Apagar {printer?.name} remove o cadastro da impressora. O histórico
            de impressão será mantido.
          </AlertDialogDescription>
        </AlertDialogHeader>

        {error && (
          <Alert ref={alertRef} tabIndex={-1} variant="destructive">
            <CircleAlert aria-hidden />
            <AlertTitle>{error}</AlertTitle>
          </Alert>
        )}
        <p role="status" className="sr-only">
          {deleting && "Apagando impressora…"}
        </p>

        {/* Cancel comes first, so it gets the initial focus. aria-disabled
            instead of disabled: the button keeps the focus. */}
        <AlertDialogFooter className="flex-col">
          <AlertDialogCancel className="h-11 md:h-9" aria-disabled={deleting}>
            Cancelar
          </AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            className="h-11 focus-visible:border-ring! focus-visible:ring-ring/50! aria-disabled:cursor-wait md:h-9 dark:hover:bg-destructive/24"
            aria-disabled={deleting}
            onClick={confirm}
          >
            {deleting ? "Apagando impressora…" : "Apagar impressora"}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
