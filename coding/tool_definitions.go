package coding

// Ports packages/coding-agent/src/core/tools/{bash,edit,find,grep,ls,powershell,read,write}.ts create<Tool>ToolDefinition.

import (
	"fmt"

	"github.com/MichaelKinsy/PiG/agent"
	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/internal/codingagent/tools"
)

// builtinToolDefinition is the ToolDefinition of a built-in tool: the one [toolDefinition] builds for the session registry. A built-in tool's
// schema is a fixed document, so a failure to encode it is a programming error.
func builtinToolDefinition(tool agent.AgentTool) extension.ToolDefinition {
	definition, err := tools.BuiltinToolDefinition(tool)
	if err != nil {
		panic(fmt.Sprintf("coding: the %s tool schema does not encode: %v", tool.Name(), err))
	}
	return definition
}

// BashToolOptions are the options of [CreateBashToolDefinition] (bash.ts:399-412), such as the CommandPrefix every command runs
// after. dyna patch P25 (PATCHES.md): a caller outside the module can set them only through this alias.
type BashToolOptions = tools.BashToolOptions

// CreateBashToolDefinition is upstream's createBashToolDefinition (bash.ts:427).
func CreateBashToolDefinition(cwd string, options *BashToolOptions) extension.ToolDefinition {
	definition, err := tools.CreateBashToolDefinition(cwd, options)
	if err != nil {
		panic(fmt.Sprintf("coding: the bash tool schema does not encode: %v", err))
	}
	return definition
}

// CreateEditToolDefinition is upstream's createEditToolDefinition (edit.ts:143).
func CreateEditToolDefinition(cwd string, options *tools.EditToolOptions) extension.ToolDefinition {
	return builtinToolDefinition(tools.CreateEditTool(cwd, options))
}

// CreateFindToolDefinition is upstream's createFindToolDefinition (find.ts:70).
func CreateFindToolDefinition(cwd string, options *tools.FindToolOptions) extension.ToolDefinition {
	return builtinToolDefinition(tools.CreateFindTool(cwd, options))
}

// CreateGrepToolDefinition is upstream's createGrepToolDefinition (grep.ts:70).
func CreateGrepToolDefinition(cwd string, options *tools.GrepToolOptions) extension.ToolDefinition {
	return builtinToolDefinition(tools.CreateGrepTool(cwd, options))
}

// CreateLsToolDefinition is upstream's createLsToolDefinition (ls.ts:54).
func CreateLsToolDefinition(cwd string, options *tools.LsToolOptions) extension.ToolDefinition {
	return builtinToolDefinition(tools.CreateLsTool(cwd, options))
}

// CreatePowerShellToolDefinition is upstream's createPowerShellToolDefinition (powershell.ts:49).
func CreatePowerShellToolDefinition(cwd string, options *tools.PowerShellToolOptions) extension.ToolDefinition {
	return builtinToolDefinition(tools.CreatePowerShellTool(cwd, options))
}

// ReadToolOptions are the options of [CreateReadToolDefinition] (read.ts:63-70), with PiG's MaxLines and MaxBytes caps. dyna patch P24
// (PATCHES.md): a caller outside the module can set them only through this alias.
type ReadToolOptions = tools.ReadToolOptions

// CreateReadToolDefinition is upstream's createReadToolDefinition (read.ts:86).
func CreateReadToolDefinition(cwd string, options *ReadToolOptions) extension.ToolDefinition {
	return builtinToolDefinition(tools.CreateReadTool(cwd, options))
}

// CreateWriteToolDefinition is upstream's createWriteToolDefinition (write.ts:44).
func CreateWriteToolDefinition(cwd string, options *tools.WriteToolOptions) extension.ToolDefinition {
	return builtinToolDefinition(tools.CreateWriteTool(cwd, options))
}
