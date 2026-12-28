import type { Queue, ServerAnswer } from "@/features/printers/print-server"
import type { Printer } from "@/features/printers/printers"
import type { Loaded } from "@/hooks/use-load"
import { ApiError } from "@/lib/api"

// pt-BR text for the stable codes the API returns. The API is the only place
// that knows which addresses and names are valid.

export type Field = "url" | "name" | "queueName"

const fieldMessages: Record<Field, Record<string, string>> = {
  url: {
    required: "Informe o endereço do servidor.",
    invalid_format:
      "Informe um endereço válido com http:// ou https://, sem usuário ou senha.",
  },
  name: {
    required: "Informe o nome da impressora.",
    too_long: "O nome deve ter até 100 caracteres.",
    invalid_format: "Revise os caracteres do nome da impressora.",
  },
  queueName: {
    invalid_format:
      "O PrintHub não aceita o nome desta fila. Selecione outra fila ou escolha Sem vínculo.",
  },
}

export const QUEUE_TAKEN =
  "Esta fila já está vinculada a outra impressora. Selecione outra fila ou escolha Sem vínculo."

const operations = {
  testServer: {
    failed:
      "Não foi possível testar a conexão. Verifique a API e tente novamente.",
  },
  saveServer: {
    failed: "Não foi possível confirmar o endereço salvo.",
    active_jobs_exist:
      "Aguarde os trabalhos em andamento terminarem para trocar o endereço.",
  },
  createPrinter: {
    failed:
      "Não foi possível confirmar o cadastro. Confira a lista antes de tentar de novo.",
  },
  updatePrinter: {
    failed: "Não foi possível confirmar as alterações.",
    active_jobs_exist:
      "Aguarde os trabalhos em andamento terminarem para trocar ou remover o vínculo. Para salvar só o nome, mantenha a fila atual.",
    printer_not_found: "Esta impressora não está mais cadastrada.",
  },
  deletePrinter: {
    failed: "Não foi possível confirmar se a impressora foi apagada.",
    active_jobs_exist:
      "Aguarde os trabalhos em andamento terminarem para apagar esta impressora.",
  },
} satisfies Record<string, { failed: string; [code: string]: string }>

/** What to show for a refused or failed request. */
export type Failure = {
  fields: Partial<Record<Field, string>>
  /** Anything that is not about one field. */
  alert?: string
}

export const NO_FAILURE: Failure = { fields: {} }

export function explainFailure(
  err: unknown,
  operation: keyof typeof operations
): Failure {
  const messages: { failed: string; [code: string]: string } =
    operations[operation]
  if (!(err instanceof ApiError)) return { fields: {}, alert: messages.failed }

  if (err.code === "queue_already_linked")
    return { fields: { queueName: QUEUE_TAKEN } }

  const fields: Failure["fields"] = {}
  for (const { field, reason } of err.fields) {
    const message = fieldMessages[field as Field]?.[reason]
    if (message) fields[field as Field] = message
  }
  if (Object.keys(fields).length > 0) return { fields }

  return { fields, alert: messages[err.code] ?? messages.failed }
}

/** The result of a connection test, in one sentence. */
export function describeAnswer({ reachable, queues }: ServerAnswer) {
  if (!reachable) return "Não foi possível conectar ao servidor de impressão."
  if (queues.length === 0)
    return "Conexão bem-sucedida. Nenhuma fila encontrada."
  return queues.length === 1
    ? "Conexão bem-sucedida. 1 fila encontrada."
    : `Conexão bem-sucedida. ${queues.length} filas encontradas.`
}

/** What the visitor can do about a printer that cannot print. */
export function statusHint({ status, queueName }: Printer) {
  switch (status) {
    case "online":
      return undefined
    case "offline":
      return "Verifique se a impressora está ligada e conectada ao servidor."
    case "unlinked":
      return "Vincule uma fila para imprimir."
    case "queue_missing":
      return `A fila ${queueName} sumiu do servidor. O vínculo foi mantido.`
    case "server_unreachable":
      return "Confira o endereço e se o servidor está ligado."
  }
}

export type QueueChoices = {
  /** The queue the edited printer is linked to. */
  current?: { name: string; model?: string }
  free: Queue[]
  /** Linked to other printers. */
  taken: Queue[]
}

/** Splits the queues by who can choose them; `printer` is being edited. */
export function queueChoices(
  queues: Queue[],
  printer?: Pick<Printer, "id" | "queueName">,
  /** The queue the API last refused for this printer, as already linked. */
  refused?: string
): QueueChoices {
  const own = queues.find((q) => printer && q.linkedPrinterId === printer.id)
  const taken = queues.filter((q) => q.linkedPrinterId !== null && q !== own)
  // The link stays a choice when the server does not list the queue.
  const name = printer?.queueName
  const lost = name === refused || taken.some((q) => q.name === name)
  const current =
    name && (own || !lost) ? { name, model: own?.model } : undefined
  return {
    current,
    free: queues.filter(
      (q) => q.linkedPrinterId === null && q.name !== current?.name
    ),
    taken,
  }
}

/** The same queues after the API said that `name` belongs to a printer. */
export function withTakenQueue(answer: ServerAnswer, name: string) {
  return {
    ...answer,
    queues: answer.queues.map((q) =>
      q.name === name
        ? {
            ...q,
            linkedPrinterId: "unknown",
            linkedPrinterName: "outra impressora",
          }
        : q
    ),
  }
}

/** What to say about the queues in the printer form, if anything. */
export function queuesNotice(
  queues: Loaded<ServerAnswer>,
  /** Unknown while the address could not be loaded. */
  serverUrl?: string
): { text?: string; failed?: boolean } {
  if (queues.status === "loading") return { text: "Carregando filas…" }
  if (queues.status === "error")
    return { text: "Não foi possível carregar as filas.", failed: true }
  if (queues.stale)
    return { text: "Não foi possível atualizar as filas.", failed: true }
  const { reachable, queues: found } = queues.data
  if (!reachable) {
    return serverUrl === ""
      ? { text: "Salve o endereço do servidor para listar as filas." }
      : {
          text: "Não foi possível consultar as filas no servidor de impressão.",
          failed: true,
        }
  }
  if (found.length === 0)
    return { text: "Nenhuma fila encontrada no servidor." }
  if (found.every((queue) => queue.linkedPrinterId !== null))
    return { text: "Todas as filas já estão vinculadas." }
  return {}
}
