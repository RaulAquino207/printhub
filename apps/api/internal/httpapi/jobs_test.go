package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/job"
	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

// form describes a multipart body; nil fields are omitted.
type form struct {
	printerID *string
	options   *string
	file      []byte
	filename  string
}

func ptr(s string) *string { return &s }

const validOptions = `{"copies":2,"colorMode":"monochrome","paperSize":"A4","orientation":"portrait","duplex":false,"pageRanges":"1-2"}`

var validPDF = []byte("%PDF-1.7\n% test document\n%%EOF\n")

func validForm() form {
	return form{printerID: ptr("mono"), options: ptr(validOptions), file: validPDF, filename: "Relatório final.pdf"}
}

// request builds the upload request for f.
func (f form) request(t *testing.T) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if f.printerID != nil {
		mw.WriteField("printerId", *f.printerID)
	}
	if f.options != nil {
		mw.WriteField("options", *f.options)
	}
	if f.file != nil {
		fw, err := mw.CreateFormFile("file", f.filename)
		if err != nil {
			t.Fatal(err)
		}
		fw.Write(f.file)
	}
	mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func (e *testEnv) post(t *testing.T, f form) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	e.signedIn.ServeHTTP(rec, f.request(t))
	return rec
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorBody {
	t.Helper()
	var body errorResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	return body.Error
}

func TestCreateJob(t *testing.T) {
	env := newTestEnv(t)

	rec := env.post(t, validForm())

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body: %s", rec.Code, rec.Body)
	}
	var resp jobResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Status != job.StatusQueued || resp.Printer.ID != "mono" || !resp.Printer.Simulated {
		t.Errorf("job = %+v", resp)
	}
	if resp.Document.Name != "Relatório final.pdf" || resp.Document.SizeBytes != int64(len(validPDF)) {
		t.Errorf("document = %+v", resp.Document)
	}
	if resp.Options.Copies != 2 || resp.Options.PageRanges != "1-2" {
		t.Errorf("options = %+v", resp.Options)
	}
	if got := rec.Header().Get("Location"); got != "/api/v1/jobs/"+resp.ID {
		t.Errorf("Location = %q", got)
	}

	// The file is stored under the job ID, not the client's filename.
	if files := env.storedFiles(t); !slices.Equal(files, []string{resp.ID + ".pdf"}) {
		t.Errorf("stored files = %v, want [%s.pdf]", files, resp.ID)
	}
	if jobs := env.savedJobs(t); len(jobs) != 1 || string(jobs[0].ID) != resp.ID {
		t.Errorf("saved jobs = %v, want only %s", jobs, resp.ID)
	}
	if resp.CreatedBy != testUsername {
		t.Errorf("createdBy = %q, want the signed-in user", resp.CreatedBy)
	}
	if env.notified != 1 {
		t.Errorf("worker notified %d times, want 1", env.notified)
	}

	// And it can be read back.
	get := httptest.NewRecorder()
	env.signedIn.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/v1/jobs/"+resp.ID, nil))
	if get.Code != http.StatusOK {
		t.Errorf("GET status = %d, want 200", get.Code)
	}
}

func TestCreateJobFileFirst(t *testing.T) {
	env := newTestEnv(t)

	// Parts in a different order: file before the other fields.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "a.pdf")
	fw.Write(validPDF)
	mw.WriteField("options", validOptions)
	mw.WriteField("printerId", "mono")
	mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	env.signedIn.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body: %s", rec.Code, rec.Body)
	}
}

