// Package fetchbin downloads pinned, checksum-verified release binaries,
// for the commands and packages that run a third-party CLI (tailwind, the
// Stripe CLI) without asking the user to install it.
package fetchbin

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"go/format"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Download fetches url, checks that its sha256 is sum, and installs an
// executable at dst. If url names a .tar.gz, .tgz or .zip archive, the file
// called member inside it (at any depth) is installed; otherwise the
// download itself is. dst only appears once it is complete.
func Download(ctx context.Context, url, sum, dst, member string) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dl, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(dl.Name())
	defer dl.Close()

	if err := get(ctx, url, dl, sum); err != nil {
		return err
	}

	var src io.Reader
	switch {
	case strings.HasSuffix(url, ".tar.gz"), strings.HasSuffix(url, ".tgz"):
		if src, err = tarMember(dl, member); err != nil {
			return fmt.Errorf("%s: %w", url, err)
		}
	case strings.HasSuffix(url, ".zip"):
		st, err := dl.Stat()
		if err != nil {
			return err
		}
		f, err := zipMember(dl, st.Size(), member)
		if err != nil {
			return fmt.Errorf("%s: %w", url, err)
		}
		defer f.Close()
		src = f
	default:
		if err := dl.Close(); err != nil {
			return err
		}
		return install(dl.Name(), dst)
	}

	out, err := os.CreateTemp(dir, ".extract-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	if _, err := io.Copy(out, src); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return install(out.Name(), dst)
}

// get downloads url into f, failing unless its sha256 is sum, and leaves f
// rewound.
func get(ctx context.Context, url string, f *os.File, sum string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", url, resp.Status)
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		return fmt.Errorf("download %s: %w", url, err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", url, got, sum)
	}
	_, err = f.Seek(0, io.SeekStart)
	return err
}

func tarMember(r io.Reader, member string) (io.Reader, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("no %s in archive", member)
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag == tar.TypeReg && path.Base(hdr.Name) == member {
			return tr, nil
		}
	}
}

func zipMember(r io.ReaderAt, size int64, member string) (io.ReadCloser, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if !f.FileInfo().IsDir() && path.Base(f.Name) == member {
			return f.Open()
		}
	}
	return nil, fmt.Errorf("no %s in archive", member)
}

func install(tmp, dst string) error {
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// LatestTag returns the tag that a GitHub repo's releases/latest page
// redirects to, e.g. "v1.2.3", avoiding the rate-limited GitHub API.
// releases is the repo's releases URL,
// "https://github.com/<owner>/<repo>/releases".
func LatestTag(ctx context.Context, releases string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releases+"/latest", nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", fmt.Errorf("latest release: no redirect (%s)", resp.Status)
	}
	return path.Base(loc), nil
}

// FetchChecksums fetches a sha256sum-style file ("<hash>  <name>" per
// line) and returns name -> hash for the names keep accepts.
func FetchChecksums(ctx context.Context, url string, keep func(name string) bool) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: %s", url, resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	sums := ParseChecksums(body, keep)
	if len(sums) == 0 {
		return nil, fmt.Errorf("no matching files listed in %s", url)
	}
	return sums, nil
}

// ParseChecksums parses sha256sum output, returning name -> hash for the
// names keep accepts (all of them if keep is nil).
func ParseChecksums(data []byte, keep func(name string) bool) map[string]string {
	sums := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 2 {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(fields[1], "*"), "./")
		if keep == nil || keep(name) {
			sums[name] = fields[0]
		}
	}
	return sums
}

var versionRe = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// NormVersion adds a missing "v" and checks v looks like vX.Y.Z.
func NormVersion(v string) (string, error) {
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	if !versionRe.MatchString(v) {
		return "", fmt.Errorf("invalid version %q, want vX.Y.Z", v)
	}
	return v, nil
}

var (
	versionDecl = regexp.MustCompile(`const version = "[^"]*"`)
	sumsDecl    = regexp.MustCompile(`(?s)var checksums = map\[string\]string\{.*?\n\}`)
)

// RewritePins rewrites the Go source file src's
//
//	const version = "..."
//	var checksums = map[string]string{...}
//
// declarations to the given release.
func RewritePins(src, version string, sums map[string]string) error {
	code, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if !versionDecl.Match(code) || !sumsDecl.Match(code) {
		return fmt.Errorf("%s: version or checksums declaration not found", src)
	}

	names := make([]string, 0, len(sums))
	for name := range sums {
		names = append(names, name)
	}
	sort.Strings(names)
	var m strings.Builder
	m.WriteString("var checksums = map[string]string{\n")
	for _, name := range names {
		fmt.Fprintf(&m, "\t%q: %q,\n", name, sums[name])
	}
	m.WriteString("}")

	code = versionDecl.ReplaceAllLiteral(code, fmt.Appendf(nil, "const version = %q", version))
	code = sumsDecl.ReplaceAllLiteral(code, []byte(m.String()))
	if code, err = format.Source(code); err != nil {
		return err
	}
	return os.WriteFile(src, code, 0o644)
}

// ErrUnsupported means a project publishes no binary for this platform.
var ErrUnsupported = errors.New("no release for this platform")
