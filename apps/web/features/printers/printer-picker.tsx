"use client"

import { useRef } from "react"
import Link from "next/link"
import { CircleAlert, Printer } from "lucide-react"

import { EmptyState } from "@/components/empty-state"
import { PrinterImage } from "@/features/printers/printer-image"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { Skeleton } from "@/components/ui/skeleton"
import { PrinterStatusLabel } from "@/features/printers/printer-status"
import {
  describeCapabilities,
  photoUrl,
  type Printer as PrinterData,
} from "@/features/printers/printers"
import { hasFailed, useRetryWithFocus, type Load } from "@/hooks/use-load"
import { cn } from "@/lib/utils"

const HEADING_ID = "printer-picker-heading"
const ERROR_ID = "printer-picker-error"

/** Lists printers as radio options. Selection is controlled by the parent. */
export function PrinterPicker({
  printers,
  value,
  onValueChange,
  error,
}: {
  printers: Load<PrinterData[]>
  value?: string
  onValueChange: (id: string) => void
  error?: string
}) {
  const headingRef = useRef<HTMLHeadingElement>(null)
  const alertRef = useRef<HTMLDivElement>(null)
  const retry = useRetryWithFocus(
    printers,
    hasFailed(printers),
    headingRef,
    alertRef
  )

  return (
    <section aria-labelledby={HEADING_ID} className="flex flex-col gap-3">
      <h2
        ref={headingRef}
        id={HEADING_ID}
        tabIndex={-1}
        className="rounded-sm text-lg font-semibold outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        Impressora
      </h2>

      {printers.status === "loading" && <PrinterListSkeleton />}

      {hasFailed(printers) && (
        <Alert ref={alertRef} tabIndex={-1} variant="destructive">
          <CircleAlert aria-hidden />
          <AlertTitle>Não foi possível carregar as impressoras.</AlertTitle>
          <AlertDescription>
            <p>Verifique se a API está em execução e tente novamente.</p>
            <Button
              variant="outline"
              size="sm"
              className="text-foreground"
              onClick={retry}
            >
              Tentar novamente
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {printers.status === "success" && printers.data.length === 0 && (
        <div className="flex flex-col items-center gap-4">
          <EmptyState
            icon={Printer}
            title="Nenhuma impressora cadastrada"
            description="Cadastre uma impressora para começar."
          />
          <PrintersLink>Cadastrar impressora</PrintersLink>
        </div>
      )}

      {printers.status === "success" && printers.data.length > 0 && (
        <>
          <PrinterList
            printers={printers.data}
            value={value}
            onValueChange={onValueChange}
            invalid={Boolean(error)}
          />
          {!printers.data.some((p) => p.status === "online") && (
            <div className="flex flex-col items-start gap-3">
              <p className="text-sm text-muted-foreground">
                Nenhuma impressora está pronta para imprimir.
              </p>
              <PrintersLink>Gerenciar impressoras</PrintersLink>
            </div>
          )}
        </>
      )}

      {error && (
        <p id={ERROR_ID} role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
    </section>
  )
}

/** Leads to the title of the printers page, so the focus goes there too. */
function PrintersLink({ children }: { children: string }) {
  return (
    <Button
      variant="outline"
      nativeButton={false}
      render={<Link href="/impressoras#impressoras" />}
      className="h-11 md:h-9"
    >
      {children}
    </Button>
  )
}

function PrinterList({
  printers,
  value,
  onValueChange,
  invalid,
}: {
  printers: PrinterData[]
  value?: string
  onValueChange: (id: string) => void
  invalid: boolean
}) {
  return (
    <RadioGroup
      aria-labelledby={HEADING_ID}
      aria-describedby={invalid ? ERROR_ID : undefined}
      value={value ?? null}
      onValueChange={(id) => onValueChange(id as string)}
      className="gap-0 divide-y rounded-xl border bg-card"
    >
      {printers.map((printer) => {
        const unavailable = printer.status !== "online"

        return (
          <label
            key={printer.id}
            className={cn(
              "flex gap-3 px-4 py-3 first:rounded-t-xl last:rounded-b-xl",
              unavailable
                ? "cursor-not-allowed text-muted-foreground"
                : "cursor-pointer hover:bg-accent"
            )}
          >
            <RadioGroupItem
              value={printer.id}
              disabled={unavailable}
              className="mt-0.5 border-muted-foreground data-disabled:opacity-50"
            />
            <PrinterImage src={photoUrl(printer)} />
            <div className="flex min-w-0 flex-col gap-1 wrap-anywhere">
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span className="font-medium text-foreground">
                  {printer.name}
                </span>
                <PrinterStatusLabel status={printer.status} />
                {printer.simulated && <Badge variant="outline">Simulada</Badge>}
              </div>
              {printer.model && (
                <span className="text-sm text-muted-foreground">
                  {printer.model}
                </span>
              )}
              <span className="text-sm">
                {describeCapabilities(printer.capabilities)}
              </span>
            </div>
          </label>
        )
      })}
    </RadioGroup>
  )
}

function PrinterListSkeleton() {
  return (
    <div
      aria-busy
      aria-label="Carregando impressoras"
      className="divide-y rounded-xl border bg-card"
    >
      {[0, 1, 2].map((i) => (
        <div key={i} className="flex gap-3 px-4 py-3">
          <Skeleton className="mt-0.5 size-4 rounded-full" />
          <div className="flex flex-1 flex-col gap-2">
            <Skeleton className="h-4 w-40" />
            <Skeleton className="h-3 w-56" />
            <Skeleton className="h-3 w-64" />
          </div>
        </div>
      ))}
    </div>
  )
}
