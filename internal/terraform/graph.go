package terraform

import (
	"context"
	"fmt"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/hashicorp/terraform-exec/tfexec"
)

// Graph generates a visual representation of Terraform resources.
// It produces the Terraform DOT graph output, which can be visualized with Graphviz.
// Uses Smurf unified logs for consistent and readable output.
func Graph(dir string, useAI bool) error {
	defer logToStderr()() // so that "graph > file" holds only the graph
	tf, err := GetTerraform(dir)
	if err != nil {
		Error("Failed to initialize Terraform: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	Info("Starting Terraform graph generation...")

	graphDOT, err := tf.Graph(context.Background(), tfexec.DrawCycles(true))
	if err != nil {
		Error("Error generating Terraform graph: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	fmt.Println(graphDOT)
	Info("You can visualize this graph using Graphviz, e.g.:\n  smurf stf graph | dot -Tpng -o graph.png")

	return nil
}
