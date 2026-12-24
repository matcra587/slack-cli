package cliutil

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// ReadInput limits buffered input and keeps provider details out of diagnostics.
func ReadInput(r io.Reader, limit int64, source string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, errors.New("could not read " + source)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds %d bytes", source, limit)
	}
	return data, nil
}

func ReadInputFile(path string, limit int64, source string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // The caller selects a local input file.
	if err != nil {
		return nil, errors.New("could not read " + source)
	}
	defer func() { _ = f.Close() }()
	return ReadInput(f, limit, source)
}
