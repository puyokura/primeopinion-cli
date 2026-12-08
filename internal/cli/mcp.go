package cli

import (
	"io"
	"os"

	"github.com/puyokura/primeopinion-cli/internal/mcp"
	"github.com/puyokura/primeopinion-cli/internal/state"
)

func cmdMCP(stdout, stderr io.Writer) int {
	path := state.Path(os.Getenv("PRIMEOPINION_STATE"))
	if err := mcp.Serve(os.Stdin, stdout, path); err != nil {
		_, _ = io.WriteString(stderr, "mcp: "+err.Error()+"\n")
		return 1
	}
	return 0
}
