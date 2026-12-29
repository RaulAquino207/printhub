# Structs, interfaces and composition in Go

How PrintHub models printers and plugs in a simulated provider without classes, inheritance or a DI container.

## 1. The problem

The API must list the registered printers, whose live state (status, capabilities) comes from a printing provider. That provider is either simulated or a CUPS server. The code that lists printers must not care which one it talks to, and tests must be able to substitute a fake.

## 2. The theory

- **Structs** group fields. There are no classes and no constructors in the language; a `NewX` function returning a struct (or a pointer to one) is a convention.
- **Methods** are functions with a **receiver**: `func (r *Registry) List(...)`.
  - **Pointer receiver** (`*Registry`): the method sees the original value and can modify it; no copy is made. Use it for types that hold state or resources, or are large.
  - **Value receiver** (`fakeProvider`): the method works on a copy. Fine for small, immutable values.
  - Be consistent per type.
- **Named types** (`type ID string`, `type Status string`) give meaning and type safety to primitive values: a `printer.ID` cannot be passed where a `printer.Status` is expected by accident.
- **Interfaces** list method signatures. A type satisfies an interface **implicitly**, just by having the methods — there is no `implements` keyword. This is why idiomatic Go defines interfaces **where they are consumed**, keeps them small, and lets implementations live elsewhere without importing the interface.
- **Embedding** a struct inside another promotes its fields and methods: with `Printer{Config: cfg}`, `p.Name` reads `p.Config.Name`. This is composition, not inheritance: a `Printer` is not a `Config`, and cannot be passed where a `Config` is expected.
- **Sentinel errors** (`var ErrNotFound = errors.New(...)`) are package-level values callers can test with `errors.Is`.

## 3. The chosen solution

```text
internal/printer          domain types + Registry + the Provider interface it consumes
internal/printing/mock    a simulated provider (does not import any interface)
internal/httpapi          HTTP handlers; they use *printer.Registry directly
cmd/printhub-api          wires store.Open + mock.Demo() → printer.NewRegistry → httpapi.NewRouter
```

- `printer.Provider` has only what the registry needs: the queues of a server, the state of one queue, and whether they are simulated. Submitting and cancelling are in `worker.Provider`, next to the code that uses them.
- An interface needs a reason, such as two implementations (CUPS and simulated) or an import that is not allowed. The handlers have neither: they receive the concrete types, and their tests use the real ones on a temporary database (`internal/httpapi/env_test.go`).
- Handlers are methods on a `server` struct holding their dependencies, built from an explicit `Dependencies` struct passed by `main`.
- The JSON contract uses dedicated response structs, separate from the domain, so renaming a domain field cannot silently change the API.

## 4. Example from our project

The interface lives with its consumer:

```go
// internal/printer/registry.go
type Provider interface {
	Queues(ctx context.Context, server string) ([]Queue, error)
	Inspect(ctx context.Context, d Destination) (QueueState, error)
	Simulated() bool
}
```

The mock satisfies it without mentioning it; a test line turns that into a compile-time guarantee:

```go
// internal/printing/mock/mock_test.go
var _ printer.Provider = (*Provider)(nil)
```

Embedding:

```go
type Printer struct {
	Config    // embedded: p.ID, p.Name and p.Destination are promoted
	Model     string
	Simulated bool
	Status    Status
	Capabilities Capabilities
}
```

Graceful degradation instead of failing everything:

```go
state, err := r.provider.Inspect(ctx, cfg.Destination)
switch {
case errors.Is(err, printing.ErrQueueNotFound):
	p.Status = StatusQueueMissing
case err != nil:
	p.Status = StatusServerUnreachable // still listed, without capabilities
default:
	p.Status, p.Model, p.Capabilities = state.Status, state.Model, state.Capabilities
}
```

`main` wires everything explicitly — this is the whole "DI container":

```go
provider := newProvider(cfg) // mock.Demo() or cups.New(...)
printers := printer.NewRegistry(db, provider)
handler := httpapi.NewRouter(httpapi.Dependencies{Logger: logger, CORSOrigins: cfg.corsOrigins, Printers: printers})
```

## 5. Alternatives and trade-offs

| NestJS habit | Go approach here | Why |
|---|---|---|
| `@Injectable()` services resolved by a container | Constructors + explicit wiring in `main` | Dependencies are visible in one place; no reflection or decorators |
| Interface declared next to the implementation (`implements`) | Interface declared by the consumer, satisfied implicitly | Consumers ask only for what they use; implementations stay decoupled |
| Class inheritance (`extends`) | Struct embedding | Reuse of fields without an "is-a" relationship |
| DTO classes with validation decorators | Plain response structs with `json` tags | Explicit mapping; validation is plain code (`job.ValidateRequest`) |
| Mocking libraries (`jest.fn()`) | Hand-written fakes | Any type with the right methods is a valid test double |

Trade-off: the response structs duplicate some domain fields. That small duplication buys a stable API contract.

## 6. How to validate

```bash
moon run api:test                            # registry, mock and handler tests
moon run api:dev
curl -si localhost:8080/api/v1/printers      # 401 unauthenticated; in the web app, signed in, the list
```
