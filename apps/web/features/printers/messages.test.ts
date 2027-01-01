import { describe, expect, it } from "vitest"

import {
  describeAnswer,
  explainFailure,
  photoProblem,
  queuesNotice,
  QUEUE_TAKEN,
  statusHint,
} from "@/features/printers/messages"
import type { Queue, ServerAnswer } from "@/features/printers/print-server"
import { MAX_PHOTO_BYTES, type Printer } from "@/features/printers/printers"
import type { Loaded } from "@/hooks/use-load"
import { ApiError } from "@/lib/api"

function queue(name: string, linkedPrinterId: string | null = null): Queue {
  return {
    name,
    description: "",
    model: "",
    linkedPrinterId,
    linkedPrinterName: linkedPrinterId && `Printer ${linkedPrinterId}`,
  }
}

function answer(...queues: Queue[]): ServerAnswer {
  return { reachable: true, simulated: false, queues }
}

const unreachable: ServerAnswer = { ...answer(), reachable: false }

describe("explainFailure", () => {
  it("puts a refused value on its field", () => {
    const err = new ApiError(422, "validation_failed", [
      { field: "name", reason: "too_long" },
      { field: "queueName", reason: "invalid_format" },
    ])
    expect(explainFailure(err, "createPrinter")).toEqual({
      fields: {
        name: "O nome deve ter até 100 caracteres.",
        queueName:
          "O PrintHub não aceita o nome desta fila. Selecione outra fila ou escolha Sem vínculo.",
      },
    })
  })

  it("puts a taken queue on the queue field", () => {
    const err = new ApiError(409, "queue_already_linked")
    expect(explainFailure(err, "updatePrinter")).toEqual({
      fields: { queueName: QUEUE_TAKEN },
    })
  })

  it.each([
    [
      new ApiError(413, "file_too_large"),
      "A foto passa de 5 MB. Escolha uma menor.",
    ],
    [
      new ApiError(422, "validation_failed", [
        { field: "file", reason: "unsupported_image" },
      ]),
      "Este arquivo não é uma foto JPG, PNG ou WebP, ou está danificado. Escolha outro.",
    ],
    [
      new ApiError(422, "validation_failed", [
        { field: "file", reason: "too_many_pixels" },
      ]),
      "A foto passa de 25 megapixels. Escolha uma menor.",
    ],
  ])(
    "says the printer was saved when its photo is refused (%#)",
    (err, file) => {
      expect(explainFailure(err, "savePhoto")).toEqual({
        fields: { file },
        alert: "A impressora foi salva, mas a foto não.",
      })
    }
  )

  it.each([
    ["saveServer", /trocar o endereço/],
    ["updatePrinter", /trocar ou remover o vínculo/],
    ["deletePrinter", /apagar esta impressora/],
  ] as const)("says what unfinished jobs block in %s", (operation, message) => {
    const err = new ApiError(409, "active_jobs_exist")
    expect(explainFailure(err, operation).alert).toMatch(message)
  })

  it.each([
    ["a network failure", new TypeError("Failed to fetch")],
    ["an unknown code", new ApiError(500, "internal_error")],
    [
      "a field this screen does not have",
      new ApiError(422, "validation_failed", [
        { field: "other", reason: "required" },
      ]),
    ],
  ])("does not claim anything after %s", (_, err) => {
    expect(explainFailure(err, "deletePrinter")).toEqual({
      fields: {},
      alert: "Não foi possível confirmar se a impressora foi apagada.",
    })
  })
})

it.each([
  ["image/jpeg", MAX_PHOTO_BYTES, undefined],
  ["image/webp", 1, undefined],
  ["image/png", MAX_PHOTO_BYTES + 1, /5 MB/],
  ["image/gif", 1, /JPG, PNG ou WebP/],
  ["image/svg+xml", 1, /JPG, PNG ou WebP/],
  ["", 1, undefined],
  ["", MAX_PHOTO_BYTES + 1, /5 MB/],
])("checks a photo before sending it (%#)", (type, size, problem) => {
  const result = photoProblem({ type, size })
  if (problem) expect(result).toMatch(problem)
  else expect(result).toBeUndefined()
})

it.each([
  [unreachable, "Não foi possível conectar ao servidor de impressão."],
  [answer(), "Conexão bem-sucedida. Nenhuma fila encontrada."],
  [answer(queue("a")), "Conexão bem-sucedida. 1 fila encontrada."],
  [
    answer(queue("a"), queue("b")),
    "Conexão bem-sucedida. 2 filas encontradas.",
  ],
])("describes a connection test (%#)", (result, text) => {
  expect(describeAnswer(result)).toBe(text)
})

describe("queuesNotice", () => {
  const loaded = (data: ServerAnswer, stale = false) =>
    ({ status: "success", data, stale }) satisfies Loaded<ServerAnswer>

  it("asks for the address before blaming the server", () => {
    expect(queuesNotice(loaded(unreachable), "")).toEqual({
      text: "Salve o endereço do servidor para listar as filas.",
    })
    expect(queuesNotice(loaded(unreachable), "http://pi:631").failed).toBe(true)
    expect(queuesNotice(loaded(unreachable), undefined).failed).toBe(true)
  })

  it("tells no queues from no free queues", () => {
    expect(queuesNotice(loaded(answer())).text).toBe(
      "Nenhuma fila encontrada no servidor."
    )
    expect(queuesNotice(loaded(answer(queue("a", "1")))).text).toBe(
      "Todas as filas já estão vinculadas."
    )
  })

  it("says when the list is from before a failure", () => {
    expect(queuesNotice(loaded(answer(queue("a")), true))).toEqual({
      text: "Não foi possível atualizar as filas.",
      failed: true,
    })
  })

  it("says nothing when there is a queue to choose", () => {
    expect(queuesNotice(loaded(answer(queue("a", "1"), queue("b"))))).toEqual(
      {}
    )
  })
})

it("names the queue that is missing", () => {
  const printer = { status: "queue_missing", queueName: "hp" } as Printer
  expect(statusHint(printer)).toBe(
    "A fila hp sumiu do servidor. O vínculo foi mantido."
  )
})
