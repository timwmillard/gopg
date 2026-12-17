//go:build prod

package main

import (
	"context"
	"errors"
)

func startDevDB(context.Context) (url string, stop func() error, err error) {
	return "", nil, errors.New("DATABASE_URL is not set (this is a prod build; build without -tags prod to run a local Postgres)")
}
