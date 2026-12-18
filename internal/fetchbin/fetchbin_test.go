package fetchbin

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func tarGz(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func zipped(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	zw.Close()
	return buf.Bytes()
}

func TestDownload(t *testing.T) {
	assets := map[string][]byte{
		"/tool":        []byte("plain binary"),
		"/tool.tar.gz": tarGz(t, map[string]string{"README": "x", "dist/tool": "tar binary"}),
		"/tool.zip":    zipped(t, map[string]string{"tool.exe": "zip binary"}),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := assets[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	defer srv.Close()

	tests := []struct {
		path, member, want string
	}{
		{"/tool", "", "plain binary"},
		{"/tool.tar.gz", "tool", "tar binary"},
		{"/tool.zip", "tool.exe", "zip binary"},
	}
	for _, tt := range tests {
		dst := filepath.Join(t.TempDir(), "bin", "tool")
		if err := Download(t.Context(), srv.URL+tt.path, sha(assets[tt.path]), dst, tt.member); err != nil {
			t.Fatalf("Download(%s): %v", tt.path, err)
		}
		got, err := os.ReadFile(dst)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tt.want {
			t.Errorf("Download(%s) installed %q, want %q", tt.path, got, tt.want)
		}
		if st, _ := os.Stat(dst); st.Mode()&0o100 == 0 {
			t.Errorf("Download(%s) mode %v, want executable", tt.path, st.Mode())
		}
		entries, _ := os.ReadDir(filepath.Dir(dst))
		if len(entries) != 1 {
			t.Errorf("Download(%s) left temp files: %v", tt.path, entries)
		}
	}

	dst := filepath.Join(t.TempDir(), "tool")
	err := Download(t.Context(), srv.URL+"/tool", sha([]byte("other")), dst, "")
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("Download with bad checksum = %v, want checksum mismatch", err)
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("Download with bad checksum installed the file")
	}

	err = Download(t.Context(), srv.URL+"/tool.tar.gz", sha(assets["/tool.tar.gz"]), dst, "missing")
	if err == nil || !strings.Contains(err.Error(), "no missing in archive") {
		t.Errorf("Download of missing member = %v", err)
	}
}

func TestParseChecksums(t *testing.T) {
	data := []byte("aaa  ./tool-linux\nbbb *tool-mac.tar.gz\nbad line here\nccc  other.txt\n")
	got := ParseChecksums(data, func(name string) bool { return strings.HasPrefix(name, "tool-") })
	if len(got) != 2 || got["tool-linux"] != "aaa" || got["tool-mac.tar.gz"] != "bbb" {
		t.Errorf("ParseChecksums = %v", got)
	}
}

func TestRewritePins(t *testing.T) {
	src := filepath.Join(t.TempDir(), "pins.go")
	code := "package p\n\nconst version = \"v1.0.0\"\n\nvar checksums = map[string]string{\n\t\"old\": \"x\",\n}\n"
	if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RewritePins(src, "v2.0.0", map[string]string{"b": "2", "a": "1"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(src)
	want := "package p\n\nconst version = \"v2.0.0\"\n\nvar checksums = map[string]string{\n\t\"a\": \"1\",\n\t\"b\": \"2\",\n}\n"
	if string(got) != want {
		t.Errorf("RewritePins wrote\n%s\nwant\n%s", got, want)
	}
}
