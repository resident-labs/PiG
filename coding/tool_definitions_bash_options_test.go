package coding

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/ai"
)

// dyna patch P25 (PATCHES.md): a caller outside the module builds the bash tool with a command prefix through
// coding.BashToolOptions, and every command of the definition runs after it, in the definition's folder.
func TestCreateBashToolDefinitionRunsAfterThePublicCommandPrefix(t *testing.T) {
	cwd := t.TempDir()
	definition := CreateBashToolDefinition(cwd, &BashToolOptions{CommandPrefix: "export GREETING=hi"})
	if definition.Name != "bash" || definition.PromptSnippet == "" {
		t.Fatalf("definition: %+v", definition)
	}
	result, err := definition.Execute(t.Context(), "call-1", json.RawMessage(`{"command":"echo $GREETING; pwd"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := ai.ContentText(result.Content); !strings.HasPrefix(got, "hi\n"+cwd) {
		t.Fatalf("bash = %q", got)
	}
}
