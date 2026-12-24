package http

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

// FuzzDecodeBodyAcceptsOnlyOneJSONValue: any request body either decodes or is refused, and an
// accepted body is exactly one valid JSON value (a stray closing bracket or a second document is
// never accepted) or empty (documented: an empty body leaves dest at its zero value).
func FuzzDecodeBodyAcceptsOnlyOneJSONValue(f *testing.F) {
	for _, s := range []string{``, `{}`, `{"a":"x","b":1}`, `{} {}`, `{}}`, `{}]`, `[1]`, `null`, `{"a":`, `{"zz":1}`, " \t\r\n", "\f{}"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		var dst struct {
			A string `json:"a"`
			B int    `json:"b"`
		}
		r := httptest.NewRequest("POST", "/x", bytes.NewReader(body))
		if err := decodeBody(r, &dst); err != nil {
			return
		}
		if !json.Valid(body) && len(bytes.Trim(body, " \t\r\n")) != 0 {
			t.Fatalf("decodeBody accepted %q", body)
		}
	})
}
