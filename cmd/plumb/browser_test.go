package main

import (
	"slices"
	"testing"
)

func TestBrowserCommand(t *testing.T) {
	const url = "https://device.sso.eu-west-1.amazonaws.com/?user_code=ABCD-EFGH&x=1"
	tests := []struct {
		goos string
		want []string
	}{
		{"darwin", []string{"open", url}},
		{"linux", []string{"xdg-open", url}},
		{"windows", []string{"rundll32", "url.dll,FileProtocolHandler", url}},
		{"plan9", nil},
	}
	for _, tt := range tests {
		if got := browserCommand(tt.goos, url); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %q, want %q", tt.goos, got, tt.want)
		}
	}
}
