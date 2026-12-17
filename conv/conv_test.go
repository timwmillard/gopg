package conv

import "testing"

func TestID(t *testing.T) {
	const id = int64(9007199254740993) // not representable as a float64
	got, err := ParseID(FormatID(id))
	if err != nil || got != id {
		t.Errorf("got %d, %v, want %d", got, err, id)
	}
	for _, s := range []string{"", "abc", "1.5", "9223372036854775808"} {
		if _, err := ParseID(s); err == nil {
			t.Errorf("ParseID(%q) succeeded", s)
		}
	}
}
