package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestRunVersion(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"-version"}, &out, &errOut); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut.String())
	}
	want := core.App().Version
	if want == "" {
		want = "dev"
	}
	if got := strings.TrimSpace(out.String()); got != want {
		t.Fatalf("version = %q, want %q", got, want)
	}
}

func TestRunRejectsUnexpectedArgument(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"extra"}, &out, &errOut); code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "unexpected argument") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

func TestRunHelp(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"-h"}, &out, &errOut); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "collect-mcp") {
		t.Fatalf("usage = %q", errOut.String())
	}
}
