package coding

import (
	"context"
	"slices"
	"testing"

	"github.com/MichaelKinsy/PiG/coding/extension"
)

// dyna patch P23 (PATCHES.md): SkipBuiltinTools keeps the built-in tools out of the registry of a session created from
// services, where NoTools "builtin" only leaves them inactive. Custom and extension tools still register.
func TestCreateAgentSessionFromServicesSkipsTheBuiltinTools(t *testing.T) {
	builtins := []string{"read", "bash", "edit", "write", "grep", "find", "ls"}
	create := func(options CreateAgentSessionFromServicesOptions) *Session {
		t.Helper()
		extensionTool := registryTool("extension_tool", "Extension Tool", "A tool an extension registers", "")
		services, err := CreateAgentSessionServices(CreateAgentSessionServicesOptions{
			CWD: t.TempDir(), AgentDir: t.TempDir(),
			ResourceLoaderOptions: &DefaultResourceLoaderOptions{
				NoSkills: true, NoPromptTemplates: true, NoThemes: true, NoContextFiles: true,
				LoadExtensions: func(context.Context, ExtensionLoadRequest) (LoadExtensionsResult, error) {
					return LoadExtensionsResult{Extensions: []extension.Extension{{
						Name: "tools", Path: "<inline:tools>", ResolvedPath: "<inline:tools>",
						Tools: map[string]extension.RegisteredTool{extensionTool.Name: {Definition: extensionTool}}, ToolOrder: []string{extensionTool.Name},
					}}}, nil
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(services.Close)
		options.Services, options.Model = services, fakeModel()
		options.CustomTools = []extension.ToolDefinition{registryTool("custom_tool", "Custom Tool", "A tool the caller supplies", "")}
		result, err := CreateAgentSessionFromServices(options)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = result.Session.Close() })
		return result.Session
	}

	skipped := create(CreateAgentSessionFromServicesOptions{SkipBuiltinTools: true})
	var registered []string
	for _, tool := range skipped.GetAllTools() {
		if tool.SourceInfo.Source == "builtin" {
			t.Errorf("tool %s is registered with source builtin", tool.Name)
		}
		registered = append(registered, tool.Name)
	}
	for _, name := range builtins {
		if slices.Contains(registered, name) || slices.Contains(skipped.ActiveToolNames(), name) {
			t.Errorf("built-in tool %s is registered: %v", name, registered)
		}
	}
	for _, name := range []string{"custom_tool", "extension_tool"} {
		if !slices.Contains(registered, name) || !slices.Contains(skipped.ActiveToolNames(), name) {
			t.Errorf("tool %s is not registered and active: registered %v, active %v", name, registered, skipped.ActiveToolNames())
		}
	}

	// NoTools "builtin" leaves the built-ins registered, so it cannot stand in for SkipBuiltinTools.
	inactive := create(CreateAgentSessionFromServicesOptions{NoTools: "builtin"})
	if all := sortedToolNames(inactive); !slices.Contains(all, "read") || slices.Contains(inactive.ActiveToolNames(), "read") {
		t.Fatalf("NoTools builtin: registered %v, active %v; want read registered and inactive", all, inactive.ActiveToolNames())
	}
}
