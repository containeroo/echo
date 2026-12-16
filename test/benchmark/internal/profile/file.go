package profile

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/containeroo/echo/test/internal/profile/protocol"
)

// maxCaptureBytes bounds diagnostic downloads, including traces.
const maxCaptureBytes = 128 * 1024 * 1024

// save creates a private, unique artifact so a failed rerun cannot overwrite an older report's profile.
func save(ctx context.Context, output string, mode protocol.Mode, body io.Reader) (string, int64, error) {
	file, err := os.CreateTemp(filepath.Dir(output), filepath.Base(output)+"."+string(mode)+".*"+mode.Extension())
	if err != nil {
		return "", 0, err
	}

	name := file.Name()

	size, err := writeCapture(file, mode, body)
	if err == nil {
		err = ctx.Err()
	}

	if err != nil {
		_ = os.Remove(name)
		return "", 0, fmt.Errorf("save %s profile: %w", mode, err)
	}

	return filepath.Base(name), size, nil
}

// writeCapture bounds the response, validates its format and closes the file on all paths.
func writeCapture(file *os.File, mode protocol.Mode, body io.Reader) (int64, error) {
	size, err := io.Copy(file, io.LimitReader(body, maxCaptureBytes+1))
	if err == nil {
		err = validateCapture(file, mode, size)
	}

	return size, errors.Join(err, file.Close())
}

// validateCapture rejects incomplete gzip streams, non-binary responses and oversized artifacts.
func validateCapture(file *os.File, mode protocol.Mode, size int64) error {
	if size == 0 || size > maxCaptureBytes {
		return errors.New("empty or oversized profile")
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}

	if mode == protocol.ModeTrace {
		var header [16]byte

		if _, err := io.ReadFull(file, header[:]); err != nil {
			return err
		}

		if !bytes.HasPrefix(header[:], []byte("go 1.")) || !bytes.Contains(header[:], []byte(" trace")) {
			return errors.New("invalid Go trace header")
		}
		return nil
	}

	reader, err := gzip.NewReader(file)
	if err != nil {
		return err
	}

	_, err = io.Copy(io.Discard, reader)
	return errors.Join(err, reader.Close())
}
