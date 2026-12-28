"use client"

import { useState } from "react"
import { CircleAlert } from "lucide-react"

import { DocumentPicker } from "@/features/jobs/document-picker"
import { DocumentPreview } from "@/features/jobs/document-preview"
import { JobStatusPanel } from "@/features/jobs/job-status"
import {
  colorModeLabels,
  defaultOptions,
  orientationLabels,
  paperSizeLabels,
  PrintOptionsForm,
} from "@/features/jobs/print-options-form"
import { PrinterPicker } from "@/features/printers/printer-picker"
import { Alert, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Progress, ProgressLabel } from "@/components/ui/progress"
import { fetchPrinters, withRefusedPrinter } from "@/features/printers/printers"
import { useLoad } from "@/hooks/use-load"
import { ApiError } from "@/lib/api"
import {
  createJob,
  MAX_UPLOAD_BYTES,
  type Job,
  type PrintOptions,
} from "@/features/jobs/jobs"
import { documentKind, type DocumentKind } from "@/features/jobs/documents"
import { imageToPdf } from "@/features/jobs/image-to-pdf"
import { fieldMessage, formatBytes } from "@/features/jobs/messages"
import { exceedsPageCount, parsePageRanges } from "@/features/jobs/page-ranges"

type Errors = Record<string, string>

/** Returns errors without the given field. */
function without(errors: Errors, field: string): Errors {
  const rest = { ...errors }
  delete rest[field]
  return rest
}

function validate(
  file: File | null,
  options: PrintOptions | null,
  maxCopies: number,
  pageCount: number | null
): Errors {
  const errors: Errors = {}
  if (!file) {
    errors.file = fieldMessage("file", "required")
  } else if (!documentKind(file)) {
    errors.file = "Selecione um PDF, JPG ou PNG."
  } else if (file.size > MAX_UPLOAD_BYTES) {
    errors.file = `O arquivo tem ${formatBytes(file.size)}; o limite é ${formatBytes(MAX_UPLOAD_BYTES)}.`
  }
  if (options) {
    if (!(options.copies >= 1 && options.copies <= maxCopies)) {
      errors.copies = `Escolha entre 1 e ${maxCopies} cópias.`
    }
    if (options.pageRanges && !parsePageRanges(options.pageRanges)) {
      errors.pageRanges = fieldMessage("pageRanges", "invalid_format")
    } else if (
      pageCount !== null &&
      exceedsPageCount(options.pageRanges, pageCount)
    ) {
      errors.pageRanges =
        pageCount === 1
          ? "O documento tem 1 página."
          : `O documento tem ${pageCount} páginas.`
    }
  }
  return errors
}

/** One line with the chosen options, shown next to the submit action. */
function summarize(options: PrintOptions, kind: DocumentKind | null) {
  return [
    options.copies === 1 ? "1 cópia" : `${options.copies} cópias`,
    colorModeLabels[options.colorMode],
    paperSizeLabels[options.paperSize] ?? options.paperSize,
    orientationLabels[options.orientation],
    options.duplex ? "Frente e verso" : null,
    kind !== "image" && options.pageRanges
      ? `Páginas ${options.pageRanges}`
      : null,
  ]
    .filter(Boolean)
    .join(" · ")
}

/**
 * The "Nova impressão" flow: pick a document, a printer and options, submit,
 * then follow the job. Checks here only give fast feedback; the API validates
 * everything again.
 */
