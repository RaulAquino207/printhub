package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/job"
	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
	"github.com/RaulAquino207/printhub/apps/api/internal/printing/mock"
)

// send makes a signed-in request and returns the response body as text.
func (e *testEnv) send(method, path, body string) (int, string) {
	rec := httptest.NewRecorder()
	e.signedIn.ServeHTTP(rec, httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body)))
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

// want checks a response; body is a part of the JSON.
func (e *testEnv) want(t *testing.T, method, path, body string, status int, part string) {
	t.Helper()
	gotStatus, got := e.send(method, path, body)
	if gotStatus != status || !strings.Contains(got, part) {
		t.Errorf("%s %s %s\n got %d %s\nwant %d %s", method, path, body, gotStatus, got, status, part)
	}
}

const (
	invalidRequest = `"code":"invalid_request"`
	activeJobs     = `"code":"active_jobs_exist"`
	notFound       = `"code":"printer_not_found"`
	queueLinked    = `"code":"queue_already_linked"`
)

func (e *testEnv) queueJob(t *testing.T, id job.ID, printerID printer.ID) {
	t.Helper()
	e.saveJob(t, job.New(id, job.PrinterSnapshot{ID: printerID}, job.Document{Name: "a.pdf"}, printer.Options{Copies: 1}, time.Now()))
}

func TestPrintServer(t *testing.T) {
	e := newTestEnv(t)

	e.want(t, "GET", "/print-server", "", 200, `{"url":"http://pi:631","simulated":true}`)
	e.want(t, "PUT", "/print-server", `{"url":"http://Other:631/"}`, 200, `{"url":"http://other:631","simulated":true}`)
	e.want(t, "GET", "/print-server", "", 200, `{"url":"http://other:631","simulated":true}`)
	for body, reason := range map[string]string{`{"url":"pi"}`: "invalid_format", `{"url":""}`: "required", `{}`: "required"} {
		part := `"code":"validation_failed","message":"the request has invalid fields","fields":[{"field":"url","reason":"` + reason + `"}]`
		e.want(t, "PUT", "/print-server", body, 422, part)
		e.want(t, "POST", "/print-server/test", body, 422, part)
	}
	for _, body := range []string{"", "nope", `{"url":1}`} {
		e.want(t, "PUT", "/print-server", body, 400, invalidRequest)
		e.want(t, "POST", "/print-server/test", body, 400, invalidRequest)
	}

	e.queueJob(t, "j1", "mono")
	e.want(t, "PUT", "/print-server", `{"url":"http://pi:631"}`, 409, activeJobs)
	e.want(t, "PUT", "/print-server", `{"url":"http://other:631"}`, 200, `"url":"http://other:631"`)
}

func TestQueues(t *testing.T) {
	e := newTestEnv(t)
	const queues = `{"reachable":true,"simulated":true,"queues":[` +
		`{"name":"q-mono","description":"Office","model":"M","linkedPrinterId":"mono","linkedPrinterName":"Mono"},` +
		`{"name":"q-off","description":"","model":"","linkedPrinterId":null,"linkedPrinterName":null}]}`
	const empty = `{"reachable":true,"simulated":true,"queues":[]}`
	const unreachable = `{"reachable":false,"simulated":true,"queues":[]}`

	e.want(t, "PUT", "/printers/off", `{"name":"Off","queueName":null}`, 200, `"queueName":null`)
	e.want(t, "GET", "/print-server/queues", "", 200, queues)
	e.want(t, "POST", "/print-server/test", `{"url":"http://other"}`, 200, queues)
	e.want(t, "GET", "/print-server", "", 200, testServer) // the test saved nothing

	e.provider.Provider = mock.New()
	e.want(t, "GET", "/print-server/queues", "", 200, empty)
	e.want(t, "POST", "/print-server/test", `{"url":"http://other"}`, 200, empty)

	e.provider.queuesErr = context.DeadlineExceeded
	e.want(t, "GET", "/print-server/queues", "", 200, unreachable)
	e.want(t, "POST", "/print-server/test", `{"url":"http://other"}`, 200, unreachable)
}

func TestPrinterStatuses(t *testing.T) {
	e := newTestEnv(t)
	_, body := e.send("GET", "/printers", "")
	for _, part := range []string{
		`"name":"Unlinked","model":"","queueName":null,"status":"unlinked"`,
		`"name":"Lost","model":"","queueName":"q-lost","status":"queue_missing"`,
		`"name":"Mono","model":"M","queueName":"q-mono","status":"online"`,
		`"name":"Off","model":"","queueName":"q-off","status":"offline"`,
	} {
		if !strings.Contains(body, part) {
			t.Errorf("printers = %s\nwant %s", body, part)
		}
	}
}

