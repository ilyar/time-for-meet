package wire

import (
	"strings"
	"testing"
)

func TestEncodeParseAssemble(t *testing.T) {
	payload := strings.Repeat("я", MaxPart*2+10) // multi-byte runes must not be cut
	msgs := Encode(PrefixResp, "abcdef0123456789", []byte(payload))
	if len(msgs) != 3 {
		t.Fatalf("%d parts", len(msgs))
	}
	a := NewAssembler()
	var got []byte
	for _, i := range []int{2, 0, 1, 1} { // out of order and a repeat
		p, ok := ParsePart(msgs[i])
		if !ok {
			t.Fatalf("part %d not parsed", i)
		}
		if b, done := a.Add(p); done {
			got = b
		}
	}
	if string(got) != payload {
		t.Fatalf("payload mismatch: %d vs %d", len(got), len(payload))
	}
}

func TestParseRejectsForeign(t *testing.T) {
	for _, s := range []string{"", "hello", "TFM1Q short 1/1 x", "TFM1Q abcdef0123456789 0/1 x", "TFM1Q abcdef0123456789 2/1 x", "TFM1X abcdef0123456789 1/1 x", "TFM1Q abcdef0123456789 1/999 x"} {
		if _, ok := ParsePart(s); ok {
			t.Errorf("accepted %q", s)
		}
	}
	if p, ok := ParsePart("TFM1Q abcdef0123456789 1/1"); !ok || p.Data != "" {
		t.Error("empty payload must parse")
	}
}
