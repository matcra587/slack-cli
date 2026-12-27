package config

import (
	"errors"
	"os"
	"path/filepath"

	xos "github.com/gechr/x/os"
)

// SaveWasPublished reports whether a failed SaveFile replaced the destination.
// Such a failure leaves the new config in place; only crash durability is unconfirmed.
func SaveWasPublished(err error) bool {
	_, ok := errors.AsType[*publishedSaveError](err)
	return ok
}

type publishedSaveError struct{ cause error }

func (e *publishedSaveError) Error() string { return e.cause.Error() }

func (e *publishedSaveError) Unwrap() error { return e.cause }

func writeConfigFile(path string, data []byte) error {
	err := xos.AtomicWrite(path, data, 0o600, xos.WithNoFollow())
	if err == nil || !xos.IsUnix() {
		return err
	}

	// In gechr/x v0.8.5, only the post-rename directory sync opens or
	// syncs the parent directory. Earlier operations use the temporary file.
	if pe, ok := errors.AsType[*os.PathError](err); ok &&
		(pe.Op == "open" || pe.Op == "sync") && filepath.Clean(pe.Path) == filepath.Dir(path) {
		return &publishedSaveError{cause: err}
	}
	return err
}
