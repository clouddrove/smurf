package terraform

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/clouddrove/smurf/internal/utils"
	"github.com/hashicorp/terraform-exec/tfexec"
	"github.com/pterm/pterm"
)

const sensitiveHidden = "[sensitive value hidden]"

// Output displays the outputs defined in the Terraform configuration.
// It refreshes the Terraform state to ensure it reflects the current infrastructure,
// then retrieves and displays the outputs. Sensitive outputs are hidden for security.
//
// format selects the output shape: "table" (default) keeps the existing
// spinner-free but pterm-colored human output; "json" prints the outputs map
// as a single JSON document to stdout and suppresses every other stdout
// write (progress messages, the underlying `terraform` process output, AI
// explanations), so pipelines consuming stdout only ever see that document.
func Output(dir, format string, vars, varFiles []string, useAI bool) error {
	isTable := format == "" || format == "table"

	if !isTable {
		// GetTerraform prints via pterm on failure (e.g. "terraform binary
		// not found"); route that to stderr so stdout stays JSON-only, and
		// restore the default writer on return so no code path leaves the
		// global redirected.
		pterm.SetDefaultOutput(os.Stderr)
		defer pterm.SetDefaultOutput(os.Stdout)
	}

	tf, err := GetTerraform(dir)
	if err != nil {
		return err
	}

	// tf.Output copies what Terraform prints to this writer, and that is JSON with
	// the sensitive values in it. It must never reach the screen or a CI log.
	tf.SetStdout(io.Discard)

	if isTable {
		pterm.Info.Println("Refreshing Infrastructure state...")
	}
	if err := refreshOutputs(tf, dir, vars, varFiles); err != nil {
		if isTable {
			pterm.Error.Println("Error refreshing state.")
			ai.AIExplainError(useAI, err.Error())
		}
		return err
	}

	outputs, err := tf.Output(context.Background())
	if err != nil {
		if isTable {
			pterm.Error.Printf("Error getting Infrastructure outputs: %v\n", err)
			ai.AIExplainError(useAI, err.Error())
		}
		return err
	}

	if !isTable {
		return utils.PrintJSON(outputsToJSON(outputs))
	}

	printOutputs(outputs)
	return nil
}

func printOutputs(outputs map[string]tfexec.OutputMeta) {
	if len(outputs) == 0 {
		pterm.Info.Println("No outputs found.")
		return
	}
	pterm.Info.Println("Outputs: ")
	for _, key := range slices.Sorted(maps.Keys(outputs)) {
		text := sensitiveHidden
		if !outputs[key].Sensitive {
			text = outputText(outputs[key].Value)
		}
		fmt.Println(pterm.Green(key + ": " + text))
	}
}

// refreshOutputs brings the outputs in the state up to date. Without the
// variables it would fail, or work out the outputs from default values and save
// those in the state.
func refreshOutputs(tf *tfexec.Terraform, dir string, vars, varFiles []string) error {
	files, err := resolveVarFiles(dir, varFiles)
	if err != nil {
		return err
	}
	var options []tfexec.RefreshCmdOption
	for _, vf := range files {
		options = append(options, tfexec.VarFile(vf))
	}
	for _, v := range vars {
		options = append(options, tfexec.Var(v))
	}
	return tidyError(tf.Refresh(context.Background(), options...))
}

// outputsToJSON converts terraform's raw output map (whose values are
// themselves JSON-encoded) into a plain JSON-safe map, decoding each value
// and replacing sensitive ones with a placeholder rather than the real value.
func outputsToJSON(outputs map[string]tfexec.OutputMeta) map[string]interface{} {
	result := make(map[string]interface{}, len(outputs))
	for key, meta := range outputs {
		if meta.Sensitive {
			result[key] = sensitiveHidden
			continue
		}
		var v interface{}
		if err := json.Unmarshal(meta.Value, &v); err != nil {
			result[key] = string(meta.Value)
			continue
		}
		result[key] = v
	}
	return result
}

// outputText shows a string as it is and anything else as the JSON Terraform
// returned.
func outputText(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return string(raw)
}
