// Package statefile reads and writes the small files in which cg remembers
// something in a repository's git folder.
package statefile

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/mnemcik/consigliere/internal/nofollow"
)

// Read returns the content of the file name in dir. It is nil when the file is
// missing, can't be read, is a link or has more than limit bytes.
func Read(dir, name string, limit int64) []byte {
	f, err := nofollow.OpenUnder(dir, name)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil
	}
	return data
}

// Write replaces the file name in dir in one step. It follows no link there.
func Write(dir, name string, data []byte) error {
	tmp, err := os.CreateTemp(dir, name+".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
