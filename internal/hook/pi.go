package hook

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/amackera/lazersword/internal/config"
)

//go:embed lazersword-pi.ts
var Pi []byte

// InstallPi adds a global extension where Pi is already in use. Pi discovers
// it itself, without any edits to settings or project trust.
func InstallPi() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := config.PiAgentDir(home)
	if info, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	} else if !info.IsDir() {
		return nil, nil
	}
	path := filepath.Join(dir, "extensions", "lazersword.ts")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	old, err := os.ReadFile(path)
	switch {
	case err == nil && bytes.Equal(old, Pi):
		return nil, nil
	case err == nil && !bytes.HasPrefix(old, []byte("// lazersword:")):
		return nil, fmt.Errorf("%s already exists and is not lzr's extension", path)
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return nil, err
	}
	if err := os.WriteFile(path, Pi, 0o644); err != nil {
		return nil, err
	}
	return []string{path}, nil
}
