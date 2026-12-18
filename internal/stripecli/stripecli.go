// Package stripecli finds gopg's pinned Stripe CLI, downloading it into the
// user cache directory on first use, so stripehook.Listen and
// `go tool stripe` work on a machine with only Go installed.
//
// To bump the pinned version (latest release if no version is given), from
// a gopg checkout:
//
//	go run ./stripehook/cmd/stripe -upgrade [vX.Y.Z]
package stripecli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/timwmillard/gopg/internal/fetchbin"
)

const version = "v1.57.0"

// checksums from https://github.com/stripe/stripe-cli/releases/download/<version>/stripe-{linux,mac,windows}-checksums.txt
var checksums = map[string]string{
	"stripe_1.57.0_linux_arm64.tar.gz":   "ca62c672585caed4e2c39252ccbc8b9b31b43533e21d946f305ccc33d6d7cffd",
	"stripe_1.57.0_linux_x86_64.tar.gz":  "6928521fa1cdffa49948c4aafc56283642b0d8b822ce75db1023686dc6a22458",
	"stripe_1.57.0_mac-os_arm64.tar.gz":  "6377e58641b13b87eb4b7679d7d5e53aed95c3ba655deb909ae92ce12372508d",
	"stripe_1.57.0_mac-os_x86_64.tar.gz": "3cd32d79551b58f6b08aca2da7165298e0f87bb8723e1b3e8b2b443c9e96f6c1",
	"stripe_1.57.0_windows_i386.zip":     "507caf4fd16d2ba328b24e38b0e6f7e4ad79f3c5b13266d5febce1287a3cc938",
	"stripe_1.57.0_windows_x86_64.zip":   "53b6dec33c71fad6c7e436b82c0e4b44d74d4b520897f608ca13b7357049a905",
}

const releases = "https://github.com/stripe/stripe-cli/releases"

// Version is the pinned Stripe CLI release.
func Version() string { return version }

// Find returns the path to a Stripe CLI: the pinned release, downloaded
// into the user cache directory if it isn't there yet, or, when that fails
// (an unsupported platform, no network), a stripe on the PATH. logf, if not
// nil, is told about downloads and fallbacks.
func Find(ctx context.Context, logf func(format string, args ...any)) (string, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	bin, err := Pinned(ctx, logf)
	if err == nil {
		return bin, nil
	}
	path, lookErr := exec.LookPath("stripe")
	if lookErr != nil {
		return "", fmt.Errorf("stripe CLI %s: %w (and no stripe on PATH)", version, err)
	}
	logf("using %s, not the pinned %s: %v", path, version, err)
	return path, nil
}

// Pinned returns the path to the pinned release, downloading it if missing.
func Pinned(ctx context.Context, logf func(format string, args ...any)) (string, error) {
	asset, err := assetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	exe := "stripe"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	bin := filepath.Join(cache, "gopg", "stripe", version, exe)
	if _, err := os.Stat(bin); err == nil {
		return bin, nil
	}

	url := fmt.Sprintf("%s/download/%s/%s", releases, version, asset)
	if logf != nil {
		logf("downloading %s", url)
	}
	if err := fetchbin.Download(ctx, url, checksums[asset], bin, exe); err != nil {
		return "", err
	}
	return bin, nil
}

// assetName returns the pinned release's archive for goos/goarch.
func assetName(goos, goarch string) (string, error) {
	var osName, arch, ext string
	switch goos {
	case "darwin":
		osName, ext = "mac-os", ".tar.gz"
	case "linux":
		osName, ext = "linux", ".tar.gz"
	case "windows":
		osName, ext = "windows", ".zip"
	default:
		return "", fmt.Errorf("%w: %s/%s", fetchbin.ErrUnsupported, goos, goarch)
	}
	switch goarch {
	case "amd64":
		arch = "x86_64"
	case "arm64":
		arch = "arm64"
	case "386":
		arch = "i386"
	default:
		return "", fmt.Errorf("%w: %s/%s", fetchbin.ErrUnsupported, goos, goarch)
	}
	name := fmt.Sprintf("stripe_%s_%s_%s%s", strings.TrimPrefix(version, "v"), osName, arch, ext)
	if _, ok := checksums[name]; !ok {
		return "", fmt.Errorf("%w: %s/%s", fetchbin.ErrUnsupported, goos, goarch)
	}
	return name, nil
}

// Upgrade rewrites version and checksums in this file to the given
// release, or the latest release when want is empty. It only works in a
// gopg checkout, not the read-only module cache.
func Upgrade(ctx context.Context, want string) (from, to string, err error) {
	if want == "" {
		if want, err = fetchbin.LatestTag(ctx, releases); err != nil {
			return "", "", err
		}
	}
	if want, err = fetchbin.NormVersion(want); err != nil {
		return "", "", err
	}
	if want == version {
		return version, version, nil
	}

	sums := map[string]string{}
	for _, osName := range []string{"linux", "mac", "windows"} {
		url := fmt.Sprintf("%s/download/%s/stripe-%s-checksums.txt", releases, want, osName)
		s, err := fetchbin.FetchChecksums(ctx, url, func(name string) bool {
			return strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".zip")
		})
		if err != nil {
			return "", "", err
		}
		maps.Copy(sums, s)
	}

	src, err := sourceFile()
	if err != nil {
		return "", "", err
	}
	if err := fetchbin.RewritePins(src, want, sums); err != nil {
		return "", "", err
	}
	return version, want, nil
}

func sourceFile() (string, error) {
	if _, file, _, ok := runtime.Caller(0); ok {
		if _, err := os.Stat(file); err == nil {
			return file, nil
		}
	}
	src := filepath.Join("internal", "stripecli", "stripecli.go")
	if _, err := os.Stat(src); err != nil {
		return "", errors.New("cannot find internal/stripecli/stripecli.go; run from the gopg repo root")
	}
	return src, nil
}
