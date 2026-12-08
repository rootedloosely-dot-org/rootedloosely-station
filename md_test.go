package main

import (
	"os/exec"
	"testing"
)

// TestMarkdownRenderer runs the answer-formatting tests in e2e/md_test.mjs against the built
// web/md.js. It fails, rather than skips, when node is missing: a renderer nobody tests is how raw
// markup reached the screen in the first place.
func TestMarkdownRenderer(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node not found on PATH; it is needed to test web/md.js: %v", err)
	}
	out, err := exec.Command(node, "--test", "e2e/md_test.mjs").CombinedOutput()
	if err != nil {
		t.Fatalf("markdown renderer tests failed: %v\n%s", err, out)
	}
}
