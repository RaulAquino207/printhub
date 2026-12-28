import { requestJson } from "@/lib/api"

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

export async function fetchPrinters(signal?: AbortSignal): Promise<Printer[]> {
  const body = await requestJson<{ printers: Printer[] }>("/api/v1/printers", {
    signal,
  })
  return body.printers
}

export type PrinterInput = Pick<Printer, "name" | "queueName">

export function createPrinter(input: PrinterInput): Promise<Printer> {
  return requestJson("/api/v1/printers", { method: "POST", body: input })
}

export function updatePrinter(
  id: string,
  input: PrinterInput
): Promise<Printer> {
  return requestJson(`/api/v1/printers/${id}`, { method: "PUT", body: input })
}

export function deletePrinter(id: string): Promise<void> {
  return requestJson(`/api/v1/printers/${id}`, { method: "DELETE" })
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
