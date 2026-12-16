// Package scripts embeds the Linux administration tools in the CLI.
package scripts

import _ "embed"

//go:embed opcode_identity.py
var identity string

//go:embed server_admin.py
var control string

func Administration() string { return identity + "\n" + control }
