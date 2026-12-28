"use client"

import { useEffect, useRef, useState, type RefObject } from "react"
import { CircleAlert, CircleCheck } from "lucide-react"

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import {
  describeAnswer,
  explainFailure,
  NO_FAILURE,
} from "@/features/printers/messages"
import {
  savePrintServer,
  testPrintServer,
  type PrintServer,
  type ServerAnswer,
} from "@/features/printers/print-server"
import { useRetryWithFocus, type Load } from "@/hooks/use-load"

const HEADING_ID = "print-server-heading"

export function PrintServerPanel({
  server,
  onSaved,
}: {
  server: Load<PrintServer>
  onSaved: () => void
}) {
  const inputRef = useRef<HTMLInputElement>(null)
  const alertRef = useRef<HTMLDivElement>(null)
  const retry = useRetryWithFocus(server, inputRef, alertRef)

  return (
    <section aria-labelledby={HEADING_ID} className="flex flex-col gap-3">
      <div className="flex min-h-9 items-center gap-2">
        <h2 id={HEADING_ID} className="text-lg font-semibold">
          Servidor de impressão
        </h2>
        {server.status === "success" && server.data.simulated && (
          <Badge variant="outline">Simulado</Badge>
        )}
      </div>

      {server.status === "loading" && (
        <div className="flex flex-col gap-3 rounded-xl border bg-card p-4">
          <p role="status" className="text-sm text-muted-foreground">
            Carregando endereço…
          </p>
          <Skeleton className="h-9 w-full" />
        </div>
      )}

      {server.status === "error" && (
        <Alert ref={alertRef} tabIndex={-1} variant="destructive">
          <CircleAlert aria-hidden />
          <AlertTitle>Não foi possível carregar o endereço.</AlertTitle>
          <AlertDescription>
            <Button
              variant="outline"
              size="sm"
              className="mt-2 text-foreground"
              onClick={retry}
            >
              Tentar novamente
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {server.status === "success" && (
        <PrintServerForm
          server={server.data}
          inputRef={inputRef}
          onSaved={(saved) => {
            server.update(() => saved)
            onSaved()
          }}
          onUncertain={server.refresh}
        />
      )}
    </section>
  )
}

function PrintServerForm({
  server,
  inputRef,
  onSaved,
  onUncertain,
}: {
  server: PrintServer
  inputRef: RefObject<HTMLInputElement | null>
  onSaved: (server: PrintServer) => void
  /** The address may have been saved, or not. */
  onUncertain: () => void
}) {
  const [url, setUrl] = useState(server.url)
  const [action, setAction] = useState<"testing" | "saving">()
  const [answer, setAnswer] = useState<ServerAnswer>()
  const [failure, setFailure] = useState(NO_FAILURE)
  const test = useRef<AbortController>(null)
  const alertRef = useRef<HTMLDivElement>(null)

  const address = url.trim()
  const saved = address !== "" && address === server.url
  const error = failure.fields.url

  useEffect(() => {
    if (failure.fields.url) inputRef.current?.focus()
    else if (failure.alert) alertRef.current?.focus()
  }, [failure, inputRef])

  function change(value: string) {
    setUrl(value)
    setAnswer(undefined)
    setFailure(NO_FAILURE)
    // An answer about the previous address would be read as this one's.
    test.current?.abort()
    setAction(undefined)
  }

  function start(next: "testing" | "saving") {
    setFailure(NO_FAILURE)
    setAction(next)
  }

  async function testConnection() {
    if (action) return
    start("testing")
    setAnswer(undefined)
    const { signal } = (test.current = new AbortController())
    try {
      const answer = await testPrintServer(address, signal)
      if (signal.aborted) return
      setAnswer(answer)
    } catch (err) {
      if (signal.aborted) return
      setFailure(explainFailure(err, "testServer"))
    }
    setAction(undefined)
  }

  async function save(e: React.FormEvent) {
    e.preventDefault()
    if (action || saved) return
    start("saving")
    try {
      const server = await savePrintServer(address)
      setUrl(server.url)
      onSaved(server)
    } catch (err) {
      const failure = explainFailure(err, "saveServer")
      setFailure(failure)
      if (failure.alert) onUncertain()
    }
    setAction(undefined)
  }

  return (
    <div className="flex flex-col gap-4 rounded-xl border bg-card p-4">
      <form
        onSubmit={save}
        noValidate
        aria-busy={action !== undefined}
        className="flex flex-col gap-4"
      >
        <Field data-invalid={!!error}>
          <FieldLabel htmlFor="server-url">Endereço do servidor</FieldLabel>
          <Input
            ref={inputRef}
            id="server-url"
            inputMode="url"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            required
            aria-invalid={!!error}
            aria-describedby={
              error ? "server-url-help server-url-error" : "server-url-help"
            }
            readOnly={action === "saving"}
            className="h-11 read-only:bg-muted md:h-9"
            value={url}
            onChange={(e) => change(e.target.value)}
          />
          <FieldDescription id="server-url-help" className="wrap-anywhere">
            Use http:// ou https://. A porta padrão do CUPS é 631. Exemplo:
            http://servidor.local:631.
          </FieldDescription>
          <FieldError id="server-url-error">{error}</FieldError>
        </Field>

        {/* aria-disabled instead of disabled: the button keeps the focus. */}
        <div className="flex flex-col gap-2">
          <Button
            variant="outline"
            className="h-11 aria-disabled:cursor-wait md:h-9"
            aria-disabled={action !== undefined}
            onClick={testConnection}
          >
            {action === "testing" ? "Testando conexão…" : "Testar conexão"}
          </Button>
          <Button
            type="submit"
            className="h-11 aria-disabled:cursor-not-allowed aria-disabled:opacity-50 md:h-9"
            aria-disabled={action !== undefined || saved}
          >
            {action === "saving" ? "Salvando endereço…" : "Salvar endereço"}
          </Button>
        </div>
      </form>

      {failure.alert && (
        <Alert ref={alertRef} tabIndex={-1} variant="destructive">
          <CircleAlert aria-hidden />
          <AlertTitle>{failure.alert}</AlertTitle>
        </Alert>
      )}

      {/* Outside the form: aria-busy silences what is inside it. */}
      <div role="status" className="flex flex-col gap-3 text-sm empty:hidden">
        {action && (
          <p className="sr-only">
            {action === "testing" ? "Testando conexão…" : "Salvando endereço…"}
          </p>
        )}
        {!action && saved && (
          <p className="text-muted-foreground">Endereço salvo.</p>
        )}
        {!action && server.url === "" && (
          <p className="text-muted-foreground">Nenhum endereço salvo.</p>
        )}
        {answer && <TestResult answer={answer} />}
      </div>
    </div>
  )
}

function TestResult({ answer }: { answer: ServerAnswer }) {
  const Icon = answer.reachable ? CircleCheck : CircleAlert

  return (
    <div className="flex flex-col gap-2 border-t pt-3">
      <p className="flex items-start gap-1.5 font-medium">
        <Icon
          aria-hidden
          className={
            answer.reachable
              ? "mt-0.5 size-4 shrink-0 text-success"
              : "mt-0.5 size-4 shrink-0 text-destructive"
          }
        />
        {describeAnswer(answer)}
        {answer.simulated && <Badge variant="outline">Simulado</Badge>}
      </p>
      {answer.queues.length > 0 && (
        <ul className="flex flex-col gap-1">
          {answer.queues.map((queue) => (
            <li key={queue.name} className="wrap-anywhere">
              {queue.name}
              {queue.model && (
                <span className="text-muted-foreground"> · {queue.model}</span>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
