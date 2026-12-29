// Package printer models the printers PrintHub can send jobs to and what each
// of them supports.
package printer

// ID identifies a printer inside PrintHub. It is independent of any provider
// identifier, so a printer keeps its ID if it moves to another queue.
type ID string

// Status is the availability of a printer. Only an online printer takes jobs.
type Status string

const (
	StatusOnline Status = "online"
	// StatusOffline means the queue exists but is paused or refuses jobs.
	StatusOffline Status = "offline"
	// StatusUnlinked means the printer is not linked to a queue.
	StatusUnlinked Status = "unlinked"
	// StatusQueueMissing means the server no longer has the linked queue.
	StatusQueueMissing Status = "queue_missing"
	// StatusServerUnreachable means the print server is not configured or did
	// not answer in time.
	StatusServerUnreachable Status = "server_unreachable"
)

// ColorMode is an output color mode a printer can produce.
type ColorMode string

const (
	ColorModeMonochrome ColorMode = "monochrome"
	ColorModeColor      ColorMode = "color"
)

// Orientation is a page orientation.
type Orientation string

const (
	OrientationPortrait  Orientation = "portrait"
	OrientationLandscape Orientation = "landscape"
)

// PaperSize is a media size name, such as "A4" or "Letter".
type PaperSize string

// Capabilities describes what a printer supports. Values come from the
// printing provider; business logic must never infer them from a model name.
type Capabilities struct {
	ColorModes   []ColorMode
	PaperSizes   []PaperSize
	Orientations []Orientation
	Duplex       bool
	PageRanges   bool
	MaxCopies    int
}

// Destination is where a printer's jobs go: a queue of a print server.
type Destination struct {
	Server string // URL, or "" while no server is configured
	Queue  string // or "" while the printer is not linked
}

// QueueKey returns the same text for the names of one queue. CUPS ignores case
// in ASCII letters only, as SQLite's NOCASE does, so "Área" and "área" are two
// queues.
func QueueKey(name string) string {
	key := []byte(name)
	for i, c := range key {
		if 'A' <= c && c <= 'Z' {
			key[i] = c + 'a' - 'A'
		}
	}
	return string(key)
}

// Config is how a printer is registered in PrintHub.
type Config struct {
	ID          ID
	Name        string
	Destination Destination
	// PhotoVersion identifies the current photo; "" means there is none.
	PhotoVersion string
}

// Printer is a registered printer together with its current state.
//
// Config is embedded: its fields are promoted, so p.Name works the same as
// p.Config.Name. This is composition, not inheritance.
type Printer struct {
	Config
	// Model and Capabilities are empty unless the queue answered.
	Model        string
	Capabilities Capabilities
	Status       Status
	// Simulated marks printers that are not real hardware, so they are never
	// presented as such.
	Simulated bool
}