func TestCreatePrinter(t *testing.T) {
	e := newTestEnv(t)
	rec := httptest.NewRecorder()
	e.signedIn.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/printers", strings.NewReader(`{"name":" New ","queueName":"q-new"}`)))

	var created printerResponse
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated || created.Name != "New" || created.Status != "queue_missing" ||
		rec.Header().Get("Location") != "/api/v1/printers/"+created.ID {
		t.Errorf("created %d %+v at %q", rec.Code, created, rec.Header().Get("Location"))
	}
	e.want(t, "GET", "/printers/"+created.ID, "", 200, `"name":"New"`)

	for _, body := range []string{`{"name":"X"}`, `{"name":"X","queueName":null}`} {
		e.want(t, "POST", "/printers", body, 201, `"name":"X","model":"","queueName":null,"status":"unlinked"`)
	}
	e.want(t, "POST", "/printers", `{"name":"X","queueName":"q-new"}`, 409, queueLinked)
	e.want(t, "POST", "/printers", `{"name":" ","queueName":"a b"}`, 422,
		`"fields":[{"field":"name","reason":"required"},{"field":"queueName","reason":"invalid_format"}]`)
	for _, body := range []string{"", "[]", `{"name":1}`, `{"name":"` + strings.Repeat("x", maxBodyBytes) + `"}`} {
		e.want(t, "POST", "/printers", body, 400, invalidRequest)
	}
}

func TestUpdatePrinter(t *testing.T) {
	e := newTestEnv(t)
	e.want(t, "PUT", "/printers/off", `{"name":"Color","queueName":"q-new"}`, 200, `"name":"Color","model":"","queueName":"q-new"`)
	e.want(t, "PUT", "/printers/off", `{"name":"Color","queueName":"q-mono"}`, 409, queueLinked)
	e.want(t, "PUT", "/printers/off", `{"name":""}`, 422, `"field":"name","reason":"required"`)
	e.want(t, "PUT", "/printers/off", `nope`, 400, invalidRequest)
	e.want(t, "PUT", "/printers/nope", `{"name":"X"}`, 404, notFound)

	e.queueJob(t, "j1", "mono")
	e.want(t, "PUT", "/printers/mono", `{"name":"Mono","queueName":null}`, 409, activeJobs)
	e.want(t, "PUT", "/printers/mono", `{"name":"Renamed","queueName":"q-mono"}`, 200, `"name":"Renamed"`)
}

func TestDeletePrinter(t *testing.T) {
	e := newTestEnv(t)
	e.queueJob(t, "j1", "mono")
	e.want(t, "DELETE", "/printers/mono", "", 409, activeJobs)
	e.want(t, "POST", "/jobs/j1/cancel", "", 200, `"status":"cancelled"`)
	e.want(t, "DELETE", "/printers/mono", "", 204, "")
	e.want(t, "DELETE", "/printers/mono", "", 404, notFound)
	e.want(t, "GET", "/printers/mono", "", 404, notFound)
	e.want(t, "GET", "/jobs/j1", "", 200, `"id":"j1"`)
}

func TestPrinterRoutesNeedASessionAndCSRF(t *testing.T) {
	e := newTestEnv(t)
	for _, route := range []string{
		"GET /print-server", "PUT /print-server", "POST /print-server/test", "GET /print-server/queues",
		"GET /printers", "POST /printers", "GET /printers/mono", "PUT /printers/mono", "DELETE /printers/mono",
		"GET /printers/mono/photo", "PUT /printers/mono/photo", "DELETE /printers/mono/photo",
	} {
		method, path, _ := strings.Cut(route, " ")
		request := func(opts ...reqOpt) int {
			r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader("{}"))
			for _, opt := range opts {
				opt(r)
			}
			rec := httptest.NewRecorder()
			e.router.ServeHTTP(rec, r)
			return rec.Code
		}
		if got := request(withCSRF); got != 401 {
			t.Errorf("%s without a session: %d, want 401", route, got)
		}
		if got := request(withCookie(e.token)); method != "GET" && got != 403 {
			t.Errorf("%s without the CSRF header: %d, want 403", route, got)
		}
	}
}
