package coding

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/ai"
)

// dyna patch P24 (PATCHES.md): a caller outside the module sets the read tool's caps through coding.ReadToolOptions, and the definition's read
// stops at them.
func TestCreateReadToolDefinitionTakesTheCapsThroughThePublicOptions(t *testing.T) {
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, "note.txt"), []byte("one\ntwo\nthree"), 0o600); err != nil {
		t.Fatal(err)
	}
	definition := CreateReadToolDefinition(cwd, &ReadToolOptions{MaxLines: 2})
	if !strings.Contains(definition.Description, "2 lines") {
		t.Fatalf("description does not state the line cap: %q", definition.Description)
	}
	result, err := definition.Execute(t.Context(), "call-1", json.RawMessage(`{"path":"note.txt"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ai.ContentText(result.Content), "one\ntwo\n\n[Showing lines 1-2 of 3. Use offset=3 to continue.]"; got != want {
		t.Fatalf("read = %q, want %q", got, want)
	}
}
