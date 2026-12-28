import { describe, expect, it } from "vitest"

import {
  describeAnswer,
  explainFailure,
  queueChoices,
  queuesNotice,
  QUEUE_TAKEN,
  statusHint,
  withTakenQueue,
} from "@/features/printers/messages"
import type { Queue, ServerAnswer } from "@/features/printers/print-server"
import type { Printer } from "@/features/printers/printers"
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

describe("queueChoices", () => {
  const mine = queue("mine", "1")
  const other = queue("other", "2")
  const free = queue("free")
  const printer = { id: "1", queueName: "mine" }

  it("separates the current queue, the free ones and the taken ones", () => {
    expect(queueChoices([mine, other, free], printer)).toEqual({
      current: { name: "mine", model: "" },
      free: [free],
      taken: [other],
    })
  })

  it("has no current queue when registering", () => {
    expect(queueChoices([mine, other, free])).toEqual({
      free: [free],
      taken: [mine, other],
    })
  })

  it("keeps the link the server does not list", () => {
    expect(queueChoices([], printer).current).toEqual({ name: "mine" })
  })

  it("does not offer a refused queue until a new list has it free", () => {
    const old = withTakenQueue(answer(free, other), "free")
    expect(queueChoices(old.queues, undefined, "free")).toEqual({
      free: [],
      taken: [
        {
          ...free,
          linkedPrinterId: "unknown",
          linkedPrinterName: "outra impressora",
        },
        other,
      ],
    })
    expect(queueChoices([free], undefined, "free").free).toEqual([free])
  })

  it("does not offer the current queue after it was refused", () => {
    const { queues } = withTakenQueue(answer(mine), "mine")
    expect(queueChoices(queues, printer, "mine").current).toBeUndefined()
    expect(queueChoices([], printer, "mine").current).toBeUndefined()
    expect(queueChoices([mine], printer, "mine").current).toBeDefined()
  })

  it("does not offer the current queue when a new list has it taken", () => {
    const lost = queue("mine", "2")
    expect(queueChoices([lost, free], printer)).toEqual({
      free: [free],
      taken: [lost],
    })
  })

  it("offers a queue once", () => {
    const unlinked = queue("mine")
    expect(queueChoices([unlinked], printer).free).toEqual([])
    expect(queueChoices([unlinked], printer, "mine")).toEqual({
      free: [unlinked],
      taken: [],
    })
  })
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
