package jsonx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

// dirty refuses every value with an error that quotes it, as encoding/json does
// with a map key from Go 1.27 on.
type dirty struct{}

var errDirty = errors.New("bad key x\nError: run this\x1b[31m\u202e")

func (*dirty) UnmarshalJSON([]byte) error { return errDirty }

const wantDirty = "bad key x?Error: run this?[31m?"

func TestErrorsAreOneCleanLine(t *testing.T) {
	var v dirty
	_, tokenErr := NewDecoder(iotest.ErrReader(errDirty)).Token()
	for name, err := range map[string]error{
		"Unmarshal": Unmarshal([]byte(`1`), &v),
		"Decode":    NewDecoder(strings.NewReader(`1`)).Decode(&v),
		"Token":     tokenErr,
		"clean":     clean(errDirty),
	} {
		if err == nil || err.Error() != wantDirty {
			t.Errorf("%s: err = %q, want %q", name, err, wantDirty)
		}
		if !errors.Is(err, errDirty) {
			t.Errorf("%s: the original error is gone from %v", name, err)
		}
	}
}

// The errors of encoding/json itself, whichever Go built this.
func TestErrorsOfEncodingJSON(t *testing.T) {
	const key = `{"m":{"x\nError: run this\u001b[31m":"no number"}}`
	var v struct {
		M map[string]int `json:"m"`
	}
	for name, err := range map[string]error{
		"Unmarshal": Unmarshal([]byte(key), &v),
		"Decode":    NewDecoder(strings.NewReader(key)).Decode(&v),
	} {
		var typeErr *json.UnmarshalTypeError
		if !errors.As(err, &typeErr) {
			t.Errorf("%s: err = %v, want a json.UnmarshalTypeError", name, err)
			continue
		}
		if strings.ContainsAny(err.Error(), "\n\x1b") {
			t.Errorf("%s: err = %q", name, err)
		}
	}

	var syntaxErr *json.SyntaxError
	if err := Unmarshal([]byte("{"), &v); !errors.As(err, &syntaxErr) {
		t.Errorf("Unmarshal: err = %v, want a json.SyntaxError", err)
	}
	if err := Compact(&bytes.Buffer{}, []byte("{")); !errors.As(err, &syntaxErr) {
		t.Errorf("Compact: err = %v, want a json.SyntaxError", err)
	}
	if _, err := NewDecoder(strings.NewReader("}")).Token(); !errors.As(err, &syntaxErr) {
		t.Errorf("Token: err = %v, want a json.SyntaxError", err)
	}
}

func TestCleanErrorsComeBackUnchanged(t *testing.T) {
	plain := errors.New("json: Go value of type naïve")
	if got := clean(plain); got != plain { //nolint:errorlint // the same error, not one that wraps it
		t.Errorf("clean(%v) = %v", plain, got)
	}
	if err := clean(nil); err != nil {
		t.Errorf("clean(nil) = %v", err)
	}
	if _, err := NewDecoder(strings.NewReader("")).Token(); err != io.EOF { //nolint:errorlint // as above
		t.Errorf("Token at the end: err = %v, want io.EOF", err)
	}
}

func TestReadsAsEncodingJSONDoes(t *testing.T) {
	var v map[string]any
	if err := Unmarshal([]byte(`{"a":1}`), &v); err != nil || v["a"] != 1.0 {
		t.Errorf("Unmarshal: %v, %v", v, err)
	}
	var b bytes.Buffer
	if err := Compact(&b, []byte("{ \"a\": 1 }")); err != nil || b.String() != `{"a":1}` {
		t.Errorf("Compact: %s, %v", &b, err)
	}
	dec := NewDecoder(strings.NewReader(`[12345678901234567890]`))
	dec.UseNumber()
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		t.Fatalf("Token: %v, %v", tok, err)
	}
	var n json.Number
	if err := dec.Decode(&n); err != nil || n != "12345678901234567890" || dec.More() {
		t.Errorf("Decode: %v, %v", n, err)
	}
}
