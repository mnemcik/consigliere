// Package jsonx reads JSON for cg as encoding/json does, but with errors that
// are fit for printing. An error of encoding/json can quote the file that was
// read, with Go 1.27 a map key as it is written there, line breaks included. So
// a file could make cg print a line of its own.
//
// All of cg reads JSON through this package; lint refuses the functions of
// encoding/json that read (.golangci.yml).
package jsonx

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/mnemcik/consigliere/internal/neutral"
)

// Unmarshal is json.Unmarshal with a clean error.
func Unmarshal(data []byte, v any) error {
	return clean(json.Unmarshal(data, v))
}

// Compact is json.Compact with a clean error.
func Compact(dst *bytes.Buffer, src []byte) error {
	return clean(json.Compact(dst, src))
}

// Decoder is a json.Decoder with clean errors. It has only the methods cg uses,
// and keeps the json.Decoder to itself, so its raw errors can't be reached.
type Decoder struct{ dec *json.Decoder }

// NewDecoder returns a Decoder that reads from r.
func NewDecoder(r io.Reader) Decoder { return Decoder{json.NewDecoder(r)} }

// Decode is json.Decoder.Decode with a clean error.
func (d Decoder) Decode(v any) error { return clean(d.dec.Decode(v)) }

// Token is json.Decoder.Token with a clean error.
func (d Decoder) Token() (json.Token, error) {
	t, err := d.dec.Token()
	return t, clean(err)
}

// More is json.Decoder.More.
func (d Decoder) More() bool { return d.dec.More() }

// UseNumber is json.Decoder.UseNumber.
func (d Decoder) UseNumber() { d.dec.UseNumber() }

// InputOffset is json.Decoder.InputOffset.
func (d Decoder) InputOffset() int64 { return d.dec.InputOffset() }

// cleanError is an error whose text neutral.String had to change.
type cleanError struct {
	text string
	err  error
}

func (e *cleanError) Error() string { return e.text }
func (e *cleanError) Unwrap() error { return e.err }

// clean returns err with its text on one line and without control or invisible
// characters. An error that is already clean comes back as it is: encoding/json
// adds the field's name only to an error of its own that an UnmarshalJSON
// method returns unwrapped.
func clean(err error) error {
	if err == nil {
		return nil
	}
	text := err.Error()
	if fit := neutral.String(text); fit != text {
		return &cleanError{fit, err}
	}
	return err
}
