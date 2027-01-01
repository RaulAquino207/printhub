import type { ServerAnswer } from "@/features/printers/print-server"
import {
  MAX_PHOTO_BYTES,
  PHOTO_TYPES,
  type Printer,
} from "@/features/printers/printers"
import type { Loaded } from "@/hooks/use-load"
import { ApiError } from "@/lib/api"

// pt-BR text for the stable codes the API returns. The API is the only place
// that knows which addresses and names are valid.

export type Field = "url" | "name" | "queueName" | "file"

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
  file: {
    required: "Escolha a foto de novo.",
    unsupported_image:
      "Este arquivo não é uma foto JPG, PNG ou WebP, ou está danificado. Escolha outro.",
    too_many_pixels: "A foto passa de 25 megapixels. Escolha uma menor.",
  },
}

const PHOTO_TOO_LARGE = "A foto passa de 5 MB. Escolha uma menor."

export const QUEUE_TAKEN =
  "Esta fila já está vinculada a outra impressora. Selecione outra fila ou escolha Sem vínculo."

type Messages = {
  failed: string
  /** Next to the messages of the fields. */
  refused?: string
  [code: string]: string | undefined
}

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
  savePhoto: {
    refused: "A impressora foi salva, mas a foto não.",
    failed:
      "A impressora foi salva, mas não foi possível confirmar a foto. Tente salvar de novo.",
    printer_not_found: "Esta impressora não está mais cadastrada.",
  },
  deletePrinter: {
    failed: "Não foi possível confirmar se a impressora foi apagada.",
    active_jobs_exist:
      "Aguarde os trabalhos em andamento terminarem para apagar esta impressora.",
  },
} satisfies Record<string, Messages>

export type Operation = keyof typeof operations

/** What to show for a refused or failed request. */
export type Failure = {
  fields: Partial<Record<Field, string>>
  /** Anything that is not about one field. */
  alert?: string
}

export const NO_FAILURE: Failure = { fields: {} }

export function explainFailure(err: unknown, operation: Operation): Failure {
  const messages: Messages = operations[operation]
  if (!(err instanceof ApiError)) return { fields: {}, alert: messages.failed }

  if (err.code === "queue_already_linked")
    return { fields: { queueName: QUEUE_TAKEN } }

  const fields: Failure["fields"] = {}
  if (err.code === "file_too_large") fields.file = PHOTO_TOO_LARGE
  for (const { field, reason } of err.fields) {
    const message = fieldMessages[field as Field]?.[reason]
    if (message) fields[field as Field] = message
  }
  if (Object.keys(fields).length > 0) return { fields, alert: messages.refused }

  return { fields, alert: messages[err.code] ?? messages.failed }
}

/** Why a file cannot be the photo, if the browser can already tell. */
export function photoProblem({
  type,
  size,
}: Pick<File, "type" | "size">): string | undefined {
  // Without a type, the API decides by the content.
  if (type && !PHOTO_TYPES.includes(type))
    return fieldMessages.file.unsupported_image
  if (size > MAX_PHOTO_BYTES) return PHOTO_TOO_LARGE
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
