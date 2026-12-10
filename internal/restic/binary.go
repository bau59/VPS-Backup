package restic

import (
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
)

//go:embed bin/*
var embeddedBinaries embed.FS

const bundledVersion = "0.20.0"

var (
	binaryOnce sync.Once
	binaryPath string
	binaryErr  error
)

func BinaryPath() (string, error) {
	binaryOnce.Do(func() {
		binaryPath, binaryErr = resolveBinary()
	})
	return binaryPath, binaryErr
}

func BundledVersion() string {
	return bundledVersion
}

func RemoteLinuxBinaryPath(architecture string) (string, error) {
	if architecture != "amd64" && architecture != "arm64" {
		return "", fmt.Errorf("unsupported Linux architecture %q", architecture)
	}
	filename := "restic-linux-" + architecture
	data, err := embeddedBinaries.ReadFile("bin/remote/linux-" + architecture + "/restic")
	if err != nil {
		return "", fmt.Errorf("read embedded Restic for linux/%s: %w", architecture, err)
	}
	return extractEmbeddedBinary(filename, data)
}

func resolveBinary() (string, error) {
	filename := "restic"
	if runtime.GOOS == "windows" {
		filename += ".exe"
	}

	data, err := embeddedBinaries.ReadFile("bin/" + filename)
	if err == nil && len(data) > 0 {
		return extractEmbeddedBinary(filename, data)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read embedded Restic binary: %w", err)
	}

	executable, err := exec.LookPath("restic")
	if err == nil {
		return executable, nil
	}
	return "", fmt.Errorf("Restic %s is not bundled for %s/%s and was not found in PATH", bundledVersion, runtime.GOOS, runtime.GOARCH)
}

func extractEmbeddedBinary(filename string, data []byte) (string, error) {
	cacheRoot, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("resolve user cache directory: %w", err)
	}

	directory := filepath.Join(cacheRoot, "vps-backup", "tools", "restic", bundledVersion)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", fmt.Errorf("create Restic cache directory: %w", err)
	}

	destination := filepath.Join(directory, filename)
	expected := sha256.Sum256(data)

	if existing, err := os.ReadFile(destination); err == nil {
		if sha256.Sum256(existing) == expected {
			if runtime.GOOS != "windows" {
				if err := os.Chmod(destination, 0700); err != nil {
					return "", fmt.Errorf("set cached Restic binary permissions: %w", err)
				}
			}
			return destination, nil
		}
	}

	temp, err := os.CreateTemp(directory, ".restic-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temporary Restic binary: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)

	if err := temp.Chmod(0700); err != nil {
		temp.Close()
		return "", fmt.Errorf("set Restic binary permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return "", fmt.Errorf("write Restic binary: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return "", fmt.Errorf("sync Restic binary: %w", err)
	}
	if err := temp.Close(); err != nil {
		return "", fmt.Errorf("close Restic binary: %w", err)
	}
	if err := os.Remove(destination); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("replace cached Restic binary: %w", err)
	}
	if err := os.Rename(tempName, destination); err != nil {
		return "", fmt.Errorf("install Restic binary: %w", err)
	}
	return destination, nil
}
