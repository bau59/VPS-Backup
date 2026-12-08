package sshclient

import "testing"

func TestHostKeyErrorMessages(t *testing.T) {
	untrusted := &HostKeyError{Fingerprint: "SHA256:example"}
	if got := untrusted.Error(); got != "SSH host key is not trusted yet" {
		t.Fatalf("unexpected untrusted message: %s", got)
	}

	changed := &HostKeyError{Fingerprint: "SHA256:changed", Changed: true}
	if got := changed.Error(); got != "SSH host key changed; verify the server before accepting the new fingerprint" {
		t.Fatalf("unexpected changed message: %s", got)
	}
}
