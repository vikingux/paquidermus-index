package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNeedsVec(t *testing.T) {
	dir := t.TempDir()
	if !needsVec("embed", parse([]string{"embed"}), dir) {
		t.Fatal("embed must need vec")
	}
	if needsVec("query", parse([]string{"query", "x"}), dir) {
		t.Fatal("query without workspace/embeddings must not need vec")
	}
	if !needsVec("query", parse([]string{"query", "x", "--hybrid"}), dir) {
		t.Fatal("--hybrid must need vec")
	}
	if needsVec("get", parse([]string{"get", "a"}), dir) {
		t.Fatal("get never needs vec")
	}
}

func TestVecBinaryPath(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "paquidermus-vec")
	os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755)
	t.Setenv("PATH", dir)
	if got := vecBinary(); got == "" {
		t.Fatal("paquidermus-vec in PATH not found")
	}
}

func TestVersionLine(t *testing.T) {
	if l := versionLine(); l == "" || buildKind() == "" {
		t.Fatal("empty version")
	}
}
