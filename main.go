package main

import (
	"os"

	"github.com/raulaguila/opcode/cmd"
	"github.com/raulaguila/opcode/internal/llm/tools/shell"
	"github.com/raulaguila/opcode/internal/logging"
)

func main() {
	if shell.IsEgressBridge(os.Args) {
		shell.RunEgressBridge(os.Args)
		return
	}
	os.Exit(run(cmd.Execute))
}

func run(execute func()) (code int) {
	defer logging.RecoverPanic("main", func() {
		code = 1
		logging.ErrorPersist("Application terminated due to unhandled panic")
	})

	execute()
	return 0
}
