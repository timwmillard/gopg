package stripecli

import (
	"errors"
	"testing"

	"github.com/timwmillard/gopg/internal/fetchbin"
)

func TestAssetName(t *testing.T) {
	for _, p := range [][2]string{
		{"darwin", "arm64"}, {"darwin", "amd64"},
		{"linux", "arm64"}, {"linux", "amd64"},
		{"windows", "amd64"}, {"windows", "386"},
	} {
		name, err := assetName(p[0], p[1])
		if err != nil {
			t.Errorf("assetName(%s/%s): %v", p[0], p[1], err)
			continue
		}
		if checksums[name] == "" {
			t.Errorf("assetName(%s/%s) = %q, which has no checksum", p[0], p[1], name)
		}
	}
	for _, p := range [][2]string{{"freebsd", "amd64"}, {"linux", "riscv64"}, {"darwin", "386"}} {
		if _, err := assetName(p[0], p[1]); !errors.Is(err, fetchbin.ErrUnsupported) {
			t.Errorf("assetName(%s/%s) err = %v, want ErrUnsupported", p[0], p[1], err)
		}
	}
}
