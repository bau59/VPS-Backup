package main

import "testing"

func TestParseVersion(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
	}{
		{"valid", "version: '3'\ninfo:\n  version: \"0.4.5\"\n", "0.4.5"},
		{"CRLF", "info:\r\n  version: \"1.2.3\"\r\n", "1.2.3"},
		{"invalid", "info:\n  version: \"dev\"\n", ""},
		{"duplicate", "  version: \"1.2.3\"\n  version: \"2.3.4\"\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseVersion([]byte(tc.input))
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("parseVersion() = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}
