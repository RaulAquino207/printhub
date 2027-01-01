"use client"

import { useRef, useState } from "react"
import { CircleAlert, Printer as PrinterIcon } from "lucide-react"

import { EmptyState } from "@/components/empty-state"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { DeletePrinter } from "@/features/printers/delete-printer"
import { statusHint } from "@/features/printers/messages"
import { PrinterEditor } from "@/features/printers/printer-editor"
import { PrinterImage } from "@/features/printers/printer-image"
import { PrinterStatusLabel } from "@/features/printers/printer-status"
import { photoUrl, type Printer } from "@/features/printers/printers"
import { hasFailed, useRetryWithFocus, type Load } from "@/hooks/use-load"

const HEADING_ID = "printers-heading"
const REGISTER_ID = "register-printer"
const editId = (printer: Printer) => `edit-${printer.id}`
const deleteId = (printer: Printer) => `delete-${printer.id}`

type Dialog = {
  kind: "editor" | "delete"
  /** None when registering a new one. */
  printer?: Printer
}

/** The registered printers, and the dialogs that change them. */
export function PrintersPanel({
  printers,
  serverUrl,
}: {
  printers: Load<Printer[]>
  serverUrl?: string
}) {
  // The dialog stays set after closing: it still shows while it fades out.
  const [dialog, setDialog] = useState<Dialog>({ kind: "editor" })
  const [open, setOpen] = useState(false)
  const [opening, setOpening] = useState(0)
  const [done, setDone] = useState<string>()
  // The button to focus when the dialog closes, by id: a successful change
  // may add or remove its row.
  const focusId = useRef(REGISTER_ID)
  const headingRef = useRef<HTMLHeadingElement>(null)
  const alertRef = useRef<HTMLDivElement>(null)
  const retry = useRetryWithFocus(
    printers,
    hasFailed(printers),
    headingRef,
    alertRef
  )

  function show(dialog: Dialog, openedBy: string) {
    focusId.current = openedBy
    setDone(undefined)
    setDialog(dialog)
    setOpen(true)
    setOpening((n) => n + 1)
  }

  function saved(printer: Printer) {
    focusId.current = editId(printer)
    // A new one is already there when only its photo had failed before.
    printers.update((list = []) =>
      list.some((p) => p.id === printer.id)
        ? list.map((p) => (p.id === printer.id ? printer : p))
        : [...list, printer]
    )
    setDone(dialog.printer ? "Alterações salvas." : "Impressora cadastrada.")
    setOpen(false)
    printers.refresh() // puts it in order
  }

  function deleted(printer: Printer) {
    const list = printers.status === "success" ? printers.data : []
    const index = list.findIndex((p) => p.id === printer.id)
    const neighbor = list[index + 1] ?? list[index - 1]
    focusId.current = neighbor ? editId(neighbor) : REGISTER_ID
    printers.update((list = []) => list.filter((p) => p.id !== printer.id))
    setDone("Impressora apagada.")
    setOpen(false)
    printers.refresh() // a load in progress would bring it back
  }

  const dialogProps = {
    onClose: () => setOpen(false),
    onUncertain: printers.refresh,
    finalFocus: () =>
      document.getElementById(focusId.current) ??
      document.getElementById(REGISTER_ID),
  }

  return (
    <section
      aria-labelledby={HEADING_ID}
      className="flex min-w-0 flex-col gap-3"
    >
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <h2
          ref={headingRef}
          id={HEADING_ID}
          tabIndex={-1}
          className="rounded-sm text-lg font-semibold outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
        >
          Impressoras cadastradas
        </h2>
        <Button
          id={REGISTER_ID}
          className="h-11 md:h-9"
          onClick={() => show({ kind: "editor" }, REGISTER_ID)}
        >
          Cadastrar impressora
        </Button>
      </div>

      <p role="status" className="text-sm text-muted-foreground empty:hidden">
        {printers.status === "loading" ? "Carregando impressoras…" : done}
      </p>

      {printers.status === "loading" && <PrintersSkeleton />}

      {hasFailed(printers) && (
        <Alert ref={alertRef} tabIndex={-1} variant="destructive">
          <CircleAlert aria-hidden />
          <AlertTitle>Não foi possível carregar as impressoras.</AlertTitle>
          <AlertDescription>
            <Button
              variant="outline"
              size="sm"
              className="mt-2 text-foreground"
              onClick={retry}
            >
              Tentar novamente
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {printers.status === "success" &&
        (printers.data.length === 0 ? (
          <EmptyState
            icon={PrinterIcon}
            title="Nenhuma impressora cadastrada"
            description="Cadastre uma impressora para começar."
          />
        ) : (
          <ul className="divide-y rounded-xl border bg-card">
            {printers.data.map((printer) => (
              <PrinterRow
                key={printer.id}
                printer={printer}
                onEdit={() =>
                  show({ kind: "editor", printer }, editId(printer))
                }
                onDelete={() =>
                  show({ kind: "delete", printer }, deleteId(printer))
                }
              />
            ))}
          </ul>
        ))}

      <PrinterEditor
        {...dialogProps}
        open={open && dialog.kind === "editor"}
        opening={opening}
        printer={dialog.printer}
        serverUrl={serverUrl}
        onSaved={saved}
      />
      <DeletePrinter
        {...dialogProps}
        open={open && dialog.kind === "delete"}
        printer={dialog.printer}
        onDeleted={deleted}
      />
    </section>
  )
}

function PrinterRow({
  printer,
  onEdit,
  onDelete,
}: {
  printer: Printer
  onEdit: () => void
  onDelete: () => void
}) {
  const hint = statusHint(printer)
  const details = [
    printer.model,
    printer.queueName && `Fila: ${printer.queueName}`,
  ].filter(Boolean)

  return (
    <li className="flex flex-col gap-3 px-4 py-3 sm:flex-row sm:items-center sm:gap-6">
      <div className="flex min-w-0 flex-1 gap-3">
        <PrinterImage src={photoUrl(printer)} />
        <div className="flex min-w-0 flex-1 flex-col gap-1 text-sm wrap-anywhere text-muted-foreground">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span className="text-base font-medium text-foreground">
              {printer.name}
            </span>
            <PrinterStatusLabel status={printer.status} />
            {printer.simulated && <Badge variant="outline">Simulada</Badge>}
          </div>
          {details.length > 0 && <span>{details.join(" · ")}</span>}
          {hint && <span>{hint}</span>}
        </div>
      </div>

      <div className="flex gap-2">
        <Button
          id={editId(printer)}
          variant="outline"
          className="h-11 flex-1 sm:h-9 sm:flex-none"
          aria-label={`Editar ${printer.name}`}
          onClick={onEdit}
        >
          Editar
        </Button>
        <Button
          id={deleteId(printer)}
          variant="outline"
          className="h-11 flex-1 sm:h-9 sm:flex-none"
          aria-label={`Apagar ${printer.name}`}
          onClick={onDelete}
        >
          Apagar
        </Button>
      </div>
    </li>
  )
}

function PrintersSkeleton() {
  return (
    <div aria-hidden className="divide-y rounded-xl border bg-card">
      {[0, 1].map((i) => (
        <div key={i} className="flex gap-3 px-4 py-3">
          <Skeleton className="h-12 w-16" />
          <div className="flex flex-1 flex-col gap-2">
            <Skeleton className="h-4 w-40" />
            <Skeleton className="h-3 w-56 max-w-full" />
          </div>
        </div>
      ))}
    </div>
  )
}
