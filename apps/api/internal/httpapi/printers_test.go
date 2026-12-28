package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func serve(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestListPrinters(t *testing.T) {
	rec := serve(t, newTestEnv(t).signedIn, "/api/v1/printers")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var body printerListResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Printers) != 4 {
		t.Fatalf("got %d printers, want 4", len(body.Printers))
	}
	mono := body.Printers[1] // after "Lost"
	if mono.ID != "mono" || mono.Model != "M" || mono.QueueName == nil || *mono.QueueName != "q-mono" || !mono.Simulated || mono.Status != "online" || mono.Capabilities.MaxCopies != 5 {
		t.Errorf("mono = %+v", mono)
	}
}

func TestListPrintersEncodesEmptyListsAsArrays(t *testing.T) {
	rec := serve(t, newTestEnv(t).signedIn, "/api/v1/printers")

	// Decode generically to see the raw JSON types.
	var body struct {
		Printers []map[string]any `json:"printers"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// The queue of the first printer does not exist, so it reports no capabilities.
	caps := body.Printers[0]["capabilities"].(map[string]any)
	for _, field := range []string{"colorModes", "paperSizes", "orientations"} {
		if _, ok := caps[field].([]any); !ok {
			t.Errorf("%s = %#v, want an empty array", field, caps[field])
		}
	}
}

func TestListPrintersError(t *testing.T) {
	// The handler is called directly: with the request cancelled, the session
	// check in front of it would answer first.
	s := &server{logger: slog.New(slog.DiscardHandler), printers: newTestEnv(t).printers}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := httptest.NewRecorder()

	s.listPrinters(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/printers", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	assertErrorCode(t, rec, "internal_error")
}

func TestGetPrinter(t *testing.T) {
	router := newTestEnv(t).signedIn

	rec := serve(t, router, "/api/v1/printers/mono")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var p printerResponse
	if err := json.NewDecoder(rec.Body).Decode(&p); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if p.ID != "mono" {
		t.Errorf("id = %q, want mono", p.ID)
	}

	rec = serve(t, router, "/api/v1/printers/missing")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	assertErrorCode(t, rec, "printer_not_found")
}

func assertErrorCode(t *testing.T, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	var body errorResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	if body.Error.Code != want {
		t.Errorf("error code = %q, want %q", body.Error.Code, want)
	}
}
