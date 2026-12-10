package restserver

import (
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed bin/*
var embeddedBinaries embed.FS

const bundledVersion = "0.15.0"

type Server struct {
	command *exec.Cmd
	address string
	wait    chan error
	once    sync.Once
}

func BinaryPath() (string, error) {
	filename := "rest-server"
	if runtime.GOOS == "windows" {
		filename += ".exe"
	}
	data, err := embeddedBinaries.ReadFile("bin/" + filename)
	if err != nil {
		return "", fmt.Errorf("rest-server %s is not bundled for %s/%s: %w", bundledVersion, runtime.GOOS, runtime.GOARCH, err)
	}
	cacheRoot, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("resolve user cache directory: %w", err)
	}
	directory := filepath.Join(cacheRoot, "vps-backup", "tools", "rest-server", bundledVersion)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", fmt.Errorf("create rest-server cache directory: %w", err)
	}
	destination := filepath.Join(directory, filename)
	expectedHash := sha256.Sum256(data)
	if existing, readErr := os.ReadFile(destination); readErr == nil && sha256.Sum256(existing) == expectedHash {
		if runtime.GOOS == "windows" {
			return destination, nil
		}
		if err := os.Chmod(destination, 0700); err == nil {
			return destination, nil
		}
	}
	temporary, err := os.CreateTemp(directory, ".rest-server-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temporary rest-server binary: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0700); err != nil {
		temporary.Close()
		return "", fmt.Errorf("set rest-server permissions: %w", err)
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return "", fmt.Errorf("write rest-server binary: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return "", fmt.Errorf("sync rest-server binary: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return "", fmt.Errorf("close rest-server binary: %w", err)
	}
	if err := os.Remove(destination); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("remove previous cached rest-server binary: %w", err)
	}
	if err := os.Rename(temporaryPath, destination); err != nil {
		return "", fmt.Errorf("install rest-server binary: %w", err)
	}
	return destination, nil
}

func Start(ctx context.Context, repositoryPath string) (*Server, error) {
	binary, err := BinaryPath()
	if err != nil {
		return nil, err
	}
	absolutePath, err := filepath.Abs(repositoryPath)
	if err != nil {
		return nil, fmt.Errorf("resolve Restic repository path: %w", err)
	}
	if err := os.MkdirAll(absolutePath, 0700); err != nil {
		return nil, fmt.Errorf("create Restic repository directory: %w", err)
	}
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("reserve local REST server port: %w", err)
	}
	address := probe.Addr().String()
	if err := probe.Close(); err != nil {
		return nil, fmt.Errorf("release local REST server port: %w", err)
	}

	command := exec.CommandContext(ctx, binary,
		"--path", absolutePath,
		"--listen", address,
		"--no-auth",
	)
	command.Stdout = io.Discard
	var stderr limitedBuffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		return nil, fmt.Errorf("start local Restic REST server: %w", err)
	}
	server := &Server{command: command, address: address, wait: make(chan error, 1)}
	go func() {
		server.wait <- command.Wait()
	}()

	client := &http.Client{Timeout: 500 * time.Millisecond}
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		request, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+"/healthz", nil)
		if requestErr == nil {
			response, callErr := client.Do(request)
			if callErr == nil {
				response.Body.Close()
				if response.StatusCode == http.StatusNoContent {
					return server, nil
				}
			}
		}
		select {
		case waitErr := <-server.wait:
			return nil, fmt.Errorf("local Restic REST server exited before becoming ready: %v: %s", waitErr, strings.TrimSpace(stderr.String()))
		case <-ctx.Done():
			server.Close()
			return nil, ctx.Err()
		case <-deadline.C:
			server.Close()
			return nil, fmt.Errorf("local Restic REST server did not become ready: %s", strings.TrimSpace(stderr.String()))
		case <-ticker.C:
		}
	}
}

func (s *Server) Address() string {
	return s.address
}

func (s *Server) URL() string {
	return "http://" + s.address + "/"
}

func (s *Server) Close() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		if s.command != nil && s.command.Process != nil {
			_ = s.command.Process.Kill()
			select {
			case <-s.wait:
			case <-time.After(3 * time.Second):
			}
		}
	})
}

type limitedBuffer struct {
	value strings.Builder
}

func (b *limitedBuffer) Write(data []byte) (int, error) {
	originalLength := len(data)
	const limit = 64 << 10
	remaining := limit - b.value.Len()
	if remaining > 0 {
		if len(data) > remaining {
			data = data[:remaining]
		}
		_, _ = b.value.Write(data)
	}
	return originalLength, nil
}

func (b *limitedBuffer) String() string {
	return b.value.String()
}
