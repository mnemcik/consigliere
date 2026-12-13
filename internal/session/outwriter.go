package session

import (
	"io"
	"unicode/utf8"
)

// OutputWriter is the writer cg's stdout and stderr go through. It replaces
// each control character (C0, DEL, C1), each invisible or formatting character
// Neutralise replaces and each byte that isn't valid UTF-8 with "?", one "?"
// per character or byte, as Neutralise does, but keeps line breaks ("\n", and
// "\r" right before one) and tabs. So no value cg prints can move the cursor,
// change colours, hide text or make a name read differently, wherever it
// comes from (a path inside an OS error, git's or gh's output); a line break
// inside a value still starts a line, so the places where a forged line
// matters neutralise the value itself.
//
// Output that must stay byte for byte (JSON, the status line with its
// colours) is written to Unwrap's writer instead.
//
// A character split across two writes is held back until the rest arrives;
// Flush writes what is held. Not safe for concurrent use.
type OutputWriter struct {
	w       io.Writer
	pending []byte
}

// NewOutputWriter returns an OutputWriter that writes to w.
func NewOutputWriter(w io.Writer) *OutputWriter { return &OutputWriter{w: w} }

// Unwrap returns the writer o writes to, for output that must not be changed.
func (o *OutputWriter) Unwrap() io.Writer { return o.w }

// Write writes p filtered. It reports len(p) on success: every byte of p is
// either written (as itself or as "?") or held back for the next write.
func (o *OutputWriter) Write(p []byte) (int, error) {
	buf := make([]byte, 0, len(o.pending)+len(p))
	buf = append(append(buf, o.pending...), p...)
	o.pending = nil
	out := make([]byte, 0, len(buf))
	for i := 0; i < len(buf); {
		switch b := buf[i]; b {
		case '\n', '\t':
			out = append(out, b)
			i++
			continue
		case '\r':
			if i+1 == len(buf) {
				o.pending = []byte{'\r'} // a "\n" may follow in the next write
				i++
				continue
			}
			if buf[i+1] == '\n' {
				out = append(out, b)
			} else {
				out = append(out, '?')
			}
			i++
			continue
		}
		if !utf8.FullRune(buf[i:]) {
			o.pending = append([]byte(nil), buf[i:]...)
			break
		}
		r, size := utf8.DecodeRune(buf[i:])
		if (r == utf8.RuneError && size == 1) || neutralised(r) {
			out = append(out, '?')
		} else {
			out = append(out, buf[i:i+size]...)
		}
		i += size
	}
	if _, err := o.w.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Flush writes what Write held back (an incomplete character, a final "\r"),
// each byte as "?".
func (o *OutputWriter) Flush() error {
	if len(o.pending) == 0 {
		return nil
	}
	out := make([]byte, len(o.pending))
	for i := range out {
		out[i] = '?'
	}
	o.pending = nil
	_, err := o.w.Write(out)
	return err
}

// RawWriter returns the writer under w when w is an OutputWriter, else w:
// for output that must stay byte for byte.
func RawWriter(w io.Writer) io.Writer {
	if o, ok := w.(*OutputWriter); ok {
		return o.Unwrap()
	}
	return w
}
