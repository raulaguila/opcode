# Opcode Configuration Schema Generator

This tool generates a JSON Schema for the Opcode configuration file. The schema can be used to validate configuration files and provide autocompletion in editors that support JSON Schema.

The [MCP server](../../docs/mcp-server.md) uses a separate configuration
file checked by `internal/delegation.Load`. The agent model settings in
[the worker example](../../examples/mcp-agent.json) use the Opcode schema.

## Usage

```bash
go run ./cmd/schema > opcode-schema.json
```

This will generate a JSON Schema file that can be used to validate configuration files.

## Schema Features

The schema describes configuration properties, value types, selected enums,
required fields and numeric limits. Runtime checks also depend on the source
of the configuration. For instance, define providers and credentials in the
global file. See [configuration precedence](../../docs/migration.md).

To check the committed schema without overwriting it, run from the repository root

```sh
go run ./cmd/schema | diff -u opcode-schema.json -
opcode config validate
```

The first command checks generation drift. The second checks the active
configuration.

## Using the Schema

You can use the generated schema in several ways:

1. **Editor Integration**: Many editors (VS Code, JetBrains IDEs, etc.) support JSON Schema for validation and autocompletion. Configure the generated schema for `.opcode/config.json` files; the startup template already contains `$schema`. Legacy `.opcode.json` files remain supported.

2. **Validation Tools**: You can use tools like [jsonschema](https://github.com/Julian/jsonschema) to validate your configuration files against the schema.

3. **Documentation**: The schema serves as documentation for the configuration options.

## Example Configuration

This fragment sets a default mode and a wall-clock limit without storing
credentials. Configure a provider and select a model separately before running
a task. See the [model guide](../../docs/model-selection.md).

```json
{
  "runtime": {
    "mode": "ask",
    "maxSeconds": 600,
    "checkpoints": false
  }
}
```