func TestCreateJobValidation(t *testing.T) {
	tests := []struct {
		name   string
		modify func(*form)
		want   []fieldError
	}{
		{
			name:   "not a pdf",
			modify: func(f *form) { f.file = []byte("<html></html>") },
			want:   []fieldError{{"file", "not_pdf"}},
		},
		{
			name: "missing everything",
			modify: func(f *form) {
				f.file, f.printerID, f.options = nil, nil, nil
			},
			want: []fieldError{{"file", "required"}, {"printerId", "required"}, {"options", "required"}},
		},
		{
			name:   "unknown printer",
			modify: func(f *form) { f.printerID = ptr("nope") },
			want:   []fieldError{{"printerId", "not_found"}},
		},
		{
			name:   "offline printer",
			modify: func(f *form) { f.printerID = ptr("off") },
			want:   []fieldError{{"printerId", "unavailable"}},
		},
		{
			name:   "printer without a queue",
			modify: func(f *form) { f.printerID = ptr("unlinked") },
			want:   []fieldError{{"printerId", "unavailable"}},
		},
		{
			name:   "malformed options",
			modify: func(f *form) { f.options = ptr(`{"copies":`) },
			want:   []fieldError{{"options", "invalid_format"}},
		},
		{
			name:   "unknown option field",
			modify: func(f *form) { f.options = ptr(`{"copies":1,"staple":true}`) },
			want:   []fieldError{{"options", "invalid_format"}},
		},
		{
			name: "options not supported by the printer",
			modify: func(f *form) {
				f.options = ptr(`{"copies":9,"colorMode":"color","paperSize":"A4","orientation":"portrait"}`)
			},
			want: []fieldError{{"copies", "out_of_range"}, {"colorMode", "unsupported"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newTestEnv(t)
			f := validForm()
			tt.modify(&f)

			rec := env.post(t, f)

			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422; body: %s", rec.Code, rec.Body)
			}
			body := decodeError(t, rec)
			if body.Code != "validation_failed" || !slices.Equal(body.Fields, tt.want) {
				t.Errorf("error = %+v, want fields %v", body, tt.want)
			}
			if files := env.storedFiles(t); len(files) != 0 {
				t.Errorf("files left behind: %v", files)
			}
			if len(env.savedJobs(t)) != 0 {
				t.Errorf("a job was saved")
			}
		})
	}
}

func TestCreateJobTooLarge(t *testing.T) {
	env := newTestEnv(t)
	f := validForm()
	f.file = append([]byte("%PDF-"), bytes.Repeat([]byte("x"), testMaxBytes)...)

	rec := env.post(t, f)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413; body: %s", rec.Code, rec.Body)
	}
	if code := decodeError(t, rec).Code; code != "file_too_large" {
		t.Errorf("code = %q, want file_too_large", code)
	}
	if files := env.storedFiles(t); len(files) != 0 {
		t.Errorf("files left behind: %v", files)
	}
}

func TestCreateJobSaveFailureRemovesFile(t *testing.T) {
	env := newTestEnv(t)
	// The handler is called directly: with the database closed, the session
	// check in front of it would answer first.
	s := &server{logger: slog.New(slog.DiscardHandler), documents: env.docs, jobs: env.jobs}
	env.store.Close()
	rec := httptest.NewRecorder()

	s.createJob(rec, validForm().request(t))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if files := env.storedFiles(t); len(files) != 0 {
		t.Errorf("files left behind: %v", files)
	}
}

// The file may already be stored when reading the rest of the body fails.
func TestCreateJobReadFailureRemovesFile(t *testing.T) {
	const partHeader = "--x\r\nContent-Disposition: form-data; name="
	file := partHeader + "\"file\"; filename=\"a.pdf\"\r\n\r\n" + string(validPDF) + "\r\n"

	tests := []struct {
		name     string
		rest     string // the body after a valid file
		wantCode int
		wantErr  string
	}{
		{"second file", file + "--x--\r\n", http.StatusBadRequest, "invalid_request"},
		{"field too large", partHeader + "\"options\"\r\n\r\n" + strings.Repeat("x", maxFieldBytes+1) + "\r\n--x--\r\n", http.StatusBadRequest, "invalid_request"},
		{"malformed part", "--x\r\nnot a header\r\n\r\n--x--\r\n", http.StatusBadRequest, "invalid_request"},
		{"cut off", partHeader + "\"options\"\r\n\r\n{", http.StatusBadRequest, "invalid_request"},
		{"body too large", partHeader + "\"other\"\r\n\r\n" + strings.Repeat("x", testMaxBytes+multipartOverhead) + "\r\n--x--\r\n", http.StatusRequestEntityTooLarge, "file_too_large"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newTestEnv(t)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs", strings.NewReader(file+tt.rest))
			req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
			rec := httptest.NewRecorder()

			env.signedIn.ServeHTTP(rec, req)

			if rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d; body: %s", rec.Code, tt.wantCode, rec.Body)
			}
			if code := decodeError(t, rec).Code; code != tt.wantErr {
				t.Errorf("code = %q, want %q", code, tt.wantErr)
			}
			if files := env.storedFiles(t); len(files) != 0 {
				t.Errorf("files left behind: %v", files)
			}
			if len(env.savedJobs(t)) != 0 || env.notified != 0 {
				t.Error("a failed upload must not save a job or wake the worker")
			}
		})
	}
}

func TestCreateJobRejectsNonMultipart(t *testing.T) {
	env := newTestEnv(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs", strings.NewReader(`{"printerId":"mono"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	env.signedIn.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestGetJobNotFound(t *testing.T) {
	env := newTestEnv(t)
	rec := httptest.NewRecorder()

	env.signedIn.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/jobs/missing", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if code := decodeError(t, rec).Code; code != "job_not_found" {
		t.Errorf("code = %q, want job_not_found", code)
	}
}

