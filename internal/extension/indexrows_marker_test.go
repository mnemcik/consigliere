package extension

import (
	"strings"
	"testing"
)

// A ledger marker with a line break can't start a line in checkBlock's errors.
func TestCheckBlockNeutralisesMarker(t *testing.T) {
	start, end := indexMarkers("ext:demo:index\nFORGED")
	for _, content := range []string{start + "\n", start + "\n" + end + "\n" + start + "\n" + end + "\n"} {
		err := checkBlock(content, start, end)
		if err == nil {
			t.Fatalf("no error for %q", content)
		}
		if strings.Contains(err.Error(), "\n") || !strings.Contains(err.Error(), "ext:demo:index?FORGED") {
			t.Errorf("error %q", err)
		}
	}
}
