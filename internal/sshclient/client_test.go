package sshclient

import (
	"errors"
	"io"
	"net"
	"testing"

	"golang.org/x/crypto/ssh"
)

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

func TestRetryableTransportErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "connection closed",
			err:  &net.OpError{Op: "read", Net: "tcp", Err: io.EOF},
			want: true,
		},
		{
			name: "missing remote exit status",
			err:  &ssh.ExitMissingError{},
			want: true,
		},
		{
			name: "remote command failure",
			err:  errors.New("exit status 1"),
			want: false,
		},
		{
			name: "untrusted host key",
			err:  &HostKeyError{Changed: true},
			want: false,
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			err := wrapTransportError("test stream", testCase.err)
			if got := IsRetryableTransportError(err); got != testCase.want {
				t.Fatalf("IsRetryableTransportError() = %t, want %t (error: %v)", got, testCase.want, err)
			}
		})
	}
}
