package binutil

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Install writes data to a content-addressed cache path. Concurrent callers
// never remove a binary another process may already be executing.
func Install(directory, filename string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("binary data is empty")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", fmt.Errorf("create binary cache directory: %w", err)
	}

	expected := sha256.Sum256(data)
	extension := filepath.Ext(filename)
	base := strings.TrimSuffix(filename, extension)
	cachedName := base + "-" + hex.EncodeToString(expected[:8]) + extension
	destination := filepath.Join(directory, cachedName)

	if existing, err := os.ReadFile(destination); err == nil && sha256.Sum256(existing) == expected {
		if runtime.GOOS != "windows" {
			if err := os.Chmod(destination, 0700); err != nil {
				return "", fmt.Errorf("set cached binary permissions: %w", err)
			}
		}
		return destination, nil
	}

	temporary, err := os.CreateTemp(directory, ".binary-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temporary binary: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)

	if err := temporary.Chmod(0700); err != nil {
		temporary.Close()
		return "", fmt.Errorf("set temporary binary permissions: %w", err)
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return "", fmt.Errorf("write temporary binary: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return "", fmt.Errorf("sync temporary binary: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return "", fmt.Errorf("close temporary binary: %w", err)
	}

	// Rename is atomic on the same filesystem. If another process installed
	// the same content first (notably on Windows, where rename won't replace
	// an existing file), verify and reuse its completed file.
	if err := os.Rename(temporaryPath, destination); err != nil {
		existing, readErr := os.ReadFile(destination)
		if readErr == nil && sha256.Sum256(existing) == expected {
			if runtime.GOOS != "windows" {
				if chmodErr := os.Chmod(destination, 0700); chmodErr != nil {
					return "", fmt.Errorf("set cached binary permissions: %w", chmodErr)
				}
			}
			return destination, nil
		}
		return "", fmt.Errorf("install cached binary: %w", err)
	}
	return destination, nil
}
