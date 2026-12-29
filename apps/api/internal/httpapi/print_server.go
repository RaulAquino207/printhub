package httpapi

import (
	"errors"
	"net/http"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

type printServerRequest struct {
	URL string `json:"url"`
}

type printServerResponse struct {
	URL       string `json:"url"` // "" while not configured
	Simulated bool   `json:"simulated"`
}

// queuesResponse says what a print server answered: nothing usable, or its
// queues, which may be none.
type queuesResponse struct {
	Reachable bool            `json:"reachable"`
	Simulated bool            `json:"simulated"`
	Queues    []queueResponse `json:"queues"`
}

type queueResponse struct {
	Name              string  `json:"name"`
	Description       string  `json:"description"`
	Model             string  `json:"model"`
	LinkedPrinterID   *string `json:"linkedPrinterId"`
	LinkedPrinterName *string `json:"linkedPrinterName"`
}

func (s *server) getPrintServer(w http.ResponseWriter, r *http.Request) {
	server, err := s.printers.Server(r.Context())
	if err != nil {
		s.writePrinterError(w, "get the print server", err)
		return
	}
	writeJSON(w, http.StatusOK, printServerResponse(server))
}

func (s *server) setPrintServer(w http.ResponseWriter, r *http.Request) {
	url, ok := decodePrintServer(w, r)
	if !ok {
		return
	}
	server, err := s.printers.SetServer(r.Context(), url)
	if err != nil {
		s.writePrinterError(w, "save the print server", err)
		return
	}
	s.logger.Info("print server saved", "url", server.URL)
	writeJSON(w, http.StatusOK, printServerResponse(server))
}

// testPrintServer tries an address without saving it.
func (s *server) testPrintServer(w http.ResponseWriter, r *http.Request) {
	url, ok := decodePrintServer(w, r)
	if !ok {
		return
	}
	queues, err := s.printers.TestServer(r.Context(), url)
	s.writeQueues(w, queues, err)
}

// listQueues lists the queues of the saved server.
func (s *server) listQueues(w http.ResponseWriter, r *http.Request) {
	queues, err := s.printers.Queues(r.Context())
	s.writeQueues(w, queues, err)
}

func decodePrintServer(w http.ResponseWriter, r *http.Request) (url string, ok bool) {
	var req printServerRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "expected a JSON body with url")
		return "", false
	}
	return req.URL, true
}

func (s *server) writeQueues(w http.ResponseWriter, queues []printer.ServerQueue, err error) {
	resp := queuesResponse{Simulated: s.printers.Simulated(), Queues: make([]queueResponse, len(queues))}
	switch {
	case errors.Is(err, printer.ErrServerUnreachable):
		// The page only says that it did not answer; the log says why.
		s.logger.Warn("print server did not answer", "error", err)
	case err != nil:
		s.writePrinterError(w, "list the queues", err)
		return
	default:
		resp.Reachable = true
	}
	for i, q := range queues {
		resp.Queues[i] = queueResponse{Name: q.Name, Description: q.Description, Model: q.Model}
		if q.LinkedTo != nil {
			resp.Queues[i].LinkedPrinterID = nullable(string(q.LinkedTo.ID))
			resp.Queues[i].LinkedPrinterName = &q.LinkedTo.Name
		}
	}
	writeJSON(w, http.StatusOK, resp)
}
