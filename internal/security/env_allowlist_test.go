package security

import (
	"reflect"
	"testing"
)

func TestFilterEnvAllowlist(t *testing.T) {
	in := []string{
		"PATH=/usr/bin",
		"HOME=/home/dev",
		"GITHUB_TOKEN=ghp_secret",
		"AWS_SECRET_ACCESS_KEY=supersecret",
		"CUSTOM_SAFE=yes",
		"MALFORMED_ENTRY",
	}
	got := FilterEnvAllowlist(in, "CUSTOM_SAFE")
	want := []string{
		"PATH=/usr/bin",
		"HOME=/home/dev",
		"CUSTOM_SAFE=yes",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("FilterEnvAllowlist = %v, want %v", got, want)
	}
}
