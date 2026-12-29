import { API_URL, requestJson } from "@/lib/api"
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
  /** Changes with every new photo; empty when there is none. */
  photoVersion: string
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
  photoVersion: isString,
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

/** The types the API accepts. */
export const PHOTO_TYPES = ["image/jpeg", "image/png", "image/webp"]
/** Mirrors MaxPhotoBytes in the API. */
export const MAX_PHOTO_BYTES = 5 * 1024 * 1024

const photoPath = (id: string) => `${PATH}/${id}/photo`

/**
 * Where the photo of a printer is, if it has one. A new photo has a new
 * address, so the browser never shows the old one.
 */
export function photoUrl({
  id,
  photoVersion,
}: Pick<Printer, "id" | "photoVersion">): string | undefined {
  if (!photoVersion) return undefined
  return `${API_URL}${photoPath(id)}?v=${encodeURIComponent(photoVersion)}`
}

/** Replaces the photo, or removes it with null. Returns the new version. */
export async function changePhoto(
  id: string,
  photo: File | null
): Promise<string> {
  if (photo === null) {
    await requestJson(photoPath(id), isUndefined, { method: "DELETE" })
    return ""
  }
  const body = new FormData()
  body.append("file", photo)
  const isSaved = shape({ photoVersion: isString })
  return (await requestJson(photoPath(id), isSaved, { method: "PUT", body }))
    .photoVersion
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
