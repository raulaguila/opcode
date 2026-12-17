//go:build opcode_mcp_container

package shell

// Docker masks selected procfs paths, so mounting a fresh procfs inside a
// child user namespace can fail. Leave /proc empty. Never bind the server's
// procfs into a task, even read-only.
const sandboxProc = "--dir"
