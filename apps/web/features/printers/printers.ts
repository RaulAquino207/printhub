import { requestJson } from "@/lib/api"
import {
  arrayOf,
  isBoolean,
  isNumber,
  isString,
  isUndefined,
  nullable,
  oneOf,
  shape,
} from "@/lib/shape"

// Mirrors the API contract of /api/v1/printers.

export type PrinterStatus =
  "online" | "offline" | "unlinked" | "queue_missing" | "server_unreachable"
export type ColorMode = "monochrome" | "color"
export type Orientation = "portrait" | "landscape"

export type PrinterCapabilities = {
  colorModes: ColorMode[]
  paperSizes: string[]
  orientations: Orientation[]
  duplex: boolean
  pageRanges: boolean
  maxCopies: number
}

export type Printer = {
  id: string
  name: string
  /** Empty unless the queue answered. */
  model: string
  /** The queue it prints to; null while it is not linked. */
  queueName: string | null
  status: PrinterStatus
  simulated: boolean
  capabilities: PrinterCapabilities
}

const isPrinter = shape<Printer>({
  id: isString,
  name: isString,
  model: isString,
  queueName: nullable(isString),
  status: oneOf<PrinterStatus>(
    "online",
    "offline",
    "unlinked",
    "queue_missing",
    "server_unreachable"
  ),
  simulated: isBoolean,
  capabilities: shape<PrinterCapabilities>({
    colorModes: arrayOf(oneOf<ColorMode>("monochrome", "color")),
    paperSizes: arrayOf(isString),
    orientations: arrayOf(oneOf<Orientation>("portrait", "landscape")),
    duplex: isBoolean,
    pageRanges: isBoolean,
    maxCopies: isNumber,
  }),
})

const PATH = "/api/v1/printers"

export async function fetchPrinters(signal?: AbortSignal): Promise<Printer[]> {
  const isList = shape({ printers: arrayOf(isPrinter) })
  return (await requestJson(PATH, isList, { signal })).printers
}

/** The same printers after the API refused to print on `id`. */
export function withRefusedPrinter(printers: Printer[], id: string): Printer[] {
  return printers.map((p) => (p.id === id ? { ...p, status: "offline" } : p))
}

export type PrinterInput = Pick<Printer, "name" | "queueName">

export function createPrinter(input: PrinterInput): Promise<Printer> {
  return requestJson(PATH, isPrinter, { method: "POST", body: input })
}

export function updatePrinter(
  id: string,
  input: PrinterInput
): Promise<Printer> {
  return requestJson(`${PATH}/${id}`, isPrinter, { method: "PUT", body: input })
}

export function deletePrinter(id: string): Promise<void> {
  return requestJson(`${PATH}/${id}`, isUndefined, { method: "DELETE" })
}

const paperSizeLabels: Record<string, string> = {
  A4: "A4",
  Letter: "Carta",
  Legal: "Ofício",
}

/** One-line pt-BR summary of what a printer supports. */
export function describeCapabilities(c: PrinterCapabilities): string {
  if (c.colorModes.length === 0) {
    return "Recursos indisponíveis"
  }
  return [
    c.colorModes.includes("color") ? "Colorida" : "Preto e branco",
    c.paperSizes.map((size) => paperSizeLabels[size] ?? size).join(", "),
    c.duplex ? "Frente e verso" : "Só frente",
  ].join(" · ")
}
