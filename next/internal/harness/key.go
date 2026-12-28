package harness

import (
	"errors"
	"io"
	"os"
	"syscall"
)

// LoadHCKey is called only during daemon initialization, before serving clients.
// Reusing this private key permits reconnecting to a verified live terminal after
// a daemon upgrade. It never substitutes for the Core and foreground checks.
func LoadHCKey(path string) error {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != 32 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errors.New("invalid private key file for hc handles")
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(file, key); err != nil {
		return err
	}
	hcSecret = key
	return nil
}
