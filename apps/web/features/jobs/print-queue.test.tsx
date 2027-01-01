import { renderToStaticMarkup } from "react-dom/server"
import { expect, it, vi } from "vitest"

import type { Job } from "@/features/jobs/jobs"
import { PrintQueue } from "@/features/jobs/print-queue"
import { usePrintQueue } from "@/features/jobs/use-print-queue"

vi.mock("@/features/jobs/use-print-queue")

function render(photoVersion: string) {
  const at = "2026-01-01T00:00:00Z"
  const job: Job = {
    id: "1",
    status: "completed",
    printer: {
      id: "p",
      name: "Sala",
      model: "",
      simulated: false,
      photoVersion,
    },
    document: { name: "a.pdf", sizeBytes: 1 },
    options: {
      copies: 1,
      colorMode: "monochrome",
      paperSize: "A4",
      orientation: "portrait",
      duplex: false,
      pageRanges: "",
    },
    createdBy: "",
    createdAt: at,
    updatedAt: at,
    history: [],
  }
  vi.mocked(usePrintQueue).mockReturnValue({
    status: "success",
    active: [],
    recent: [job],
    refresh: () => {},
  })
  return renderToStaticMarkup(<PrintQueue />)
}

it.each(["1", "2"])(
  "shows the current photo of the printer (%s)",
  (version) => {
    const html = render(version)
    expect(html).toMatch(
      new RegExp(`<img src="[^"]*/printers/p/photo\\?v=${version}"`)
    )
    expect(html).not.toContain("lucide-printer")
  }
)

it("shows the icon for a printer that was deleted", () => {
  const html = render("")
  expect(html).not.toContain("<img")
  expect(html).toContain("lucide-printer")
})