export function NewPrintJob() {
  const printers = useLoad(fetchPrinters)
  const [file, setFile] = useState<File | null>(null)
  // null: the chosen printer was refused, and another choice is needed.
  const [chosenPrinterId, setChosenPrinterId] = useState<string | null>()
  // null means "the defaults of the selected printer".
  const [options, setOptions] = useState<PrintOptions | null>(null)
  const [errors, setErrors] = useState<Errors>({})
  const [formError, setFormError] = useState<string>()
  const [progress, setProgress] = useState<number | null>(null)
  const [job, setJob] = useState<Job | null>(null)
  // Known once the preview has read the document.
  const [pageCount, setPageCount] = useState<number | null>(null)
  const [converting, setConverting] = useState(false)
  // Changes with every selected file, so the preview starts over.
  const [fileKey, setFileKey] = useState(0)

  const available =
    printers.status === "success"
      ? printers.data.filter((p) => p.status === "online")
      : []
  // Until the user chooses, preselect the first printer that can print now.
  const printerId =
    chosenPrinterId === undefined ? available[0]?.id : chosenPrinterId
  const printer = available.find((p) => p.id === printerId)
  const effectiveOptions =
    options ?? (printer ? defaultOptions(printer.capabilities) : null)
  const kind = file ? documentKind(file) : null
  const submitting = progress !== null || converting

  function choosePrinter(id: string) {
    setChosenPrinterId(id)
    setOptions(null) // options depend on the printer's capabilities
    setErrors((e) => without(e, "printerId"))
  }

  function reset() {
    setFile(null)
    setOptions(null)
    setErrors({})
    setFormError(undefined)
    setJob(null)
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setFormError(undefined)

    const found = validate(
      file,
      effectiveOptions,
      printer?.capabilities.maxCopies ?? 1,
      pageCount
    )
    setErrors(found)
    if (
      Object.keys(found).length > 0 ||
      !file ||
      !printer ||
      !effectiveOptions
    ) {
      return
    }

    try {
      let upload = file
      let options = effectiveOptions
      if (kind === "image") {
        // Images become a one-page PDF on the chosen paper; the API and CUPS
        // only ever receive PDFs.
        setConverting(true)
        upload = await imageToPdf(file, options.paperSize, options.orientation)
        options = { ...options, pageRanges: "" }
        setConverting(false)
      }
      setProgress(0)
      setJob(
        await createJob(
          { printerId: printer.id, options, file: upload },
          setProgress
        )
      )
    } catch (err) {
      if (err instanceof ApiError && err.fields.length > 0) {
        setErrors(
          Object.fromEntries(
            err.fields.map((f) => [f.field, fieldMessage(f.field, f.reason)])
          )
        )
        if (err.fields.some((f) => f.field === "printerId")) {
          // The list is out of date. The printer is not a choice again before
          // a new list says so, and that list may not arrive.
          setChosenPrinterId(null)
          setOptions(null)
          printers.update(
            (list) => list && withRefusedPrinter(list, printer.id)
          )
          printers.refresh()
        }
      } else if (err instanceof ApiError && err.code === "file_too_large") {
        setErrors({
          file: `O arquivo excede o limite de ${formatBytes(MAX_UPLOAD_BYTES)}.`,
        })
      } else {
        setFormError(
          "Não foi possível enviar o documento. Verifique a conexão com a API e tente novamente."
        )
      }
    } finally {
      setConverting(false)
      setProgress(null)
    }
  }

  if (job) {
    return <JobStatusPanel initialJob={job} onNewJob={reset} />
  }

  return (
    <form
      onSubmit={submit}
      noValidate
      // Desktop: document, options and preview in the main column; printers
      // and the submit action in a side panel that follows the scroll.
      // Mobile: one column (document, printers, options, preview) with the
      // submit action in a bar fixed to the bottom of the screen.
      className="grid gap-8 pb-32 lg:grid-cols-[minmax(0,1fr)_24rem] lg:grid-rows-[auto_auto_1fr] lg:pb-0"
    >
      <section
        aria-labelledby="document-heading"
        className="flex flex-col gap-3 lg:col-start-1 lg:row-start-1"
      >
        <h2 id="document-heading" className="text-lg font-semibold">
          Documento
        </h2>
        <DocumentPicker
          file={file}
          onChange={(f) => {
            setFile(f)
            setFileKey((k) => k + 1)
            setPageCount(null)
            setErrors((e) => without(without(e, "file"), "pageRanges"))
          }}
          error={errors.file}
          disabled={submitting}
        />
      </section>

      <aside className="flex flex-col gap-6 lg:sticky lg:top-6 lg:col-start-2 lg:row-span-3 lg:row-start-1 lg:self-start lg:rounded-xl lg:border lg:bg-card lg:p-6">
        <PrinterPicker
          printers={printers}
          value={printer?.id}
          onValueChange={choosePrinter}
          error={errors.printerId}
        />

        <div className="fixed inset-x-0 bottom-0 z-10 flex flex-col gap-3 border-t bg-background px-4 pt-3 pb-[calc(0.75rem+env(safe-area-inset-bottom))] lg:static lg:border-0 lg:bg-transparent lg:p-0">
          {printer && effectiveOptions && (
            <p className="text-sm text-muted-foreground">
              {summarize(effectiveOptions, kind)}
            </p>
          )}

          {formError && (
            <Alert variant="destructive">
              <CircleAlert aria-hidden />
              <AlertTitle>{formError}</AlertTitle>
            </Alert>
          )}

          {progress !== null && (
            <Progress value={Math.round(progress * 100)}>
              <ProgressLabel>Enviando documento…</ProgressLabel>
            </Progress>
          )}

          <Button
            type="submit"
            size="lg"
            className="h-11 w-full"
            disabled={submitting || !printer}
          >
            {converting
              ? "Preparando imagem…"
              : submitting
                ? "Enviando…"
                : "Imprimir"}
          </Button>
        </div>
      </aside>

      {printer && effectiveOptions && (
        <section
          aria-labelledby="options-heading"
          className="flex flex-col gap-4 lg:col-start-1 lg:row-start-2"
        >
          <h2 id="options-heading" className="text-lg font-semibold">
            Opções
          </h2>
          <PrintOptionsForm
            capabilities={printer.capabilities}
            allowPageRanges={kind !== "image"}
            value={effectiveOptions}
            onChange={setOptions}
            errors={errors}
            disabled={submitting}
          />
        </section>
      )}

      {file && kind && effectiveOptions && (
        <div className="lg:col-start-1 lg:row-start-3">
          <DocumentPreview
            key={fileKey}
            file={file}
            kind={kind}
            paperSize={effectiveOptions.paperSize}
            orientation={effectiveOptions.orientation}
            colorMode={effectiveOptions.colorMode}
            pageRanges={effectiveOptions.pageRanges}
            onPageCount={setPageCount}
          />
        </div>
      )}
    </form>
  )
}
