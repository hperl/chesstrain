package repertoire

import (
	"bytes"
	"testing"
)

func TestEmbeddedRepertoires(t *testing.T) {
	for name, data := range map[string][]byte{"white": White(), "black": Black()} {
		if len(data) == 0 {
			t.Fatalf("%s: embedded repertoire is empty", name)
		}
		if !bytes.HasPrefix(data, []byte(`[Event "`)) {
			t.Fatalf("%s: embedded repertoire does not start with an Event header", name)
		}
	}
}
