package printer

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxNameRunes = 100
	// maxQueueBytes is the longest queue name CUPS accepts.
	maxQueueBytes = 127
)

// ValidationError lists every invalid field of a printer or print server.
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("invalid fields: %v", e.Fields)
}

// validate checks a printer's fields and returns its name without surrounding
// spaces, or a *ValidationError. Whether the server has the queue is not
// checked: the server may be off.
func validate(name, queue string) (string, error) {
	var fields []FieldError
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		fields = append(fields, FieldError{"name", ReasonRequired})
	case utf8.RuneCountInString(name) > maxNameRunes:
		fields = append(fields, FieldError{"name", ReasonTooLong})
	case strings.ContainsFunc(name, unicode.IsControl):
		fields = append(fields, FieldError{"name", ReasonInvalidFormat})
	}
	// The characters CUPS refuses in a queue name.
	if len(queue) > maxQueueBytes || strings.ContainsFunc(queue, isSpaceOrControl) || strings.ContainsAny(queue, "/#") {
		fields = append(fields, FieldError{"queueName", ReasonInvalidFormat})
	}
	if len(fields) > 0 {
		return "", &ValidationError{Fields: fields}
	}
	return name, nil
}

// parseServerURL accepts only http(s)://host[:port], with or without a final
// slash, and returns it in one form, so that equal addresses are equal strings.
func parseServerURL(raw string) (string, error) {
	if raw == "" {
		return "", &ValidationError{Fields: []FieldError{{"url", ReasonRequired}}}
	}
	invalid := &ValidationError{Fields: []FieldError{{"url", ReasonInvalidFormat}}}

	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", invalid
	}
	// Anything else in the address (credentials, path, query, fragment) makes
	// it different from its scheme and host alone.
	address := u.Scheme + "://" + u.Host
	if !strings.EqualFold(strings.TrimSuffix(raw, "/"), address) || strings.ContainsFunc(raw, isSpaceOrControl) {
		return "", invalid
	}
	if strings.HasSuffix(u.Host, ":") || !validPort(u.Port()) {
		return "", invalid
	}
	return strings.ToLower(address), nil
}

func validPort(port string) bool {
	if port == "" {
		return true
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1 && n <= 65535
}

func isSpaceOrControl(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }
