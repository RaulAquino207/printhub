package mock

import (
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

// Demo returns a simulated print server for local development. The first two
// queues mirror the real printers (HP LaserJet Pro M1132 MFP, monochrome, and
// HP Color LaserJet CP1215, color) in name and capabilities, so development
// looks like production; they are still flagged as simulated and their model
// says so. An offline queue and one whose jobs always fail cover the other
// states. Jobs take a few seconds, so their progress can be followed.
//
// The queue names are stable: registered printers are linked to them.
func Demo() *Provider {
	bothOrientations := []printer.Orientation{printer.OrientationPortrait, printer.OrientationLandscape}

	provider := New(
		Printer{
			Queue:  printer.Queue{Name: "mock-mono", Description: "HP LaserJet Pro M1132 MFP", Model: "Simulated (mirrors the real M1132)"},
			Status: printer.StatusOnline,
			Capabilities: printer.Capabilities{
				ColorModes:   []printer.ColorMode{printer.ColorModeMonochrome},
				PaperSizes:   []printer.PaperSize{"A4", "Letter"},
				Orientations: bothOrientations,
				PageRanges:   true,
				MaxCopies:    99,
			},
		},
		Printer{
			Queue:  printer.Queue{Name: "mock-color", Description: "HP Color LaserJet CP1215", Model: "Simulated (mirrors the real CP1215)"},
			Status: printer.StatusOnline,
			Capabilities: printer.Capabilities{
				ColorModes:   []printer.ColorMode{printer.ColorModeColor, printer.ColorModeMonochrome},
				PaperSizes:   []printer.PaperSize{"A4", "Letter"},
				Orientations: bothOrientations,
				PageRanges:   true,
				MaxCopies:    99,
			},
		},
		Printer{
			Queue:  printer.Queue{Name: "mock-inkjet", Description: "Jato de tinta", Model: "Simulated inkjet"},
			Status: printer.StatusOffline,
			Capabilities: printer.Capabilities{
				ColorModes:   []printer.ColorMode{printer.ColorModeColor, printer.ColorModeMonochrome},
				PaperSizes:   []printer.PaperSize{"A4", "Letter", "Legal"},
				Orientations: bothOrientations,
				Duplex:       true,
				PageRanges:   true,
				MaxCopies:    50,
			},
		},
		Printer{
			Queue:    printer.Queue{Name: "mock-faulty", Description: "Laser com defeito", Model: "Simulated laser that always fails"},
			Status:   printer.StatusOnline,
			FailJobs: true,
			Capabilities: printer.Capabilities{
				ColorModes:   []printer.ColorMode{printer.ColorModeMonochrome},
				PaperSizes:   []printer.PaperSize{"A4"},
				Orientations: bothOrientations,
				PageRanges:   true,
				MaxCopies:    10,
			},
		},
	)
	provider.SetTiming(Timing{Queue: 2 * time.Second, Print: 5 * time.Second})

	return provider
}
