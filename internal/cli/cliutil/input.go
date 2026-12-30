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

// ReadInputFile rejects known oversize files before buffering. ReadInput
// still enforces the limit for streams and files that grow during a read.
func ReadInputFile(path string, limit int64, source string) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- The caller selects a local file or pipe for a size-limited read.
	if err != nil {
		return nil, errors.New("could not read " + source)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, errors.New("could not read " + source)
	}
	if info.Mode().IsRegular() && info.Size() > limit {
		return nil, fmt.Errorf("%s exceeds %d bytes", source, limit)
	}
	return ReadInput(f, limit, source)
}
