package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/timwmillard/gopg/internal/fetchbin"
)

const releases = "https://github.com/tailwindlabs/tailwindcss/releases"

// upgrade rewrites version and checksums in main.go to the given release,
// or the latest release when want is empty.
func upgrade(want string) error {
	ctx := context.Background()
	if want == "" {
		latest, err := fetchbin.LatestTag(ctx, releases)
		if err != nil {
			return err
		}
		want = latest
	}
	want, err := normVersion(want)
	if err != nil {
		return err
	}
	if want == version {
		fmt.Fprintf(os.Stderr, "tailwind: already at %s\n", version)
		return nil
	}

	sums, err := fetchChecksums(want)
	if err != nil {
		return err
	}
	src, err := sourceFile()
	if err != nil {
		return err
	}
	if err := fetchbin.RewritePins(src, want, sums); err != nil {
		return err
	}

	fmt.Fprintf(os.Stderr, "tailwind: upgraded %s -> %s in %s\n", version, want, src)
	fmt.Fprintln(os.Stderr, "tailwind: run `go generate ./...` to rebuild styles.css with the new version")
	return nil
}

// fetchChecksums returns the release's sha256sums.txt as asset name -> hash.
func fetchChecksums(v string) (map[string]string, error) {
	return fetchbin.FetchChecksums(context.Background(), releases+"/download/"+v+"/sha256sums.txt",
		func(name string) bool { return strings.HasPrefix(name, "tailwindcss-") })
}

// sourceFile locates main.go, which holds the version and checksums. It
// only works in a gopg checkout, not the read-only module cache.
func sourceFile() (string, error) {
	if _, file, _, ok := runtime.Caller(0); ok {
		src := filepath.Join(filepath.Dir(file), "main.go")
		if _, err := os.Stat(src); err == nil {
			return src, nil
		}
	}
	src := filepath.Join("tailwind", "main.go")
	if _, err := os.Stat(src); err != nil {
		return "", errors.New("cannot find tailwind/main.go; run from the gopg repo root")
	}
	return src, nil
}
