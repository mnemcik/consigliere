package session

import (
	"bytes"
	"testing"
)

func TestOutputWriter(t *testing.T) {
	for _, tc := range []struct {
		name   string
		writes []string
		want   string
	}{
		{"plain text unchanged", []string{"héllo wörld 日本\n"}, "héllo wörld 日本\n"},
		{"line breaks and tabs kept", []string{"a\tb\nc\r\nd"}, "a\tb\nc\r\nd"},
		{"escape sequence", []string{"x\x1b[2Jy"}, "x?[2Jy"},
		{"bell, DEL, C1", []string{"a\x07b\x7fc\u0085d"}, "a?b?c?d"},
		{"invisible and bidi", []string{"n\u202ea\u200bm\ufeffe"}, "n?a?m?e"},
		{"invalid byte (8-bit CSI)", []string{"a\x9bb"}, "a?b"},
		{"lone carriage return", []string{"ok\rforged"}, "ok?forged"},
		{"character split across writes", []string{"a\xe2\x80", "\xaeb", "\xe6\x97", "\xa5"}, "a?b日"},
		{"CRLF split across writes", []string{"a\r", "\nb"}, "a\r\nb"},
		{"CR then text across writes", []string{"a\r", "b"}, "a?b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			o := NewOutputWriter(&b)
			for _, w := range tc.writes {
				n, err := o.Write([]byte(w))
				if err != nil || n != len(w) {
					t.Fatalf("Write(%q) = %d, %v", w, n, err)
				}
			}
			if err := o.Flush(); err != nil {
				t.Fatal(err)
			}
			if got := b.String(); got != tc.want {
				t.Errorf("wrote %q, want %q", got, tc.want)
			}
		})
	}
}

// Flush writes a character the last write left incomplete as "?", one per
// byte, and a final "\r" as "?".
func TestOutputWriterFlush(t *testing.T) {
	var b bytes.Buffer
	o := NewOutputWriter(&b)
	_, _ = o.Write([]byte("a\xe2\x80"))
	if b.String() != "a" {
		t.Fatalf("before Flush: %q", b.String())
	}
	_ = o.Flush()
	_, _ = o.Write([]byte("b\r"))
	_ = o.Flush()
	if got := b.String(); got != "a??b?" {
		t.Errorf("wrote %q, want %q", got, "a??b?")
	}
}

// RawWriter reaches the writer under an OutputWriter, and returns any other
// writer as it is.
func TestRawWriter(t *testing.T) {
	var b bytes.Buffer
	if RawWriter(NewOutputWriter(&b)) != &b || RawWriter(&b) != &b {
		t.Error("RawWriter didn't return the underlying writer")
	}
}

func TestNeutraliseLines(t *testing.T) {
	for in, want := range map[string]string{
		"a\tb\x1b\r\nc\r\n": "a\tb?\nc\n",
		"git:\n\tfile.go\n": "git:\n\tfile.go\n",
		"end\r":             "end?",
		"a\rb\r\r\nc\u202e": "a?b?\nc?",
	} {
		if got := NeutraliseLines(in); got != want {
			t.Errorf("NeutraliseLines(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCommandArg(t *testing.T) {
	for in, want := range map[string]bool{"ext": true, "-x": false, "a\x1bb": false, "a-b": true} {
		if got := CommandArg(in); got != want {
			t.Errorf("CommandArg(%q) = %v, want %v", in, got, want)
		}
	}
}
