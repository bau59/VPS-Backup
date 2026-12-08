package securestore

import (
	"errors"
	"fmt"

	"github.com/zalando/go-keyring"
)

const serviceName = "VPS Backup"

type Vault struct{}

func New() *Vault {
	return &Vault{}
}

func (v *Vault) Set(serverID, name, value string) error {
	if serverID == "" || name == "" || value == "" {
		return fmt.Errorf("server ID, secret name and value are required")
	}
	if err := keyring.Set(serviceName, secretKey(serverID, name), value); err != nil {
		return fmt.Errorf("save secret to operating system keyring: %w", err)
	}
	return nil
}

func (v *Vault) Get(serverID, name string) (string, error) {
	value, err := keyring.Get(serviceName, secretKey(serverID, name))
	if err != nil {
		return "", fmt.Errorf("read secret from operating system keyring: %w", err)
	}
	return value, nil
}

func (v *Vault) Delete(serverID, name string) error {
	err := keyring.Delete(serviceName, secretKey(serverID, name))
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("delete secret from operating system keyring: %w", err)
	}
	return nil
}

func secretKey(serverID, name string) string {
	return serverID + ":" + name
}