func TestCleanFilename(t *testing.T) {
	tests := map[string]string{
		"relatório.pdf":          "relatório.pdf",
		`C:\Users\maria\doc.pdf`: "doc.pdf",
		"../../etc/passwd":       "passwd",
		"  spaced.pdf  ":         "spaced.pdf",
		"bad\x00name\n.pdf":      "badname.pdf",
		"":                       defaultFilename,
		"/":                      defaultFilename,
		strings.Repeat("é", 300): strings.Repeat("é", maxFilenameRunes),
	}
	for in, want := range tests {
		if got := cleanFilename(in); got != want {
			t.Errorf("cleanFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCancelJob(t *testing.T) {
	now := time.Now()
	queued := job.New("queued", job.PrinterSnapshot{ID: "mono"}, job.Document{}, printer.Options{}, now)
	submitted := job.New("submitted", job.PrinterSnapshot{ID: "mono"}, job.Document{}, printer.Options{}, now)
	completed := job.New("completed", job.PrinterSnapshot{ID: "mono"}, job.Document{}, printer.Options{}, now)
	if err := errors.Join(
		submitted.StartProcessing(now), submitted.MarkSubmitted("mock-1", now),
		completed.StartProcessing(now), completed.MarkSubmitted("mock-2", now), completed.Complete(now),
	); err != nil {
		t.Fatal(err)
	}

	env := newTestEnv(t)
	env.provider.cancelErr = errors.New("cups unreachable")
	for _, j := range []*job.Job{queued, submitted, completed} {
		env.saveJob(t, j)
	}

	tests := []struct {
		name     string
		id       string
		wantCode int
		wantErr  string
	}{
		{name: "cancelled", id: "queued", wantCode: http.StatusOK},
		{name: "not found", id: "missing", wantCode: http.StatusNotFound, wantErr: "job_not_found"},
		{name: "too late", id: "completed", wantCode: http.StatusConflict, wantErr: "job_not_cancellable"},
		{name: "provider error", id: "submitted", wantCode: http.StatusInternalServerError, wantErr: "internal_error"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()

			env.signedIn.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/jobs/"+tt.id+"/cancel", nil))

			if rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d; body: %s", rec.Code, tt.wantCode, rec.Body)
			}
			if tt.wantErr != "" {
				if code := decodeError(t, rec).Code; code != tt.wantErr {
					t.Errorf("code = %q, want %q", code, tt.wantErr)
				}
				return
			}
			var resp jobResponse
			if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil || resp.Status != job.StatusCancelled {
				t.Errorf("response = %+v, %v; want a cancelled job", resp, err)
			}
		})
	}
}

func TestListJobs(t *testing.T) {
	env := newTestEnv(t)

	get := func(query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		env.signedIn.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/jobs"+query, nil))
		return rec
	}
	list := func(query string) []jobResponse {
		t.Helper()
		rec := get(query)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d; body: %s", query, rec.Code, rec.Body)
		}
		var body jobListResponse
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return body.Jobs
	}

	// An empty result is an empty array, not null.
	if got := strings.TrimSpace(get("").Body.String()); got != `{"jobs":[]}` {
		t.Errorf("empty list body = %s", got)
	}

	env.saveJob(t, job.New("q", job.PrinterSnapshot{ID: "mono"}, job.Document{}, printer.Options{}, time.Now()))
	for i := range defaultListLimit {
		cancelled := job.New(job.ID(fmt.Sprintf("c%d", i)), job.PrinterSnapshot{ID: "mono"}, job.Document{}, printer.Options{}, time.Now())
		cancelled.Cancel(time.Now())
		env.saveJob(t, cancelled)
	}

	if jobs := list("?status=queued,printing"); len(jobs) != 1 || jobs[0].ID != "q" {
		t.Errorf("jobs = %+v, want only q", jobs)
	}
	if got := len(list("")); got != defaultListLimit {
		t.Errorf("got %d of %d jobs, want the default limit %d", got, defaultListLimit+1, defaultListLimit)
	}
	if got := len(list("?limit=5")); got != 5 {
		t.Errorf("limit=5 returned %d jobs", got)
	}

	for _, bad := range []string{"?status=nope", "?limit=0", "?limit=1000", "?limit=x"} {
		if rec := get(bad); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: status = %d, want 422", bad, rec.Code)
		}
	}
}
